package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"golang.org/x/crypto/bcrypt"

	"github.com/muraliwebworld/vxpanel-web-panel"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/ai"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/apps"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/auth"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/backup"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/cron"
	vxcrypto "github.com/muraliwebworld/vxpanel-web-panel/internal/crypto"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/db"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/docker"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/files"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/ftp"
	vxmail "github.com/muraliwebworld/vxpanel-web-panel/internal/mail"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/monitor"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/osdriver"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/proxy"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/security"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/ssl"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/terminal"
)

var (
	Version   = "v1.0.13.1"
	Commit    = "dev"
	BuildDate = "unknown"
)

type pmaSession struct {
	Container string
	Database  string
	User      string
	Password  string
	Actor     string
	ExpiresAt time.Time
}

type App struct {
	DB          *sql.DB
	OSDriver    osdriver.OSDriver
	Proxy       *proxy.DualProxyManager
	Docker      *docker.Provisioner
	FTP         *ftp.Manager
	Cron        *cron.Manager
	Events      *events.Bus
	Backup      *backup.Scheduler
	SSL         *ssl.Monitor
	Port        string
	bgMu        sync.RWMutex
	bgJobs      map[string]*docker.DeployJob
	pmaMu       sync.Mutex
	pmaTokens   map[string]*pmaSession
	pmaSessions map[string]*pmaSession
	lastScan    any
}

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}

	dbPath := getEnv("VXPANEL_DB_PATH", "/var/lib/vxpanel/vxpanel.db")
	port := getEnv("VXPANEL_PORT", "8443")

	switch cmd {
	case "version":
		fmt.Printf("VXPanel v%s (%s/%s, commit=%s, built=%s)\n", Version, runtime.GOOS, runtime.GOARCH, Commit, BuildDate)
		return

	case "reset-password":
		if len(os.Args) < 3 {
			log.Fatal("Usage: vxpanel reset-password <new-password>")
		}
		database, err := db.InitSQLite(dbPath)
		if err != nil {
			log.Fatalf("DB init failed: %v", err)
		}
		defer database.Close()
		if err := setAdminPassword(database, os.Args[2]); err != nil {
			log.Fatalf("Failed to update password: %v", err)
		}
		fmt.Println("Admin password updated successfully.")
		return

	case "reset-2fa":
		if len(os.Args) < 3 {
			log.Fatal("Usage: vxpanel reset-2fa <username>")
		}
		database, err := db.InitSQLite(dbPath)
		if err != nil {
			log.Fatalf("DB init failed: %v", err)
		}
		defer database.Close()
		if _, err := database.Exec(`UPDATE users SET totp_enabled = 0, totp_secret = '' WHERE username = ?`, os.Args[2]); err != nil {
			log.Fatalf("Failed to reset 2FA: %v", err)
		}
		fmt.Printf("2FA reset for user %s. They will re-enroll on next login.\n", os.Args[2])
		return

	case "mcp":
		driver, err := osdriver.NewDriver()
		if err != nil {
			log.Fatal(err)
		}
		mcpSrv := ai.NewMCPServer(driver)
		if err := mcpSrv.ServeStdio(os.Stdin, os.Stdout); err != nil {
			log.Fatal(err)
		}
		return

	case "upgrade":
		if err := selfUpgrade(); err != nil {
			log.Fatalf("Upgrade failed: %v", err)
		}
		fmt.Println("VXPanel upgraded successfully. Restarting service...")
		_ = exec.Command("systemctl", "restart", "vxpanel").Run()
		return

	case "decrypt-backup":
		if len(os.Args) < 4 {
			log.Fatal("Usage: vxpanel decrypt-backup <file.tar.gz.enc> <passphrase> [output.tar.gz]")
		}
		src := os.Args[2]
		pass := os.Args[3]
		dst := src + ".tar.gz"
		if len(os.Args) >= 5 {
			dst = os.Args[4]
		}
		if err := backup.DecryptFileAES256(src, dst, pass); err != nil {
			log.Fatalf("Decrypt failed: %v", err)
		}
		fmt.Printf("Decrypted archive written to %s\n", dst)
		return

	case "serve":
		database, err := db.InitSQLite(dbPath)
		if err != nil {
			log.Fatalf("DB init failed: %v", err)
		}
		defer database.Close()

		ensureAdminSeeded(database)

		driver, err := osdriver.NewDriver()
		if err != nil {
			log.Fatalf("OS driver detection failed (running on non-Linux dev?): %v", err)
		}

		dataDir := getEnv("VXPANEL_DATA_DIR", "/var/lib/vxpanel")
		jwtSecret := resolveJWTSecret(dataDir)

		eventBus := events.NewBus(database, jwtSecret)
		app := &App{
			DB:       database,
			OSDriver: driver,
			Proxy:    proxy.NewDualProxyManager(),
			Docker:   docker.NewProvisioner(dataDir+"/stacks", database),
			FTP:      ftp.NewManager(database, driver.Info().Family),
			Cron:     cron.NewManager(database),
			Events:   eventBus,
			Backup:   backup.NewScheduler(database, eventBus, dataDir+"/backups"),
			SSL:      ssl.NewMonitor(database, eventBus),
			Port:        port,
			bgJobs:      make(map[string]*docker.DeployJob),
			pmaTokens:   make(map[string]*pmaSession),
			pmaSessions: make(map[string]*pmaSession),
		}
		app.Backup.SealKey = vxcrypto.DeriveKey(jwtSecret)
		app.StartServer(jwtSecret)

	default:
		log.Fatalf("Unknown command: %s (available: serve, reset-password, mcp, upgrade, decrypt-backup, version)", cmd)
	}
}

func (a *App) StartServer(jwtSecret string) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	// Background workers
	go a.ensureDockerNetwork()
	go a.syncCaddyRoutes()
	go a.watchCaddyRoutes(ctx)
	go a.watchWAFLogs(ctx)
	go a.SSL.StartBackgroundLoop(ctx)
	go monitor.NewWatcher(a.Events).Start(ctx)
	if cfg, err := a.Backup.LoadConfig(); err == nil && cfg.Enabled {
		go a.Backup.StartCron(ctx, cfg)
	}

	apiToken := getEnv("VXPANEL_API_TOKEN", "")
	authMgr := auth.NewManager(a.DB, jwtSecret, apiToken, a.Events)
	mcpSrv := ai.NewMCPServer(a.OSDriver)
	copilot := ai.NewCoPilot(mcpSrv)
	termHandler := terminal.NewHandler(jwtSecret, authMgr.ValidateAccessToken)
	fileMgr := files.NewManager("/var/www", "/var/lib/vxpanel/stacks")
	fileMgr.AuditFn = func(actor, action, target, detail string) {
		db.RecordAudit(a.DB, actor, action, target, detail)
	}

	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)
	r.Use(middleware.Timeout(60 * time.Second))
	r.Use(securityHeadersMiddleware)
	r.Use(cors.Handler(cors.Options{
		AllowOriginFunc: func(r *http.Request, origin string) bool {
			isHTTPS := r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
			if isHTTPS && !strings.HasPrefix(origin, "https://") {
				return false
			}
			clean := strings.TrimPrefix(strings.TrimPrefix(origin, "https://"), "http://")
			return strings.EqualFold(clean, r.Host)
		},
		AllowedMethods:   []string{"GET", "POST", "PUT", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
	}))

	// API v1 Routes
	r.Route("/api/v1", func(r chi.Router) {
		// Default 1 MB body limit on all API endpoints except file/brand upload (which set their own limits).
		r.Use(func(next http.Handler) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path != "/api/v1/files/upload" && req.URL.Path != "/api/v1/brand/upload" {
					req.Body = http.MaxBytesReader(w, req.Body, 1<<20)
				}
				next.ServeHTTP(w, req)
			})
		})
		// Public routes
		r.Get("/health", a.handleHealth)
		r.Get("/brand", a.handleGetBrand)
		r.Get("/brand/logo", a.handleServeBrandAsset("logo"))
		r.Get("/brand/favicon", a.handleServeBrandAsset("favicon"))
		r.Post("/auth/login", authMgr.HandleLogin)
		r.Post("/auth/2fa/verify", authMgr.Handle2FAVerify)
		r.Post("/auth/logout", authMgr.HandleLogout)

		// Protected routes (JWT or VXPANEL_API_TOKEN required)
		r.Group(func(r chi.Router) {
			r.Use(authMgr.RequireAuth)

			r.Get("/auth/me", authMgr.HandleMe)
			r.Post("/auth/change-password", authMgr.HandleChangePassword)
			r.Get("/system/info", a.handleSystemInfo)
			r.Get("/system/update-check", a.handleCheckUpdate)
			r.Get("/system/memory", a.handleSystemMemory)
			r.Get("/system/storage", a.handleSystemStorage)
			r.Get("/sites", a.handleListSites)
			r.Get("/sites/{domain}/rules", a.handleListSiteRules)
			r.Get("/sites/{domain}/settings", a.handleGetSiteSettings)
			r.Get("/webserver/settings", a.handleGetWebServerSettings)
			r.Get("/jobs", a.handleListAllJobs)
			r.Get("/stacks", a.handleListStacks)
			r.Get("/stacks/jobs", a.handleListStackJobs)
			r.Get("/firewall/rules", a.handleFirewallRules)
			r.Get("/security/decisions", a.handleListDecisions)
			r.Get("/security/fail2ban", a.handleGetFail2BanStatus)
			r.Get("/security/ssh", a.handleGetSSHStatus)
			r.Get("/security/status", a.handleSecurityStatus)
			r.Get("/native-apps", a.handleListNativeApps)
			r.Get("/native-apps/runtimes", a.handleListRuntimes)
			r.Get("/visitors", a.handleVisitors)
			r.Get("/ssl/status", a.handleSSLStatus)
			r.Get("/ssl/custom", a.handleListCustomCerts)

			// Admin-only routes (role == "admin")
			r.Group(func(r chi.Router) {
				r.Use(authMgr.RequireRole("admin"))

				r.Get("/stacks/{name}/env", a.handleGetStackEnv)
				r.Get("/databases", a.handleListDatabases)
				r.Get("/ftp/users", a.handleListFTPUsers)
				r.Get("/backups/config", a.handleGetBackupConfig)
				r.Get("/events", a.handleListEvents)
				r.Get("/events/stream", a.handleEventStream)
				r.Get("/webhooks", a.handleListWebhooks)

				r.Post("/system/upgrade", a.handleSelfUpgrade)
				r.Post("/system/power", a.handleSystemPower)
				r.Post("/system/optimize-disk", a.handleOptimizeDisk)

				// Sites & Dual Proxy mutations
				r.Post("/sites", a.handleCreateSite)
				r.Delete("/sites/{domain}", a.handleDeleteSite)
				r.Get("/sites/{domain}/logs", a.handleSiteLogs)
				r.Get("/stacks/{name}/logs", a.handleStackLogs)
				r.Get("/native-apps/{name}/logs", a.handleNativeAppLogs)
				r.Get("/cron", a.handleListCron)
				r.Get("/sites/{domain}/waf", a.handleGetSiteWAF)
				r.Post("/sites/{domain}/waf", a.handleToggleSiteWAF)
				r.Post("/sites/{domain}/waf/exclusions", a.handleAddWAFExclusion)
				r.Delete("/sites/{domain}/waf/exclusions/{id}", a.handleDeleteWAFExclusion)
				r.Delete("/sites/{domain}/logs", a.handleClearSiteLogs)
				r.Post("/sites/{domain}/rules", a.handleCreateSiteRule)
				r.Delete("/sites/{domain}/rules/{id}", a.handleDeleteSiteRule)
				r.Put("/sites/{domain}/settings", a.handleSaveSiteSettings)

				// ModSecurity v3 & OWASP CRS Web Firewall
				r.Get("/waf/status", a.handleGetWAFStatus)
				r.Get("/waf/events", a.handleListWAFEvents)
				r.Delete("/waf/events", a.handleClearWAFEvents)
				r.Post("/waf/install", a.handleInstallModSecurity)
				r.Post("/waf/coraza/install", a.handleInstallCorazaCaddy)
				r.Post("/waf/rules/update", a.handleUpdateOWASPCRS)

				// Email Hosting (Postfix + Dovecot + Roundcube Webmail)
				r.Get("/mail/status", a.handleMailStatus)
				r.Get("/mail/accounts", a.handleListMailAccounts)
				r.Post("/mail/accounts", a.handleCreateMailAccount)
				r.Post("/mail/accounts/{id}/password", a.handleUpdateMailPassword)
				r.Delete("/mail/accounts/{id}", a.handleDeleteMailAccount)
				r.Post("/mail/install", a.handleInstallMailStack)
				r.Post("/mail/sync", a.handleMailSync)
				r.Post("/mail/ssl", a.handleIssueMailSSL)
				r.Post("/mail/roundcube/deploy", a.handleDeployRoundcube)
				r.Get("/mail/dns", a.handleMailDNSRecords)

				// Web Server & PHP Tuning
				r.Put("/webserver/settings", a.handleSaveWebServerSettings)

				// Custom Brand
				r.Put("/brand", a.handleSaveBrand)
				r.Post("/brand/upload", a.handleUploadBrandAsset)
				r.Delete("/brand/asset/{kind}", a.handleDeleteBrandAsset)

				// Cron Jobs mutations
				r.Post("/cron", a.handleCreateCron)
				r.Put("/cron/{id}", a.handleUpdateCron)
				r.Delete("/cron/{id}", a.handleDeleteCron)
				r.Post("/cron/{id}/run", a.handleRunCron)

				// Docker Stacks & Background Jobs mutations
				r.Post("/jobs/dismiss", a.handleDismissJob)
				r.Post("/stacks/deploy", a.handleDeployStack)
				r.Post("/stacks/{name}/{action}", a.handleControlStack)
				r.Delete("/stacks/{name}", a.handleDeleteStack)
				r.Delete("/stacks/{name}/logs", a.handleClearStackLogs)
				r.Put("/stacks/{name}/env", a.handleSaveStackEnv)
				r.Delete("/stacks/{name}/env/{key}", a.handleDeleteStackEnvKey)

				// Firewall, CrowdSec, Services & SSH Hardening mutations
				r.Post("/firewall/allow", a.handleFirewallAllow)
				r.Post("/firewall/deny", a.handleFirewallDeny)
				r.Post("/firewall/block-ip", a.handleFirewallBlockIP)
				r.Post("/services/{name}/{action}", a.handleServiceAction)
				// Security mutations
				r.Post("/security/fail2ban", a.handleToggleFail2Ban)
				r.Post("/security/unban", a.handleUnbanIP)
				r.Post("/security/ssh", a.handleUpdateSSH)
				r.Post("/security/scan", a.handleSecurityScan)
				r.Post("/security/install-trivy", a.handleInstallTrivy)

				// Native Apps & Runtime Versions mutations
				r.Post("/native-apps", a.handleDeployNativeApp)
				r.Post("/native-apps/{name}/runtime", a.handleUpdateNativeAppRuntime)
				r.Post("/native-apps/{name}/{action}", a.handleControlNativeApp)
				r.Delete("/native-apps/{name}", a.handleDeleteNativeApp)
				r.Delete("/native-apps/{name}/logs", a.handleClearNativeAppLogs)
				r.Post("/native-apps/runtimes/install", a.handleInstallRuntime)
				r.Post("/native-apps/runtimes/uninstall", a.handleUninstallRuntime)

				// Users, Databases & FTP mutations
				r.Get("/users", a.handleListUsers)
				r.Post("/users", a.handleCreateUser)
				r.Delete("/users/{id}", a.handleDeleteUser)
				r.Post("/users/{id}/reset-password", a.handleResetUserPassword)
				r.Post("/users/{id}/reset-2fa", a.handleResetUser2FA)
				r.Post("/databases", a.handleCreateDatabase)
				r.Post("/databases/pma-session", a.handleCreatePMASession)
				r.Delete("/databases", a.handleDeleteDatabase)
				r.Post("/databases/password", a.handleUpdateDatabasePassword)
				r.Post("/ftp/users", a.handleCreateFTPUser)
				r.Post("/ftp/users/{id}/password", a.handleUpdateFTPPassword)
				r.Delete("/ftp/users/{id}", a.handleDeleteFTPUser)

				// Chrooted File Manager
				r.Get("/files/list", fileMgr.HandleList)
				r.Get("/files/read", fileMgr.HandleRead)
				r.Post("/files/write", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleWrite(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Post("/files/upload", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleUpload(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Post("/files/extract", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleExtract(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Post("/files/compress", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleCompress(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Get("/files/download", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleDownload(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Post("/files/chmod", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleChmod(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})
				r.Post("/files/delete", func(w http.ResponseWriter, r *http.Request) {
					fileMgr.HandleDelete(w, r.WithContext(files.WithActor(r.Context(), auth.ActorFromContext(r))))
				})

				// Backups & SSL mutations
				r.Post("/backups/config", a.handleSaveBackupConfig)
				r.Post("/backups/run", a.handleRunBackup)
				r.Post("/ssl/custom", a.handleUploadCustomCert)
				r.Post("/ssl/letsencrypt", a.handleIssueLetsEncrypt)
				r.Delete("/ssl/custom/{domain}", a.handleDeleteCustomCert)

				// Event Bus & n8n Webhooks mutations
				r.Delete("/events", a.handleClearEvents)
				r.Post("/webhooks", a.handleRegisterWebhook)
				r.Delete("/webhooks/{id}", a.handleDeleteWebhook)

				// MCP & AI Co-Pilot
				r.Handle("/mcp", mcpSrv)
				r.Post("/ai/ask", func(w http.ResponseWriter, r *http.Request) {
					var req struct {
						Prompt      string `json:"prompt"`
						ProviderURL string `json:"provider_url"`
						APIKey      string `json:"api_key"`
						Model       string `json:"model"`
					}
					if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Prompt == "" {
						writeJSON(w, http.StatusBadRequest, map[string]string{"error": "prompt is required"})
						return
					}
					if req.APIKey == "" {
						req.APIKey = getEnv("VXPANEL_AI_API_KEY", "")
					}
					if req.ProviderURL == "" {
						if envURL := getEnv("VXPANEL_AI_PROVIDER_URL", ""); envURL != "" {
							req.ProviderURL = envURL
						} else if req.APIKey != "" {
							req.ProviderURL = "https://openrouter.ai/api/v1"
						} else {
							req.ProviderURL = "http://127.0.0.1:11434/v1"
						}
					}
					if !isAllowedAIProviderURL(req.ProviderURL) {
						writeJSON(w, http.StatusBadRequest, map[string]string{"error": "provider_url host is not in allowlist"})
						return
					}
					// Never send the server's cloud VXPANEL_AI_API_KEY to a local/Ollama endpoint.
					if parsedAI, pErr := url.Parse(strings.TrimSpace(req.ProviderURL)); pErr == nil {
						h := strings.ToLower(parsedAI.Hostname())
						if h == "127.0.0.1" || h == "localhost" || h == "ollama" {
							req.APIKey = ""
						}
					}
					if req.Model == "" {
						if envModel := getEnv("VXPANEL_AI_MODEL", ""); envModel != "" {
							req.Model = envModel
						} else if req.APIKey != "" {
							req.Model = "openrouter/auto"
						} else {
							req.Model = "qwen2.5:7b"
						}
					}
					answer, err := copilot.Ask(ai.CoPilotConfig{
						ProviderURL: req.ProviderURL,
						APIKey:      req.APIKey,
						Model:       req.Model,
					}, req.Prompt)
					if err != nil {
						writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
						return
					}
					writeJSON(w, http.StatusOK, map[string]string{"answer": answer})
				})
			})
		})
	})

	// Serve embedded React UI for all non-API routes
	r.Handle("/*", vxpanel.SPAHandler())

	// Mount phpMyAdmin SSO, reverse proxy, and Browser Terminal WebSocket outside chi's 60s timeout
	// so long-running PTY sessions and 6MB SQL/ZIP imports never time out or drop.
	rootMux := http.NewServeMux()
	rootMux.HandleFunc("/api/v1/terminal/ws", termHandler.ServeWS)
	rootMux.HandleFunc("/pma/vxpanel-sso", a.handlePMASSOLogin)
	rootMux.Handle("/pma/", a.newPMAReverseProxy())
	rootMux.HandleFunc("/pma", func(w http.ResponseWriter, req *http.Request) {
		http.Redirect(w, req, "/pma/", http.StatusMovedPermanently)
	})
	rootMux.Handle("/", r)

	addr := ":" + a.Port
	rootHandler := securityHeadersMiddleware(rootMux)
	srv := &http.Server{
		Addr:              addr,
		Handler:           rootHandler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if getEnv("VXPANEL_INSECURE_HTTP", "false") == "true" {
		log.Printf("VXPanel v%s starting on http://%s (OS: %s)", Version, addr, a.OSDriver.Info().ID)
		if err := srv.ListenAndServe(); err != nil {
			log.Fatalf("Server failed: %v", err)
		}
		return
	}

	certPath := getEnv("VXPANEL_TLS_CERT", "/etc/vxpanel/certs/vxpanel.crt")
	keyPath := getEnv("VXPANEL_TLS_KEY", "/etc/vxpanel/certs/vxpanel.key")
	if err := security.EnsureSelfSignedTLS(certPath, keyPath); err != nil {
		log.Fatalf("TLS setup failed: %v", err)
	}
	log.Printf("VXPanel v%s starting on https://%s (OS: %s)", Version, addr, a.OSDriver.Info().ID)
	if err := srv.ListenAndServeTLS(certPath, keyPath); err != nil {
		log.Fatalf("TLS server failed: %v", err)
	}
}

// --- Handlers ---

func securityHeadersMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Permissions-Policy", "camera=(), display-capture=(), geolocation=(), microphone=(), payment=(), usb=()")
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if strings.HasPrefix(r.URL.Path, "/pma/") || r.URL.Path == "/pma" {
			// Let the phpMyAdmin proxy ModifyResponse be the single authoritative source
			// for X-Frame-Options, X-Content-Type-Options, Referrer-Policy & CSP so headers
			// are never duplicated (N-11).
			h.Set("Cache-Control", "no-store")
			next.ServeHTTP(w, r)
			return
		}
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		connectSrc := "'self'"
		if safeHost, ok := sanitizeHostForCSP(r.Host); ok {
			wsScheme := "wss://"
			if r.TLS == nil && !strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
				wsScheme = "ws://"
			}
			connectSrc = "'self' " + wsScheme + safeHost
		}
		h.Set("Content-Security-Policy", "default-src 'self'; base-uri 'self'; object-src 'none'; frame-ancestors 'none'; form-action 'self'; img-src 'self' data: blob:; font-src 'self' data:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src "+connectSrc+"; worker-src 'self' blob:; manifest-src 'self';")
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/" || !strings.Contains(r.URL.Path, ".") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func isValidDomain(d string) bool {
	if len(d) == 0 || len(d) > 253 {
		return false
	}
	for _, ch := range d {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-') {
			return false
		}
	}
	return strings.Contains(d, ".")
}

func isValidContainerName(c string) bool {
	if len(c) == 0 || len(c) > 128 {
		return false
	}
	for _, ch := range c {
		if !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '.' || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func resolveJWTSecret(dataDir string) string {
	if env := strings.TrimSpace(os.Getenv("VXPANEL_JWT_SECRET")); env != "" {
		if env == "change-me-in-config-env" || len(env) < 32 {
			log.Fatal("VXPANEL_JWT_SECRET must be a random value of at least 32 characters (refusing insecure default)")
		}
		return env
	}
	secretPath := filepath.Join(dataDir, ".jwt_secret")
	if raw, err := os.ReadFile(secretPath); err == nil {
		if s := strings.TrimSpace(string(raw)); len(s) >= 32 {
			return s
		}
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		log.Fatalf("failed to generate random JWT secret: %v", err)
	}
	secret := hex.EncodeToString(buf)
	_ = os.MkdirAll(dataDir, 0700)
	if err := os.WriteFile(secretPath, []byte(secret+"\n"), 0600); err != nil {
		log.Fatalf("failed to persist generated JWT secret to %s: %v", secretPath, err)
	}
	return secret
}

func sanitizeHostForCSP(rawHost string) (string, bool) {
	h := rawHost
	port := ""
	if strings.Contains(rawHost, ":") {
		var err error
		h, port, err = net.SplitHostPort(rawHost)
		if err != nil {
			return "", false
		}
		pNum, pErr := strconv.Atoi(port)
		if pErr != nil || pNum < 1 || pNum > 65535 {
			return "", false
		}
	}
	if !isValidDomain(h) && h != "127.0.0.1" && h != "localhost" {
		return "", false
	}
	if port != "" {
		return net.JoinHostPort(h, port), true
	}
	return h, true
}

func isAllowedUpgradeURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "www.videxpulse.com", "videxpulse.com", "github.com", "objects.githubusercontent.com", "release-assets.githubusercontent.com":
		return true
	default:
		return false
	}
}

func isAllowedAIProviderURL(rawURL string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "openrouter.ai", "api.openai.com":
		return u.Scheme == "https"
	case "127.0.0.1", "localhost", "ollama":
		// Restrict loopback AI requests strictly to Ollama's port (11434) to prevent internal SSRF.
		return u.Port() == "11434"
	default:
		return false
	}
}

func hasHTMLOrControlChars(s string) bool {
	for i := 0; i < len(s); i++ {
		b := s[i]
		if b < 0x20 || b == 0x7f || b == '<' || b == '>' {
			return true
		}
	}
	return false
}

func isValidUsername(u string) bool {
	return regexp.MustCompile(`^[a-zA-Z0-9._-]{3,32}$`).MatchString(u)
}

func isValidIPOrCIDR(raw string) bool {
	s := strings.TrimSpace(raw)
	if net.ParseIP(s) != nil {
		return true
	}
	_, _, err := net.ParseCIDR(s)
	return err == nil
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
	})
}

var (
	sysInfoCacheMu   sync.Mutex
	sysInfoCacheAt   time.Time
	sysInfoCacheBody []byte

	updateCacheMu   sync.Mutex
	updateCacheAt   time.Time
	updateCacheMeta latestBuildMeta
	updateCacheErr  error
)

func (a *App) handleSystemInfo(w http.ResponseWriter, r *http.Request) {
	sysInfoCacheMu.Lock()
	if len(sysInfoCacheBody) > 0 && time.Since(sysInfoCacheAt) < 10*time.Second {
		cached := sysInfoCacheBody
		sysInfoCacheMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(cached)
		return
	}
	sysInfoCacheMu.Unlock()

	caddyStatus, _ := a.OSDriver.ServiceStatus("caddy")
	nginxStatus, _ := a.OSDriver.ServiceStatus("nginx")
	dockerStatus, _ := a.OSDriver.ServiceStatus("docker")
	crowdsecStatus, _ := a.OSDriver.ServiceStatus("crowdsec")

	payload := map[string]any{
		"version":  Version,
		"os":       a.OSDriver.Info(),
		"cpu_arch": runtime.GOARCH,
		"metrics":  monitor.SampleHost(),
		"services": map[string]string{
			"caddy":    caddyStatus,
			"nginx":    nginxStatus,
			"docker":   dockerStatus,
			"crowdsec": crowdsecStatus,
		},
	}
	if b, err := json.Marshal(payload); err == nil {
		sysInfoCacheMu.Lock()
		sysInfoCacheBody = b
		sysInfoCacheAt = time.Now()
		sysInfoCacheMu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(b)
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

type latestBuildMeta struct {
	Version     string `json:"version"`
	Filename    string `json:"filename"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	DownloadURL string `json:"download_url"`
}

func fetchLatestBuildMeta() (latestBuildMeta, error) {
	url := getEnv("VXPANEL_UPDATE_URL", "https://www.videxpulse.com/api/builds/latest/version")
	client := &http.Client{Timeout: 6 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return latestBuildMeta{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return latestBuildMeta{}, fmt.Errorf("update server returned HTTP %d", resp.StatusCode)
	}
	var meta latestBuildMeta
	if err := json.NewDecoder(resp.Body).Decode(&meta); err != nil {
		return latestBuildMeta{}, err
	}
	return meta, nil
}

func isNewerVersion(current, latest string) bool {
	parse := func(v string) []int {
		v = strings.TrimPrefix(strings.TrimSpace(v), "v")
		if idx := strings.IndexByte(v, '-'); idx >= 0 {
			v = v[:idx]
		}
		parts := strings.Split(v, ".")
		out := make([]int, 3)
		for i := 0; i < len(parts) && i < 3; i++ {
			out[i], _ = strconv.Atoi(parts[i])
		}
		return out
	}
	c := parse(current)
	l := parse(latest)
	for i := 0; i < 3; i++ {
		if l[i] > c[i] {
			return true
		}
		if l[i] < c[i] {
			return false
		}
	}
	return false
}

func (a *App) handleCheckUpdate(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	updateCacheMu.Lock()
	useCache := !force && !updateCacheAt.IsZero() && time.Since(updateCacheAt) < 10*time.Minute
	meta, err := updateCacheMeta, updateCacheErr
	updateCacheMu.Unlock()

	if !useCache {
		meta, err = fetchLatestBuildMeta()
		updateCacheMu.Lock()
		updateCacheMeta = meta
		updateCacheErr = err
		updateCacheAt = time.Now()
		updateCacheMu.Unlock()
	}
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"current_version":  Version,
			"latest_version":   Version,
			"update_available": false,
			"error":            err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current_version":  Version,
		"latest_version":   meta.Version,
		"update_available": isNewerVersion(Version, meta.Version),
		"sha256":           meta.SHA256,
		"size_bytes":       meta.SizeBytes,
	})
}

func (a *App) handleSelfUpgrade(w http.ResponseWriter, r *http.Request) {
	jobKey := "panel-upgrade"
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "upgrading"})
		return
	}
	job := a.startBgJob(jobKey, "panel-upgrade", "Checking latest VidexPulse Control Panel release...")
	actor := auth.ActorFromContext(r)
	go func() {
		meta, err := fetchLatestBuildMeta()
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Update check failed: %v", err))
			return
		}
		dlURL := meta.DownloadURL
		if dlURL == "" {
			dlURL = "https://www.videxpulse.com/api/builds/latest/download"
		}
		if !isAllowedUpgradeURL(dlURL) {
			a.finishBgJob(jobKey, "failed", "Refusing upgrade download from untrusted or non-HTTPS URL")
			return
		}
		if len(meta.SHA256) != 64 {
			a.finishBgJob(jobKey, "failed", "Upgrade metadata missing required 64-char SHA-256 checksum (fail closed)")
			return
		}
		a.bgMu.Lock()
		if j := a.bgJobs[jobKey]; j != nil {
			j.Message = fmt.Sprintf("Downloading VidexPulse Control Panel %s...", meta.Version)
		}
		a.bgMu.Unlock()

		client := &http.Client{
			Timeout: 120 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return fmt.Errorf("stopped after 5 redirects")
				}
				if !isAllowedUpgradeURL(req.URL.String()) {
					return fmt.Errorf("refusing redirect to untrusted URL %s", req.URL.Host)
				}
				return nil
			},
		}
		resp, err := client.Get(dlURL)
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Download failed: %v", err))
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Download returned HTTP %d", resp.StatusCode))
			return
		}

		tmpDir := filepath.Join(getEnv("VXPANEL_DATA_DIR", "/var/lib/vxpanel"), "tmp")
		if err := os.MkdirAll(tmpDir, 0700); err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Failed to create temp dir: %v", err))
			return
		}
		outFile, err := os.CreateTemp(tmpDir, "vxpanel-upgrade-*.bin")
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Failed to create temp file: %v", err))
			return
		}
		tmpPath := outFile.Name()
		const maxUpgradeBytes = 256 << 20
		hasher := sha256.New()
		written, copyErr := io.Copy(io.MultiWriter(outFile, hasher), io.LimitReader(resp.Body, maxUpgradeBytes+1))
		_ = outFile.Close()
		if copyErr != nil || written > maxUpgradeBytes {
			_ = os.Remove(tmpPath)
			a.finishBgJob(jobKey, "failed", "Download stream failed or exceeded 256 MB cap")
			return
		}

		// Verify downloaded binary is a valid Linux ELF executable
		magic := make([]byte, 4)
		if f, mErr := os.Open(tmpPath); mErr == nil {
			_, _ = io.ReadFull(f, magic)
			_ = f.Close()
		}
		if !bytes.Equal(magic, []byte{0x7f, 'E', 'L', 'F'}) {
			_ = os.Remove(tmpPath)
			a.finishBgJob(jobKey, "failed", "Downloaded file is not a valid Linux ELF binary")
			return
		}

		gotSHA := hex.EncodeToString(hasher.Sum(nil))
		if !strings.EqualFold(gotSHA, meta.SHA256) {
			_ = os.Remove(tmpPath)
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("SHA-256 mismatch (expected %s, got %s)", meta.SHA256, gotSHA))
			return
		}

		if err := os.Chmod(tmpPath, 0755); err != nil {
			_ = os.Remove(tmpPath)
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("chmod failed: %v", err))
			return
		}
		if out, err := exec.Command("mv", "-f", tmpPath, "/usr/local/bin/vxpanel").CombinedOutput(); err != nil {
			_ = os.Remove(tmpPath)
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Replace binary failed: %v (%s)", err, strings.TrimSpace(string(out))))
			return
		}

		db.RecordAudit(a.DB, actor, "panel.upgrade", meta.Version, gotSHA)
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Upgraded to %s! Restarting vxpanel service...", meta.Version))

		go func() {
			time.Sleep(1500 * time.Millisecond)
			_ = exec.Command("systemctl", "restart", "vxpanel").Run()
		}()
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{"status": "upgrading", "job": job})
}

func (a *App) handleSystemPower(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Action string `json:"action"` // "restart" or "stop"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	var sysCmd string
	switch req.Action {
	case "restart", "reboot":
		sysCmd = "reboot"
	case "stop", "poweroff":
		sysCmd = "poweroff"
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action must be restart or stop"})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "system."+sysCmd, "host", "")
	go func() {
		time.Sleep(1500 * time.Millisecond)
		_ = exec.Command("systemctl", sysCmd).Run()
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": sysCmd})
}

func (a *App) ensureDockerNetwork() {
	if err := exec.Command("docker", "network", "inspect", "videxpulse_net").Run(); err != nil {
		_ = exec.Command("docker", "network", "create", "videxpulse_net").Run()
	}
}

func (a *App) watchCaddyRoutes(ctx context.Context) {
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	client := &http.Client{Timeout: 3 * time.Second}

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			adminURL := a.Proxy.Caddy.AdminURL
			if adminURL == "" {
				adminURL = "http://127.0.0.1:2019"
			}
			// The ACME webroot route is server-level and independent of any site, so self-heal it
			// before the active-site short-circuit (N-28).
			if acmeResp, acmeErr := client.Get(adminURL + "/id/vx_acme_webroot"); acmeErr == nil {
				acmeResp.Body.Close()
				if acmeResp.StatusCode != http.StatusOK {
					if err := a.Proxy.Caddy.EnsureACMERoute(); err != nil {
						log.Printf("[Proxy] failed to self-heal ACME webroot route: %v", err)
					}
				}
			}

			var activeCount int
			if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine IN ('caddy', 'nginx') AND status = 'active'`).Scan(&activeCount); err != nil || activeCount == 0 {
				continue
			}
			resp, err := client.Get(adminURL + "/config/apps/http/servers/vxpanel_srv/routes")
			if err != nil {
				continue
			}
			raw, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			trimmed := strings.TrimSpace(string(raw))
			if resp.StatusCode != http.StatusOK || !strings.HasPrefix(trimmed, "[") || trimmed == "[]" || !strings.Contains(trimmed, `"vxpanel_site_`) {
				log.Printf("[Proxy] Caddy site routes missing after Caddy restart/upgrade; re-syncing %d site(s) from SQLite...", activeCount)
				a.syncCaddyRoutes()
				continue
			}
			// Also verify EVERY individual active domain route exists so a single dropped
			// route (e.g. Nginx edge TLS route for sarwa.in) self-heals automatically within 15s.
			if rows, qErr := a.DB.Query(`SELECT domain FROM sites WHERE proxy_engine IN ('caddy', 'nginx') AND status = 'active'`); qErr == nil {
				var missing []string
				for rows.Next() {
					var d string
					if rows.Scan(&d) == nil && d != "" {
						routeID := `"vxpanel_site_` + strings.ReplaceAll(d, ".", "_") + `"`
						if !strings.Contains(trimmed, routeID) {
							missing = append(missing, d)
						}
					}
				}
				rows.Close()
				for _, d := range missing {
					log.Printf("[Proxy] Caddy route missing for active site %s; self-healing...", d)
					if err := a.applySiteWithRules(d); err != nil {
						log.Printf("[Proxy] failed to self-heal Caddy route for %s: %v", d, err)
					}
				}
			}
		}
	}
}

func (a *App) watchWAFLogs(ctx context.Context) {
	// Ensure logrotate rules exist on already-installed servers upon upgrade (no manual intervention).
	if security.IsModSecAvailable() {
		security.EnsureModSecLogrotate()
	}
	if security.IsCorazaAvailable() {
		if err := security.EnsureCorazaAuditLog(); err != nil {
			log.Printf("[WAF] warning: could not ensure Coraza audit log: %v", err)
		}
	}
	// Initial sync shortly after startup so events are fresh before the UI is opened.
	_ = security.SyncModSecEvents(a.DB)
	_ = security.SyncCorazaEvents(a.DB)

	ticker := time.NewTicker(60 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = security.SyncModSecEvents(a.DB)
			_ = security.SyncCorazaEvents(a.DB)
		}
	}
}

func (a *App) syncCaddyRoutes() {
	// Wait briefly for caddy.service if both are booting together
	time.Sleep(2 * time.Second)
	a.importCaddyfileSites()
	rows, err := a.DB.Query(`SELECT domain, proxy_engine FROM sites WHERE proxy_engine IN ('caddy', 'nginx') AND status = 'active'`)
	if err != nil {
		return
	}
	type siteEntry struct {
		domain string
		engine string
	}
	var entries []siteEntry
	for rows.Next() {
		var e siteEntry
		if err := rows.Scan(&e.domain, &e.engine); err == nil {
			entries = append(entries, e)
		}
	}
	rows.Close()

	// Apply routes after closing rows to avoid deadlocking SQLite with SetMaxOpenConns(1)
	for _, e := range entries {
		if err := a.applySiteWithRules(e.domain); err != nil {
			log.Printf("[Proxy] Failed to restore %s route for %s: %v", e.engine, e.domain, err)
		}
	}
}

func (a *App) importCaddyfileSites() {
	raw, err := os.ReadFile("/etc/caddy/Caddyfile")
	if err != nil {
		return
	}
	var currentDomain string
	for _, line := range strings.Split(string(raw), "\n") {
		t := strings.TrimSpace(line)
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasSuffix(t, "{") {
			candidate := strings.TrimSpace(strings.TrimSuffix(t, "{"))
			if isValidDomain(strings.ToLower(candidate)) {
				currentDomain = strings.ToLower(candidate)
			} else if strings.Contains(candidate, ".") && !strings.HasPrefix(candidate, ":") {
				log.Printf("[Proxy] skipping Caddyfile site with invalid domain %q", candidate)
			}
		} else if currentDomain != "" && strings.HasPrefix(t, "reverse_proxy") {
			fields := strings.Fields(t)
			if len(fields) >= 2 {
				upstream := fields[1]
				_, _ = a.DB.Exec(
					`INSERT OR IGNORE INTO sites (domain, proxy_engine, upstream_target, ssl_enabled, waf_enabled) VALUES (?, 'caddy', ?, 1, 1)`,
					currentDomain, upstream,
				)
			}
			currentDomain = ""
		} else if t == "}" {
			currentDomain = ""
		}
	}
}

func (a *App) handleListSites(w http.ResponseWriter, r *http.Request) {
	a.importCaddyfileSites()
	rows, err := a.DB.Query(`SELECT id, domain, proxy_engine, upstream_target, ssl_enabled, waf_enabled, status, created_at FROM sites ORDER BY id DESC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()

	type siteRow struct {
		ID             int    `json:"id"`
		Domain         string `json:"domain"`
		ProxyEngine    string `json:"proxy_engine"`
		UpstreamTarget string `json:"upstream_target"`
		SSLEnabled     bool   `json:"ssl_enabled"`
		WAFEnabled     bool   `json:"waf_enabled"`
		Status         string `json:"status"`
		CreatedAt      string `json:"created_at"`
	}
	sites := make([]siteRow, 0)
	for rows.Next() {
		var s siteRow
		if err := rows.Scan(&s.ID, &s.Domain, &s.ProxyEngine, &s.UpstreamTarget, &s.SSLEnabled, &s.WAFEnabled, &s.Status, &s.CreatedAt); err == nil {
			sites = append(sites, s)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"sites": sites})
}

func (a *App) handleCreateSite(w http.ResponseWriter, r *http.Request) {
	var cfg proxy.SiteConfig
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid site payload"})
		return
	}
	cfg.Domain = strings.ToLower(strings.TrimSpace(cfg.Domain))
	if !isValidDomain(cfg.Domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain name"})
		return
	}
	cfg.UpstreamTarget = strings.TrimSpace(cfg.UpstreamTarget)
	if err := validateUpstreamTarget(cfg.UpstreamTarget); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if cfg.Engine == "" {
		cfg.Engine = proxy.EngineCaddy
	}
	// Strip advanced Nginx directives/rules on initial create so they must pass the dedicated settings/rules validators.
	cfg.CustomDirectives = ""
	cfg.Rules = nil
	cfg.ClientMaxBody = "100M"
	cfg.ProxyReadTimeout = "300s"
	cfg.IndexFiles = ""
	if err := a.Proxy.UpsertSite(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	_, err := a.DB.Exec(`
		INSERT INTO sites (domain, proxy_engine, upstream_target, ssl_enabled, waf_enabled, site_settings)
		VALUES (?, ?, ?, ?, ?, '{"security_headers":true}')
		ON CONFLICT(domain) DO UPDATE SET
			proxy_engine = excluded.proxy_engine,
			upstream_target = excluded.upstream_target,
			ssl_enabled = excluded.ssl_enabled,
			waf_enabled = excluded.waf_enabled
	`, cfg.Domain, string(cfg.Engine), cfg.UpstreamTarget, cfg.SSLEnabled, cfg.WAFEnabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.upsert", cfg.Domain, string(cfg.Engine))
	writeJSON(w, http.StatusOK, map[string]any{"status": "configured", "site": cfg})
}

func (a *App) handleDeleteSite(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(chi.URLParam(r, "domain")))
	if !isValidDomain(domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain name"})
		return
	}
	var engine string
	_ = a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, domain).Scan(&engine)

	if err := a.Proxy.RemoveSite(domain, proxy.EngineType(engine)); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	_, _ = a.DB.Exec(`DELETE FROM sites WHERE domain = ?`, domain)
	// If deleting www.<apex>, clear redirect_www on <apex> so it does not redirect to a nonexistent host (N-19).
	if strings.HasPrefix(strings.ToLower(domain), "www.") {
		apex := domain[4:]
		var rawSettings string
		if err := a.DB.QueryRow(`SELECT COALESCE(site_settings, '{}') FROM sites WHERE domain = ?`, apex).Scan(&rawSettings); err == nil {
			var settingsMap map[string]any
			if json.Unmarshal([]byte(rawSettings), &settingsMap) == nil {
				if rw, ok := settingsMap["redirect_www"].(bool); ok && rw {
					settingsMap["redirect_www"] = false
					if updated, mErr := json.Marshal(settingsMap); mErr == nil {
						_, _ = a.DB.Exec(`UPDATE sites SET site_settings = ? WHERE domain = ?`, string(updated), apex)
						_ = a.applySiteWithRules(apex)
					}
				}
			}
		}
	}
	if err := security.RemoveSiteModSecFiles(domain); err != nil {
		log.Printf("[WAF] warning: failed to remove ModSecurity files for %s: %v", domain, err)
	}
	if n, err := vxmail.DeleteDomainAccounts(a.DB, domain); err != nil {
		log.Printf("[Mail] warning: failed to purge mailboxes for deleted domain %s: %v", domain, err)
	} else if n > 0 {
		db.RecordAudit(a.DB, auth.ActorFromContext(r), "mail.domain.purge", domain, fmt.Sprintf("%d mailbox(es)", n))
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.delete", domain, engine)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "domain": domain})
}

func (a *App) handleMailStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, vxmail.GetStatus(a.DB))
}

func (a *App) handleListMailAccounts(w http.ResponseWriter, r *http.Request) {
	accounts, err := vxmail.ListAccounts(a.DB)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"accounts": accounts})
}

func (a *App) handleCreateMailAccount(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		Email    string `json:"email"`
		Password string `json:"password"`
		QuotaMB  int    `json:"quota_mb"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	_, domain, err := vxmail.ValidateEmail(req.Email)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	var siteExists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&siteExists); err != nil || siteExists == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("add %s as a website first, then create mailboxes for it", domain),
		})
		return
	}
	acc, err := vxmail.CreateAccount(a.DB, req.Email, req.Password, req.QuotaMB)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "sync failed") {
			status = http.StatusInternalServerError
		}
		writeJSON(w, status, map[string]any{"error": err.Error(), "account": acc})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "mail.account.create", acc.Email, fmt.Sprintf("quota=%dMB", acc.QuotaMB))
	writeJSON(w, http.StatusCreated, map[string]any{"account": acc})
}

func (a *App) handleUpdateMailPassword(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid account id"})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	email, err := vxmail.UpdatePassword(a.DB, id, req.Password)
	if err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "mail.account.password", email, "password updated")
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated", "email": email})
}

func (a *App) handleDeleteMailAccount(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid account id"})
		return
	}
	email, err := vxmail.DeleteAccount(a.DB, id)
	if err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "mail.account.delete", email, "deleted mailbox")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "email": email})
}

func (a *App) handleMailSync(w http.ResponseWriter, r *http.Request) {
	if err := vxmail.SyncConfigs(a.DB); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "mail.sync", "postfix+dovecot", "manual resync")
	writeJSON(w, http.StatusOK, map[string]string{"status": "synced"})
}

func (a *App) handleInstallMailStack(w http.ResponseWriter, r *http.Request) {
	if !vxmail.TryAcquireOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another mail server job is already running"})
		return
	}
	const jobKey = "mail-stack-install"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "mail", "Installing Postfix (SMTP) + Dovecot (IMAP/POP3)...")
	go func() {
		defer vxmail.ReleaseOp()
		if err := vxmail.InstallMailStack(a.DB); err != nil {
			a.finishBgJob(jobKey, "failed", "Mail server install failed: "+err.Error())
			return
		}
		db.RecordAudit(a.DB, actor, "mail.install", "postfix+dovecot", "installed")
		a.finishBgJob(jobKey, "running", "Postfix & Dovecot installed and running.")
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing", "job": jobKey})
}

func (a *App) handleIssueMailSSL(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		MailHost string `json:"mail_host"`
		Email    string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	mailHost := strings.ToLower(strings.TrimSpace(req.MailHost))
	email := strings.TrimSpace(req.Email)
	if !isValidDomain(mailHost) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid mail hostname is required (e.g. mail.yourdomain.com)"})
		return
	}
	if _, _, err := vxmail.ValidateEmail(email); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid admin email is required for Let's Encrypt"})
		return
	}
	if !vxmail.TryAcquireOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another mail server job is already running"})
		return
	}
	const jobKey = "mail-ssl-issue"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "mail", fmt.Sprintf("Issuing Let's Encrypt SSL for %s & binding to Postfix/Dovecot...", mailHost))
	go func() {
		defer vxmail.ReleaseOp()
		if err := vxmail.IssueAndBindMailSSL(mailHost, email); err != nil {
			a.finishBgJob(jobKey, "failed", "Mail SSL failed: "+err.Error())
			return
		}
		_, _ = a.DB.Exec(
			`INSERT INTO settings (key, value) VALUES ('mail_ssl_host', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
			mailHost,
		)
		db.RecordAudit(a.DB, actor, "mail.ssl.issue", mailHost, email)
		a.finishBgJob(jobKey, "running", fmt.Sprintf("SSL certificate issued for %s and enabled on Postfix/Dovecot.", mailHost))
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "issuing", "job": jobKey, "mail_host": mailHost})
}

func (a *App) handleDeployRoundcube(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		MailHost      string `json:"mail_host"`
		WebmailDomain string `json:"webmail_domain"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	webmailDomain := strings.ToLower(strings.TrimSpace(req.WebmailDomain))
	if webmailDomain != "" && !isValidDomain(webmailDomain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid webmail domain (e.g. webmail.yourdomain.com)"})
		return
	}
	if !vxmail.TryAcquireOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another mail server job is already running"})
		return
	}
	const jobKey = "mail-roundcube-deploy"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "mail", "Deploying Roundcube Webmail container...")
	go func() {
		defer vxmail.ReleaseOp()
		if err := vxmail.DeployRoundcube(req.MailHost); err != nil {
			a.finishBgJob(jobKey, "failed", "Roundcube deploy failed: "+err.Error())
			return
		}
		msg := "Roundcube Webmail running on 127.0.0.1:" + vxmail.RoundcubeLocalPort + "."
		if webmailDomain != "" {
			upstream := "127.0.0.1:" + vxmail.RoundcubeLocalPort
			if err := a.Proxy.UpsertSite(proxy.SiteConfig{
				Domain:         webmailDomain,
				Engine:         proxy.EngineCaddy,
				UpstreamTarget: upstream,
				SSLEnabled:     true,
				WAFEnabled:     false,
				ForceHTTPS:     true,
			}); err != nil {
				log.Printf("[Mail] warning: failed to auto-map Caddy route for %s: %v", webmailDomain, err)
				msg += fmt.Sprintf(" (Warning: failed to map %s automatically: %v)", webmailDomain, err)
			} else {
				_, _ = a.DB.Exec(`INSERT INTO sites (domain, proxy_engine, upstream_target, ssl_enabled, waf_enabled) VALUES (?, 'caddy', ?, 1, 0) ON CONFLICT(domain) DO UPDATE SET upstream_target = excluded.upstream_target`, webmailDomain, upstream)
				webmailURL := "https://" + webmailDomain
				_, _ = a.DB.Exec(`INSERT INTO settings (key, value) VALUES ('mail_webmail_url', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, webmailURL)
				msg = fmt.Sprintf("Roundcube Webmail deployed and live at %s (Auto-SSL).", webmailURL)
			}
		}
		db.RecordAudit(a.DB, actor, "mail.roundcube.deploy", vxmail.RoundcubeContainer, webmailDomain)
		a.finishBgJob(jobKey, "running", msg)
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "deploying", "job": jobKey})
}

func (a *App) handleMailDNSRecords(w http.ResponseWriter, r *http.Request) {
	domain := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("domain")))
	mailHost := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("mail_host")))
	serverIP := strings.TrimSpace(r.URL.Query().Get("server_ip"))
	if domain != "" && !isValidDomain(domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain"})
		return
	}
	if mailHost != "" && !isValidDomain(mailHost) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid mail host"})
		return
	}
	if serverIP != "" && net.ParseIP(serverIP) == nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid server IP"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"records": vxmail.GenerateDNSRecords(domain, mailHost, serverIP),
		"ports": map[string]any{
			"smtp_starttls": 587,
			"smtp_ssl":      465,
			"imap_ssl":      993,
			"pop3_ssl":      995,
		},
	})
}

func (a *App) handleGetWAFStatus(w http.ResponseWriter, r *http.Request) {
	_ = security.SyncModSecEvents(a.DB)
	_ = security.SyncCorazaEvents(a.DB)
	st, err := security.GetWAFStatus(a.DB)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *App) handleListWAFEvents(w http.ResponseWriter, r *http.Request) {
	// SyncModSecEvents/SyncCorazaEvents are performed by handleGetWAFStatus, which the UI always calls
	// in parallel alongside this endpoint; syncing here too would serialize both requests on wafSyncMu (W-19).
	domain := r.URL.Query().Get("domain")
	action := r.URL.Query().Get("action")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 || limit > 500 {
		limit = 20
	}
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	events, total, err := security.ListWAFEventsPaged(a.DB, domain, action, page, limit)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	totalPages := (total + limit - 1) / limit
	if totalPages < 1 {
		totalPages = 1
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"events":      events,
		"total":       total,
		"page":        page,
		"limit":       limit,
		"total_pages": totalPages,
	})
}

func (a *App) handleClearWAFEvents(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("older_than_days"))
	if days < 0 || days > 3650 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid older_than_days"})
		return
	}
	deleted, err := security.ClearWAFEvents(a.DB, days)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	detail := fmt.Sprintf("deleted=%d all", deleted)
	if days > 0 {
		detail = fmt.Sprintf("deleted=%d older_than_days=%d", deleted, days)
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "waf.events.clear", "waf_events", detail)
	writeJSON(w, http.StatusOK, map[string]any{"status": "cleared", "deleted": deleted})
}

func (a *App) handleInstallModSecurity(w http.ResponseWriter, r *http.Request) {
	if !security.TryAcquireWAFOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another WAF install or rule update job is already running"})
		return
	}
	const jobKey = "waf-modsec-install"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "waf", "Installing ModSecurity v3 & OWASP CRS v4 for Nginx...")
	go func() {
		defer security.ReleaseWAFOp()
		if err := security.InstallModSecurity(); err != nil {
			a.finishBgJob(jobKey, "failed", "ModSecurity install failed: "+err.Error())
			return
		}
		db.RecordAudit(a.DB, actor, "waf.install", "nginx", "ModSecurity v3 + OWASP CRS v"+security.OWASPCRSVersion)
		a.finishBgJob(jobKey, "running", "ModSecurity v3 & OWASP CRS v"+security.OWASPCRSVersion+" installed and active.")
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing", "job": jobKey})
}

func (a *App) handleInstallCorazaCaddy(w http.ResponseWriter, r *http.Request) {
	if !security.TryAcquireWAFOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another WAF install or rule update job is already running"})
		return
	}
	const jobKey = "waf-coraza-install"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "waf", "Installing Coraza WAF (coraza-caddy/v2) + OWASP CRS v4 for Caddy...")
	go func() {
		defer security.ReleaseWAFOp()
		if err := security.InstallCorazaCaddy(); err != nil {
			a.finishBgJob(jobKey, "failed", "Coraza-Caddy install failed: "+err.Error())
			return
		}
		// Re-sync all active Caddy and Nginx sites so both Coraza handlers and Caddy edge TLS routes are restored.
		if rows, err := a.DB.Query(`SELECT domain FROM sites WHERE proxy_engine IN ('caddy', 'nginx') AND status = 'active'`); err == nil {
			var domains []string
			for rows.Next() {
				var d string
				if rows.Scan(&d) == nil && d != "" {
					domains = append(domains, d)
				}
			}
			rows.Close()
			for _, d := range domains {
				if err := a.applySiteWithRules(d); err != nil {
					log.Printf("[WAF] warning: failed to re-sync Caddy site %s after Coraza install: %v", d, err)
				}
			}
		}
		db.RecordAudit(a.DB, actor, "waf.coraza.install", "caddy", security.CorazaCaddyModule)
		a.finishBgJob(jobKey, "running", "Coraza WAF (coraza-caddy/v2) & OWASP CRS v4 installed and active on Caddy.")
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "installing", "job": jobKey})
}

func (a *App) handleUpdateOWASPCRS(w http.ResponseWriter, r *http.Request) {
	if !security.TryAcquireWAFOp() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another WAF install or rule update job is already running"})
		return
	}
	const jobKey = "waf-crs-update"
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "waf", "Updating OWASP CRS v"+security.OWASPCRSVersion+" ruleset...")
	go func() {
		defer security.ReleaseWAFOp()
		if err := security.UpdateOWASPCRSLocked(); err != nil {
			a.finishBgJob(jobKey, "failed", "OWASP CRS update failed: "+err.Error())
			return
		}
		db.RecordAudit(a.DB, actor, "waf.rules.update", "owasp-crs", "v"+security.OWASPCRSVersion)
		a.finishBgJob(jobKey, "running", "OWASP CRS v"+security.OWASPCRSVersion+" updated and verified.")
	}()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "updating", "job": jobKey})
}

func (a *App) handleGetSiteWAF(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var engine string
	if err := a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, domain).Scan(&engine); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "site not found"})
		return
	}
	cfg, err := security.GetSiteWAFConfig(a.DB, domain)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	exclusions, _ := security.ListWAFExclusions(a.DB, domain)
	writeJSON(w, http.StatusOK, map[string]any{
		"domain":           domain,
		"proxy_engine":     engine,
		"modsec_available": security.IsModSecAvailable(),
		"coraza_available": security.IsCorazaAvailable(),
		"config":           cfg,
		"exclusions":       exclusions,
	})
}

func (a *App) handleAddWAFExclusion(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	domain := chi.URLParam(r, "domain")
	var exists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&exists); err != nil || exists == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "site not found"})
		return
	}
	var req struct {
		RuleID     int    `json:"rule_id"`
		PathPrefix string `json:"path_prefix"`
		Reason     string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	id, err := security.AddWAFExclusion(a.DB, domain, req.RuleID, req.PathPrefix, req.Reason)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "waf.exclusion.add", domain, fmt.Sprintf("rule=%d path=%s", req.RuleID, req.PathPrefix))
	writeJSON(w, http.StatusCreated, map[string]any{"status": "created", "id": id})
}

func (a *App) handleDeleteWAFExclusion(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var exists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&exists); err != nil || exists == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "site not found"})
		return
	}
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if err := security.DeleteWAFExclusion(a.DB, domain, id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "waf.exclusion.delete", domain, strconv.Itoa(id))
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleToggleSiteWAF(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	domain := chi.URLParam(r, "domain")
	var req struct {
		Enabled  *bool  `json:"enabled"`
		Mode     string `json:"waf_mode"`
		Paranoia int    `json:"waf_paranoia"`
		Ruleset  string `json:"waf_ruleset"`
		Profile  string `json:"waf_profile"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if req.Mode == "" && req.Enabled == nil {
		// Fail closed: empty/ambiguous payload preserves existing WAF state instead of disabling it (W-01).
		current, err := security.GetSiteWAFConfig(a.DB, domain)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "site not found"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"domain": domain, "config": current, "unchanged": true})
		return
	}
	if req.Mode == "" && req.Enabled != nil {
		if err := security.SetSiteWAF(a.DB, domain, *req.Enabled); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		if err := a.applySiteWithRules(domain); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.waf", domain, fmt.Sprintf("enabled=%v", *req.Enabled))
		writeJSON(w, http.StatusOK, map[string]any{"domain": domain, "waf_enabled": *req.Enabled})
		return
	}
	cfg := security.WAFConfig{
		Mode:     req.Mode,
		Paranoia: req.Paranoia,
		Ruleset:  req.Ruleset,
		Profile:  req.Profile,
	}
	if err := security.SetSiteWAFConfig(a.DB, domain, cfg); err != nil {
		status := http.StatusBadRequest
		if strings.Contains(err.Error(), "not found") {
			status = http.StatusNotFound
		}
		writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	saved, _ := security.GetSiteWAFConfig(a.DB, domain)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "waf.config", domain, fmt.Sprintf("mode=%s paranoia=%d profile=%s ruleset=%s", saved.Mode, saved.Paranoia, saved.Profile, saved.Ruleset))
	writeJSON(w, http.StatusOK, map[string]any{"domain": domain, "config": saved})
}

func (a *App) handleListStacks(w http.ResponseWriter, r *http.Request) {
	stacks, err := a.Docker.ListStacks()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stacks": stacks})
}

func (a *App) handleListStackJobs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": a.Docker.ListDeployJobs(),
	})
}

func (a *App) startBgJob(name, template, msg string) *docker.DeployJob {
	a.bgMu.Lock()
	defer a.bgMu.Unlock()
	if a.bgJobs == nil {
		a.bgJobs = make(map[string]*docker.DeployJob)
	}
	j := &docker.DeployJob{
		Name:      name,
		Template:  template,
		Status:    "deploying",
		Message:   msg,
		StartedAt: time.Now().UTC().Format(time.RFC3339),
	}
	a.bgJobs[name] = j
	return j
}

func (a *App) finishBgJob(name, status, msg string) {
	a.bgMu.Lock()
	defer a.bgMu.Unlock()
	if j, ok := a.bgJobs[name]; ok {
		j.Status = status
		j.Message = msg
		j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
	}
}

func (a *App) isBgJobRunning(name string) bool {
	a.bgMu.RLock()
	defer a.bgMu.RUnlock()
	if j, ok := a.bgJobs[name]; ok && j.Status == "deploying" {
		return true
	}
	return false
}

func (a *App) handleListAllJobs(w http.ResponseWriter, r *http.Request) {
	jobs := a.Docker.ListDeployJobs()
	cutoff := time.Now().UTC().Add(-2 * time.Minute)
	a.bgMu.RLock()
	for _, j := range a.bgJobs {
		if j.Status == "deploying" {
			cp := *j
			jobs = append(jobs, cp)
			continue
		}
		if j.FinishedAt != "" {
			if t, err := time.Parse(time.RFC3339, j.FinishedAt); err == nil && t.After(cutoff) {
				cp := *j
				jobs = append(jobs, cp)
			}
		}
	}
	a.bgMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"jobs": jobs,
	})
}

func (a *App) handleDismissJob(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "job name is required"})
		return
	}
	a.Docker.DismissJob(req.Name)
	a.bgMu.Lock()
	if j, ok := a.bgJobs[req.Name]; ok && j.Status != "deploying" {
		delete(a.bgJobs, req.Name)
	}
	a.bgMu.Unlock()
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "job.dismiss", req.Name, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "dismissed"})
}

func (a *App) handleDeleteStack(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "stack name is required"})
		return
	}
	jobKey := "delete-" + name
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "deleting", "name": name})
		return
	}
	job := a.startBgJob(jobKey, "stack-delete", fmt.Sprintf("Deleting stack '%s' and its containers...", name))
	actor := auth.ActorFromContext(r)
	go func() {
		if err := a.Docker.DeleteStack(name); err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Delete '%s' failed: %v", name, err))
			return
		}
		db.RecordAudit(a.DB, actor, "stack.delete", name, "")
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Stack '%s' deleted", name))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": "deleting",
		"name":   name,
		"job":    job,
	})
}

func (a *App) handleDeployStack(w http.ResponseWriter, r *http.Request) {
	var req docker.DeployRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid deploy payload"})
		return
	}
	job, err := a.Docker.DeployAsync(req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "stack.deploy", req.Name, string(req.Template))
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":       "deploying",
		"compose_path": job.ComposePath,
		"job":          job,
	})
}

func (a *App) handleControlStack(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	action := chi.URLParam(r, "action")
	jobKey := "ctl-" + name
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": action, "stack": name, "action": action})
		return
	}
	verb := strings.ToUpper(action[:1]) + action[1:] + "ing"
	if action == "stop" {
		verb = "Stopping"
	}
	job := a.startBgJob(jobKey, "stack-"+action, fmt.Sprintf("%s stack '%s'...", verb, name))
	actor := auth.ActorFromContext(r)
	go func() {
		if err := a.Docker.ControlStack(name, action); err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Stack '%s' %s failed: %v", name, action, err))
			return
		}
		db.RecordAudit(a.DB, actor, "stack."+action, name, "")
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Stack '%s' %s completed.", name, action))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{
		"status": action,
		"stack":  name,
		"action": action,
		"job":    job,
	})
}

func (a *App) handleFirewallAllow(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Port  int    `json:"port"`
		Proto string `json:"proto"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Port <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid port"})
		return
	}
	if req.Proto == "" {
		req.Proto = "tcp"
	}
	if err := a.OSDriver.AllowPort(req.Port, req.Proto); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "firewall.allow", fmt.Sprintf("%d/%s", req.Port, req.Proto), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "allowed"})
}

func (a *App) handleFirewallBlockIP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP     string `json:"ip"`
		Reason string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidIPOrCIDR(req.IP) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid ip or CIDR is required"})
		return
	}
	req.IP = strings.TrimSpace(req.IP)
	if req.Reason == "" {
		req.Reason = "Blocked via VXPanel"
	} else if hasHTMLOrControlChars(req.Reason) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "reason must not contain <, >, or control characters"})
		return
	}
	if err := a.OSDriver.BlockIP(req.IP, req.Reason); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "firewall.block", req.IP, req.Reason)
	writeJSON(w, http.StatusOK, map[string]string{"status": "blocked", "ip": req.IP})
}

var allowedServiceUnits = map[string]bool{
	"caddy": true, "nginx": true, "docker": true, "crowdsec": true,
	"vxpanel": true, "mariadb": true, "redis": true, "vsftpd": true, "fail2ban": true,
}

func (a *App) handleGetFail2BanStatus(w http.ResponseWriter, r *http.Request) {
	status, _ := a.OSDriver.ServiceStatus("fail2ban")
	_, binErr := exec.LookPath("fail2ban-server")
	installed := binErr == nil || (status != "" && status != "unknown" && status != "not-found")
	writeJSON(w, http.StatusOK, map[string]any{
		"installed": installed,
		"active":    status == "active",
		"status":    status,
	})
}

func (a *App) handleToggleFail2Ban(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 4096)
	var req struct {
		Action string `json:"action"` // "disable" | "enable"
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	var sysArgs []string
	switch strings.ToLower(strings.TrimSpace(req.Action)) {
	case "disable", "stop":
		sysArgs = []string{"disable", "--now", "fail2ban"}
	case "enable", "start":
		sysArgs = []string{"enable", "--now", "fail2ban"}
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "action must be 'disable' or 'enable'"})
		return
	}
	if out, err := exec.Command("systemctl", sysArgs...).CombinedOutput(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": fmt.Sprintf("systemctl %s failed: %s", strings.Join(sysArgs, " "), strings.TrimSpace(string(out)))})
		return
	}
	status, _ := a.OSDriver.ServiceStatus("fail2ban")
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "security.fail2ban", "fail2ban", req.Action)
	writeJSON(w, http.StatusOK, map[string]any{"status": status, "active": status == "active"})
}

func (a *App) handleServiceAction(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	action := chi.URLParam(r, "action")
	if !allowedServiceUnits[name] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "service is not in allowlist"})
		return
	}

	if err := a.OSDriver.ManageService(name, action); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "service."+action, name, "")
	writeJSON(w, http.StatusOK, map[string]string{"service": name, "action": action})
}

func (a *App) handleListDecisions(w http.ResponseWriter, r *http.Request) {
	decisions, err := security.ListDecisions()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"decisions": decisions})
}

func (a *App) handleUnbanIP(w http.ResponseWriter, r *http.Request) {
	var req struct {
		IP string `json:"ip"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidIPOrCIDR(req.IP) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid ip or CIDR is required"})
		return
	}
	req.IP = strings.TrimSpace(req.IP)
	if err := security.UnbanIP(req.IP); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "security.unban", req.IP, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "unbanned", "ip": req.IP})
}

func (a *App) handleGetSSHStatus(w http.ResponseWriter, r *http.Request) {
	st, err := security.GetSSHStatus()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *App) handleUpdateSSH(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DisablePasswordAuth bool `json:"disable_password_auth"`
		Port                int  `json:"port"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if err := security.HardenSSH(req.DisablePasswordAuth, req.Port); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "security.ssh", "sshd_config", fmt.Sprintf("disable_pw=%v port=%d", req.DisablePasswordAuth, req.Port))
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (a *App) handleGetBackupConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := a.Backup.LoadConfig()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"interval_hours":        24,
			"region":                "us-east-1",
			"has_secret_access_key": false,
			"has_encryption_secret": false,
		})
		return
	}
	hasSecret := cfg.SecretAccessKey != ""
	hasEnc := cfg.EncryptionSecret != ""
	cfg.SecretAccessKey = ""
	cfg.EncryptionSecret = ""
	writeJSON(w, http.StatusOK, map[string]any{
		"endpoint":              cfg.Endpoint,
		"region":                cfg.Region,
		"bucket":                cfg.Bucket,
		"access_key_id":         cfg.AccessKeyID,
		"secret_access_key":     "",
		"encryption_secret":     "",
		"interval_hours":        cfg.IntervalHours,
		"enabled":               cfg.Enabled,
		"has_secret_access_key": hasSecret,
		"has_encryption_secret": hasEnc,
	})
}

func (a *App) handleSaveBackupConfig(w http.ResponseWriter, r *http.Request) {
	var cfg backup.S3Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid backup config"})
		return
	}
	if err := a.Backup.SaveConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "backup.config.save", cfg.Bucket, cfg.Endpoint)
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (a *App) handleRunBackup(w http.ResponseWriter, r *http.Request) {
	var cfg backup.S3Config
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid backup config"})
		return
	}
	if cfg.SecretAccessKey == "" {
		if saved, err := a.Backup.LoadConfig(); err == nil {
			cfg = saved
		}
	}
	key, err := a.Backup.RunNow(r.Context(), cfg)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "backup.run", key, cfg.Bucket)
	writeJSON(w, http.StatusOK, map[string]string{"status": "uploaded", "object_key": key})
}

func (a *App) handleSSLStatus(w http.ResponseWriter, r *http.Request) {
	results, err := a.SSL.CheckAll(r.Context())
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"certificates": results})
}

func (a *App) handleListCustomCerts(w http.ResponseWriter, r *http.Request) {
	certs, err := ssl.ListCustomCerts(a.DB)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"custom_certs": certs})
}

func (a *App) handleUploadCustomCert(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain  string `json:"domain"`
		CertPEM string `json:"cert_pem"`
		KeyPEM  string `json:"key_pem"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	rec, err := ssl.SaveCustomCert(a.DB, "/etc/vxpanel/certs/custom", req.Domain, req.CertPEM, req.KeyPEM)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	// Map certificate onto active proxy for this domain (preserving site_settings, rules & custom directives)
	var engine string
	if err = a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, rec.Domain).Scan(&engine); err == nil {
		if engine == string(proxy.EngineNginx) {
			_ = a.applySiteWithRules(rec.Domain)
		} else {
			_ = a.Proxy.Caddy.ApplyCustomCert(rec.Domain, rec.CertPath, rec.KeyPath)
		}
	}

	db.RecordAudit(a.DB, auth.ActorFromContext(r), "ssl.custom.upload", rec.Domain, rec.Issuer)
	writeJSON(w, http.StatusOK, map[string]any{"status": "mapped", "cert": rec})
}

func (a *App) handleIssueLetsEncrypt(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Domain string `json:"domain"`
		Email  string `json:"email"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	domain := strings.ToLower(strings.TrimSpace(req.Domain))
	email := strings.TrimSpace(req.Email)
	if !regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`).MatchString(domain) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid domain name"})
		return
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`).MatchString(email) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid email address is required"})
		return
	}

	var exists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&exists); err != nil || exists == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "domain is not configured as a site in VXPanel"})
		return
	}

	// Fail closed if the prerequisite ACME challenge route cannot be prepared (N-27).
	if err := a.Proxy.Caddy.EnsureACMERoute(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{
			"error": fmt.Sprintf("cannot prepare ACME challenge route: %s", err.Error()),
		})
		return
	}

	// jobKey is purely for UI status-bar tracking; serialization is owned exclusively by ssl.TryAcquireIssuance() (N-15, N-21).
	const jobKey = "ssl-letsencrypt"
	if !ssl.TryAcquireIssuance() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "another Let's Encrypt certificate issuance is already running; please wait a moment and try again"})
		return
	}
	actor := auth.ActorFromContext(r)
	a.startBgJob(jobKey, "ssl", fmt.Sprintf("Issuing Let's Encrypt SSL for %s...", domain))

	go func() {
		defer ssl.ReleaseIssuance()
		// Ensure Caddy has the /.well-known/acme-challenge/* webroot route loaded before Certbot runs (N-16)
		_ = a.applySiteWithRules(domain)
		rec, err := ssl.IssueLetsEncryptCertLocked(a.DB, "/etc/vxpanel/certs/custom", domain, email)
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("SSL issuance failed for %s: %s", domain, err.Error()))
			return
		}
		var engine string
		if err := a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, rec.Domain).Scan(&engine); err == nil {
			_, _ = a.DB.Exec(`UPDATE sites SET ssl_enabled = 1 WHERE domain = ?`, rec.Domain)
			if engine == string(proxy.EngineNginx) {
				if applyErr := a.applySiteWithRules(rec.Domain); applyErr != nil {
					a.finishBgJob(jobKey, "failed", fmt.Sprintf("Certificate issued for %s, but nginx reload failed: %s", domain, applyErr.Error()))
					return
				}
			} else {
				_ = a.Proxy.Caddy.ApplyCustomCert(rec.Domain, rec.CertPath, rec.KeyPath)
			}
		}
		db.RecordAudit(a.DB, actor, "ssl.letsencrypt.issue", rec.Domain, rec.Issuer)
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Let's Encrypt SSL issued and enabled for %s.", rec.Domain))
	}()

	writeJSON(w, http.StatusAccepted, map[string]any{
		"status":  "issuing",
		"domain":  domain,
		"message": fmt.Sprintf("Issuing Let's Encrypt SSL for %s in background. Caddy/Nginx will briefly restart during verification; check the top status bar and click Probe Now in ~15 seconds.", domain),
	})
}

func (a *App) handleDeleteCustomCert(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	if err := ssl.DeleteCustomCert(a.DB, domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "ssl.custom.delete", domain, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleListEvents(w http.ResponseWriter, r *http.Request) {
	evts, err := a.Events.ListRecentEvents(50)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evts})
}

func (a *App) handleEventStream(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	ch := a.Events.Subscribe()
	defer a.Events.Unsubscribe(ch)

	for {
		select {
		case <-r.Context().Done():
			return
		case evt, open := <-ch:
			if !open {
				return
			}
			b, _ := json.Marshal(evt)
			fmt.Fprintf(w, "data: %s\n\n", b)
			flusher.Flush()
		}
	}
}

func (a *App) handleListWebhooks(w http.ResponseWriter, r *http.Request) {
	hooks, err := a.Events.ListWebhooks()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"webhooks": hooks})
}

func (a *App) handleRegisterWebhook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.URL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "url is required"})
		return
	}
	if hasHTMLOrControlChars(req.Name) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "webhook name must not contain <, >, or control characters"})
		return
	}
	if err := a.Events.RegisterWebhook(req.Name, req.URL); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "webhook.register", req.Name, req.URL)
	writeJSON(w, http.StatusOK, map[string]string{"status": "registered", "url": req.URL})
}

func (a *App) handleDeleteWebhook(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid webhook id"})
		return
	}
	if err := a.Events.RemoveWebhook(id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "webhook.delete", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleSiteLogs(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	logType := r.URL.Query().Get("type")
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	var engine string
	_ = a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, domain).Scan(&engine)
	logs, err := proxy.ReadSiteLogs(domain, engine, logType, lines)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

func (a *App) handleStackLogs(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	tail, _ := strconv.Atoi(r.URL.Query().Get("tail"))
	logs, err := a.Docker.StackLogs(name, tail)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

func (a *App) handleClearSiteLogs(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	logType := r.URL.Query().Get("type")
	var engine string
	_ = a.DB.QueryRow(`SELECT proxy_engine FROM sites WHERE domain = ?`, domain).Scan(&engine)
	if err := proxy.ClearSiteLogs(domain, engine, logType); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.logs.clear", domain, logType)
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (a *App) handleClearStackLogs(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := a.Docker.ClearStackLogs(name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "stack.logs.clear", name, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (a *App) handleClearNativeAppLogs(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := apps.ClearNativeAppLogs(name); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "native_app.logs.clear", name, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (a *App) handleClearEvents(w http.ResponseWriter, r *http.Request) {
	if _, err := a.DB.Exec(`DELETE FROM event_logs`); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "events.clear", "all", "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "cleared"})
}

func (a *App) handleGetStackEnv(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	vars, err := a.Docker.GetStackEnv(name)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"vars": vars})
}

func (a *App) handleSaveStackEnv(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req struct {
		Vars         []docker.EnvVar `json:"vars"`
		ApplyRestart bool            `json:"apply_restart"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if !req.ApplyRestart {
		if err := a.Docker.SaveStackEnv(name, req.Vars, false); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		db.RecordAudit(a.DB, auth.ActorFromContext(r), "stack.env.save", name, "")
		writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
		return
	}
	jobKey := "env-" + name
	job := a.startBgJob(jobKey, "stack-env", fmt.Sprintf("Updating env vars & restarting '%s'...", name))
	actor := auth.ActorFromContext(r)
	go func() {
		if err := a.Docker.SaveStackEnv(name, req.Vars, true); err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Env update for '%s' failed: %v", name, err))
			return
		}
		db.RecordAudit(a.DB, actor, "stack.env.save_restart", name, "")
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Environment variables updated & '%s' restarted.", name))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "restarting", "job": job})
}

func (a *App) handleDeleteStackEnvKey(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	key := chi.URLParam(r, "key")
	if err := a.Docker.DeleteStackEnvKey(name, key, false); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "stack.env.delete", name, key)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleListCron(w http.ResponseWriter, r *http.Request) {
	jobs, err := a.Cron.List()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": jobs})
}

func (a *App) handleCreateCron(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string `json:"name"`
		Schedule string `json:"schedule"`
		Command  string `json:"command"`
		RunAs    string `json:"run_as"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	job, err := a.Cron.Create(req.Name, req.Schedule, req.Command, req.RunAs)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "cron.create", job.Name, job.Schedule)
	writeJSON(w, http.StatusCreated, map[string]any{"job": job})
}

func (a *App) handleUpdateCron(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var req struct {
		Name     string `json:"name"`
		Schedule string `json:"schedule"`
		Command  string `json:"command"`
		RunAs    string `json:"run_as"`
		Enabled  bool   `json:"enabled"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if err := a.Cron.Update(id, req.Name, req.Schedule, req.Command, req.RunAs, req.Enabled); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "cron.update", req.Name, req.Schedule)
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (a *App) handleDeleteCron(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if err := a.Cron.Delete(id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "cron.delete", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleRunCron(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	jobKey := fmt.Sprintf("cron-%d", id)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "cron.run", strconv.Itoa(id), "manual run")
	job := a.startBgJob(jobKey, "cron", fmt.Sprintf("Running cron job #%d...", id))
	go func() {
		out, rErr := a.Cron.RunNow(id)
		if rErr != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Cron #%d failed: %v", id, rErr))
			return
		}
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Cron #%d completed (%d bytes output).", id, len(out)))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "running", "job": job})
}

func (a *App) applySiteWithRules(domain string) error {
	var engine, upstream, settingsJSON string
	var sslEnabled, wafEnabled bool
	err := a.DB.QueryRow(`SELECT proxy_engine, upstream_target, ssl_enabled, waf_enabled, COALESCE(site_settings, '{}') FROM sites WHERE domain = ?`, domain).
		Scan(&engine, &upstream, &sslEnabled, &wafEnabled, &settingsJSON)
	if err != nil {
		return err
	}

	var cfg proxy.SiteConfig
	_ = json.Unmarshal([]byte(settingsJSON), &cfg)
	var probe map[string]json.RawMessage
	_ = json.Unmarshal([]byte(settingsJSON), &probe)
	if _, ok := probe["security_headers"]; !ok {
		cfg.SecurityHeaders = true
	}
	cfg.Domain = domain
	cfg.Engine = proxy.EngineType(engine)
	cfg.UpstreamTarget = upstream
	cfg.SSLEnabled = sslEnabled
	cfg.WAFEnabled = wafEnabled

	wafCfg, wafErr := security.GetSiteWAFConfig(a.DB, domain)
	if wafErr == nil {
		cfg.WAFEnabled = wafCfg.Enabled
		cfg.WAFMode = wafCfg.Mode
		cfg.WAFParanoia = wafCfg.Paranoia
		cfg.WAFRuleset = wafCfg.Ruleset
		cfg.WAFProfile = wafCfg.Profile
	}
	if cfg.Engine == proxy.EngineNginx && security.IsModSecAvailable() {
		cfg.ModSecAvailable = true
		if cfg.WAFEnabled && cfg.WAFMode != "off" {
			exclusions, _ := security.ListWAFExclusions(a.DB, domain)
			if err := security.WriteSiteModSecFiles(domain, wafCfg, exclusions); err != nil {
				log.Printf("[WAF] failed to write ModSecurity files for %s: %v", domain, err)
				cfg.ModSecAvailable = false
			}
		}
	} else if (cfg.Engine == proxy.EngineCaddy || cfg.Engine == "") && security.IsCorazaAvailable() {
		cfg.CorazaAvailable = true
		if cfg.WAFEnabled && cfg.WAFMode != "off" {
			exclusions, _ := security.ListWAFExclusions(a.DB, domain)
			directives, err := security.BuildCorazaDirectives(wafCfg, exclusions)
			if err != nil {
				log.Printf("[WAF] failed to build Coraza directives for %s: %v", domain, err)
				cfg.CorazaAvailable = false
			} else {
				cfg.WAFDirectives = directives
			}
		}
	}

	_ = a.DB.QueryRow(`SELECT cert_path, key_path FROM custom_certs WHERE domain = ?`, domain).Scan(&cfg.CustomCertPath, &cfg.CustomKeyPath)

	if rRows, rErr := a.DB.Query(`SELECT id, domain, rule_type, source_path, target_url, enabled FROM site_rules WHERE domain = ? ORDER BY id ASC`, domain); rErr == nil {
		for rRows.Next() {
			var sr proxy.SiteRule
			if rRows.Scan(&sr.ID, &sr.Domain, &sr.RuleType, &sr.SourcePath, &sr.TargetURL, &sr.Enabled) == nil {
				cfg.Rules = append(cfg.Rules, sr)
			}
		}
		rRows.Close()
	}
	return a.Proxy.UpsertSite(cfg)
}

func (a *App) handleListSiteRules(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	rows, err := a.DB.Query(`SELECT id, domain, rule_type, source_path, target_url, enabled FROM site_rules WHERE domain = ? ORDER BY id ASC`, domain)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	rules := make([]proxy.SiteRule, 0)
	for rows.Next() {
		var sr proxy.SiteRule
		if rows.Scan(&sr.ID, &sr.Domain, &sr.RuleType, &sr.SourcePath, &sr.TargetURL, &sr.Enabled) == nil {
			rules = append(rules, sr)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

func (a *App) handleCreateSiteRule(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var exists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&exists); err != nil || exists == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "domain is not configured as a site in VXPanel"})
		return
	}
	var req proxy.SiteRule
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.SourcePath == "" || req.TargetURL == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "source_path and target_url are required"})
		return
	}
	if strings.ContainsAny(req.SourcePath, "\r\n{};<>\"'") || strings.ContainsAny(req.TargetURL, "\r\n{};<>\"'") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid characters in source_path or target_url"})
		return
	}
	if req.RuleType == "" {
		req.RuleType = "redirect_301"
	}
	if _, err := a.DB.Exec(`INSERT INTO site_rules (domain, rule_type, source_path, target_url, enabled) VALUES (?, ?, ?, ?, 1)`,
		domain, req.RuleType, req.SourcePath, req.TargetURL); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.rule.create", domain, req.RuleType+" "+req.SourcePath)
	writeJSON(w, http.StatusCreated, map[string]string{"status": "created"})
}

func (a *App) handleDeleteSiteRule(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var exists int
	if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, domain).Scan(&exists); err != nil || exists == 0 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "domain is not configured as a site in VXPanel"})
		return
	}
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	_, _ = a.DB.Exec(`DELETE FROM site_rules WHERE id = ? AND domain = ?`, id, domain)
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.rule.delete", domain, strconv.Itoa(id))
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleGetSiteSettings(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var raw string
	_ = a.DB.QueryRow(`SELECT COALESCE(site_settings, '{}') FROM sites WHERE domain = ?`, domain).Scan(&raw)
	var s struct {
		ClientMaxBody    string `json:"client_max_body"`
		ProxyReadTimeout string `json:"proxy_read_timeout"`
		GzipEnabled      bool   `json:"gzip_enabled"`
		SecurityHeaders  bool   `json:"security_headers"`
		ProxyBuffering   bool   `json:"proxy_buffering"`
		ForceHTTPS       bool   `json:"force_https"`
		RedirectWWW      bool   `json:"redirect_www"`
		IndexFiles       string `json:"index_files"`
		CustomDirectives string `json:"custom_directives"`
		ApacheDirectives string `json:"apache_directives"`
	}
	_ = json.Unmarshal([]byte(raw), &s)
	var probe map[string]json.RawMessage
	_ = json.Unmarshal([]byte(raw), &probe)
	if _, ok := probe["security_headers"]; !ok {
		s.SecurityHeaders = true
	}
	if s.ClientMaxBody == "" {
		s.ClientMaxBody = "100M"
	}
	if s.ProxyReadTimeout == "" {
		s.ProxyReadTimeout = "300s"
	}
	if s.IndexFiles == "" {
		s.IndexFiles = "index.html index.htm index.php"
	}
	var certCount int
	_ = a.DB.QueryRow(`SELECT COUNT(*) FROM custom_certs WHERE domain = ?`, domain).Scan(&certCount)
	writeJSON(w, http.StatusOK, map[string]any{"settings": s, "has_custom_cert": certCount > 0})
}

func (a *App) handleSaveSiteSettings(w http.ResponseWriter, r *http.Request) {
	domain := chi.URLParam(r, "domain")
	var s struct {
		ClientMaxBody    string `json:"client_max_body"`
		ProxyReadTimeout string `json:"proxy_read_timeout"`
		GzipEnabled      bool   `json:"gzip_enabled"`
		SecurityHeaders  bool   `json:"security_headers"`
		ProxyBuffering   bool   `json:"proxy_buffering"`
		ForceHTTPS       bool   `json:"force_https"`
		RedirectWWW      bool   `json:"redirect_www"`
		IndexFiles       string `json:"index_files"`
		CustomDirectives string `json:"custom_directives"`
		ApacheDirectives string `json:"apache_directives"`
	}
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if s.RedirectWWW && strings.HasPrefix(strings.ToLower(domain), "www.") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "redirect_www cannot be enabled on a domain that already starts with 'www.'"})
		return
	}
	if s.RedirectWWW {
		var wwwExists int
		if err := a.DB.QueryRow(`SELECT COUNT(*) FROM sites WHERE domain = ?`, "www."+domain).Scan(&wwwExists); err != nil || wwwExists == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("create the 'www.%s' site route first before enabling Redirect non-www to www", domain)})
			return
		}
	}
	if s.ClientMaxBody != "" && !regexp.MustCompile(`^\d+[kKmMgG]?$`).MatchString(strings.TrimSpace(s.ClientMaxBody)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid client_max_body (e.g. 100M)"})
		return
	}
	if s.ProxyReadTimeout != "" && !regexp.MustCompile(`^\d+[smh]?$`).MatchString(strings.TrimSpace(s.ProxyReadTimeout)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid proxy_read_timeout (e.g. 300s)"})
		return
	}
	if s.IndexFiles != "" && !regexp.MustCompile(`^[A-Za-z0-9._ -]+$`).MatchString(strings.TrimSpace(s.IndexFiles)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid index_files"})
		return
	}
	if strings.ContainsAny(s.CustomDirectives+s.ApacheDirectives, "\x00") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "directives must not contain NUL bytes"})
		return
	}
	if err := validateCustomNginxDirectives(s.CustomDirectives); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(s)
	_, _ = a.DB.Exec(`UPDATE sites SET site_settings = ? WHERE domain = ?`, string(b), domain)
	if err := a.applySiteWithRules(domain); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "site.settings.save", domain, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func validateUpstreamTarget(target string) error {
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsAny(target, " \t\r\n;{}\"'") {
		return fmt.Errorf("invalid upstream_target")
	}
	upHost := strings.TrimPrefix(strings.TrimPrefix(target, "https://"), "http://")
	upHostNoPath := strings.SplitN(upHost, "/", 2)[0]
	upPort := ""
	if h, p, err := net.SplitHostPort(upHostNoPath); err == nil {
		upHost = h
		upPort = p
	} else {
		upHost = upHostNoPath
	}
	if upPort == "2019" {
		return fmt.Errorf("upstream_target cannot point to Caddy admin port 2019")
	}
	if strings.EqualFold(upHost, "metadata.google.internal") || strings.HasPrefix(upHost, "169.254.") || upHost == "0.0.0.0" {
		return fmt.Errorf("upstream_target cannot point to cloud metadata or unspecified endpoints")
	}
	if ip := net.ParseIP(upHost); ip != nil && !ip.IsLoopback() && (ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified()) {
		return fmt.Errorf("upstream_target must be a loopback or public address (non-loopback private ranges are blocked)")
	}
	return nil
}

var allowedNginxDirectives = map[string]bool{
	"location":              true,
	"proxy_pass":            true,
	"proxy_set_header":      true,
	"proxy_hide_header":     true,
	"proxy_redirect":        true,
	"proxy_buffering":       true,
	"proxy_cache":           true,
	"proxy_read_timeout":    true,
	"proxy_connect_timeout": true,
	"proxy_send_timeout":    true,
	"add_header":            true,
	"return":                true,
	"rewrite":               true,
	"try_files":             true,
	"client_max_body_size":  true,
	"set":                   true,
	"if":                    true,
	"gzip":                  true,
	"gzip_types":            true,
	"gzip_vary":             true,
	"gzip_proxied":          true,
	"gzip_comp_level":       true,
	"gzip_disable":          true,
	"expires":               true,
}

func validateCustomNginxDirectives(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	stmts, err := splitNginxStatements(raw)
	if err != nil {
		return err
	}
	for _, stmt := range stmts {
		if err := checkOneNginxDirective(stmt); err != nil {
			return err
		}
	}
	return nil
}

// splitNginxStatements extracts individual Nginx directive statements across lines,
// respecting quotes and # comments, and splitting on ';', '{', and '}'.
func splitNginxStatements(raw string) ([]string, error) {
	var stmts []string
	var cur strings.Builder
	var quote byte
	inComment := false

	flush := func() {
		s := strings.TrimSpace(cur.String())
		cur.Reset()
		if s != "" {
			stmts = append(stmts, s)
		}
	}

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if inComment {
			if ch == '\n' {
				inComment = false
			}
			continue
		}
		if quote != 0 {
			cur.WriteByte(ch)
			if ch == '\\' && i+1 < len(raw) {
				i++
				cur.WriteByte(raw[i])
				continue
			}
			if ch == quote {
				quote = 0
			}
			continue
		}
		switch ch {
		case '#':
			flush()
			inComment = true
		case '"', '\'':
			quote = ch
			cur.WriteByte(ch)
		case ';', '{', '}':
			flush()
		default:
			cur.WriteByte(ch)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("unterminated quote in custom_directives")
	}
	flush()
	return stmts, nil
}

func checkOneNginxDirective(stmt string) error {
	fields := strings.Fields(stmt)
	if len(fields) == 0 {
		return nil
	}
	dir := strings.ToLower(strings.TrimSuffix(fields[0], "("))
	if !allowedNginxDirectives[dir] {
		return fmt.Errorf("directive %q is not in the allowed Nginx reverse-proxy allowlist", dir)
	}
	if dir == "proxy_pass" && len(fields) >= 2 {
		target := strings.TrimSuffix(fields[1], ";")
		if strings.Contains(target, "$") {
			return fmt.Errorf("proxy_pass must use a literal address, not a variable")
		}
		if err := validateUpstreamTarget(target); err != nil {
			return fmt.Errorf("proxy_pass target rejected: %w", err)
		}
	}
	if dir == "try_files" {
		for _, arg := range fields[1:] {
			if strings.Contains(arg, "..") {
				return fmt.Errorf("try_files arguments must not contain '..'")
			}
		}
	}
	return nil
}

func (a *App) handleGetWebServerSettings(w http.ResponseWriter, r *http.Request) {
	def := apps.DefaultWebServerSettings()
	var raw string
	if err := a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'webserver_settings'`).Scan(&raw); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &def)
		// Refresh live installed flags
		live := apps.DefaultWebServerSettings()
		def.NginxInstalled = live.NginxInstalled
		def.ApacheInstalled = live.ApacheInstalled
		def.PHPInstalled = live.PHPInstalled
	}
	writeJSON(w, http.StatusOK, map[string]any{"settings": def})
}

func (a *App) handleSaveWebServerSettings(w http.ResponseWriter, r *http.Request) {
	var s apps.WebServerSettings
	if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if err := apps.ApplyWebServerSettings(s); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	b, _ := json.Marshal(s)
	_, _ = a.DB.Exec(`INSERT INTO settings (key, value) VALUES ('webserver_settings', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, string(b))
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "webserver.settings.save", "global", "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "applied"})
}

type BrandConfig struct {
	Enabled      bool   `json:"enabled"`
	Title        string `json:"title"`
	LoginBgColor string `json:"login_bg_color"`
	HasLogo      bool   `json:"has_logo"`
	HasFavicon   bool   `json:"has_favicon"`
	LogoPath     string `json:"logo_path,omitempty"`
	FaviconPath  string `json:"favicon_path,omitempty"`
}

func (a *App) loadBrandConfig() BrandConfig {
	cfg := BrandConfig{
		Enabled:      false,
		Title:        "VidexPulse Control Panel",
		LoginBgColor: "#020617",
	}
	var raw string
	if err := a.DB.QueryRow(`SELECT value FROM settings WHERE key = 'custom_brand'`).Scan(&raw); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &cfg)
	}
	if cfg.LogoPath != "" {
		if _, err := os.Stat(cfg.LogoPath); err != nil {
			cfg.HasLogo = false
		}
	}
	if cfg.FaviconPath != "" {
		if _, err := os.Stat(cfg.FaviconPath); err != nil {
			cfg.HasFavicon = false
		}
	}
	return cfg
}

func (a *App) saveBrandConfig(cfg BrandConfig) error {
	b, _ := json.Marshal(cfg)
	_, err := a.DB.Exec(
		`INSERT INTO settings (key, value) VALUES ('custom_brand', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(b),
	)
	return err
}

func (a *App) handleGetBrand(w http.ResponseWriter, r *http.Request) {
	cfg := a.loadBrandConfig()
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        cfg.Enabled,
		"title":          cfg.Title,
		"login_bg_color": cfg.LoginBgColor,
		"has_logo":       cfg.HasLogo,
		"has_favicon":    cfg.HasFavicon,
		"logo_url":       "/api/v1/brand/logo",
		"favicon_url":    "/api/v1/brand/favicon",
	})
}

func (a *App) handleSaveBrand(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled      bool   `json:"enabled"`
		Title        string `json:"title"`
		LoginBgColor string `json:"login_bg_color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	cfg := a.loadBrandConfig()
	cfg.Enabled = req.Enabled
	cfg.Title = strings.TrimSpace(req.Title)
	if cfg.Title == "" {
		cfg.Title = "VidexPulse Control Panel"
	} else if hasHTMLOrControlChars(cfg.Title) || strings.ContainsAny(cfg.Title, "\"'") {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "title must not contain <, >, quotes, or control characters"})
		return
	}
	bg := strings.TrimSpace(req.LoginBgColor)
	if bg == "" {
		cfg.LoginBgColor = "#020617"
	} else if regexp.MustCompile(`^#([0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`).MatchString(bg) {
		cfg.LoginBgColor = bg
	} else {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "login_bg_color must be a valid hex color (e.g. #020617)"})
		return
	}
	if err := a.saveBrandConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "brand.save", cfg.Title, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "saved"})
}

func (a *App) handleUploadBrandAsset(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid multipart upload"})
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.FormValue("kind")))
	if kind != "logo" && kind != "favicon" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "kind must be logo or favicon"})
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing file"})
		return
	}
	defer file.Close()

	ext := strings.ToLower(filepath.Ext(header.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg", ".webp", ".ico":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "allowed formats: png, jpg, webp, ico (svg disallowed)"})
		return
	}

	rawBytes, readErr := io.ReadAll(io.LimitReader(file, (5<<20)+1))
	if readErr != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "failed to read upload"})
		return
	}
	if len(rawBytes) > 5<<20 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "file exceeds 5MB limit"})
		return
	}
	mimeType := http.DetectContentType(rawBytes)
	validMagic := strings.HasPrefix(mimeType, "image/png") ||
		strings.HasPrefix(mimeType, "image/jpeg") ||
		strings.HasPrefix(mimeType, "image/webp") ||
		strings.HasPrefix(mimeType, "image/x-icon") ||
		strings.HasPrefix(mimeType, "image/vnd.microsoft.icon") ||
		(ext == ".ico" && len(rawBytes) >= 4 && bytes.Equal(rawBytes[:4], []byte{0x00, 0x00, 0x01, 0x00}))
	if !validMagic {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "uploaded file content does not match an allowed image format"})
		return
	}

	brandDir := filepath.Join(getEnv("VXPANEL_DATA_DIR", "/var/lib/vxpanel"), "brand")
	if err := os.MkdirAll(brandDir, 0755); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	destPath := filepath.Join(brandDir, kind+ext)
	if writeErr := os.WriteFile(destPath, rawBytes, 0644); writeErr != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": writeErr.Error()})
		return
	}

	cfg := a.loadBrandConfig()
	if kind == "logo" {
		cfg.HasLogo = true
		cfg.LogoPath = destPath
	} else {
		cfg.HasFavicon = true
		cfg.FaviconPath = destPath
	}
	if err := a.saveBrandConfig(cfg); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "brand.upload", kind, filepath.Base(destPath))
	writeJSON(w, http.StatusOK, map[string]string{"status": "uploaded", "kind": kind})
}

func (a *App) handleDeleteBrandAsset(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	cfg := a.loadBrandConfig()
	if kind == "logo" {
		if cfg.LogoPath != "" {
			_ = os.Remove(cfg.LogoPath)
		}
		cfg.HasLogo = false
		cfg.LogoPath = ""
	} else if kind == "favicon" {
		if cfg.FaviconPath != "" {
			_ = os.Remove(cfg.FaviconPath)
		}
		cfg.HasFavicon = false
		cfg.FaviconPath = ""
	} else {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid asset kind"})
		return
	}
	_ = a.saveBrandConfig(cfg)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "brand.delete", kind, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleServeBrandAsset(kind string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		cfg := a.loadBrandConfig()
		p := cfg.LogoPath
		if kind == "favicon" {
			p = cfg.FaviconPath
		}
		if p == "" {
			http.NotFound(w, r)
			return
		}
		if _, err := os.Stat(p); err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, p)
	}
}

func (a *App) handleSystemMemory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, monitor.GetMemoryBreakdown())
}

func (a *App) handleSystemStorage(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, monitor.GetStorageStats(a.Docker.BaseDir))
}

func (a *App) handleOptimizeDisk(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ClearLogs   bool `json:"clear_logs"`
		DockerPrune bool `json:"docker_prune"`
		PkgClean    bool `json:"pkg_clean"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	jobKey := "disk-optimize"
	job := a.startBgJob(jobKey, "disk-optimize", "Running disk optimization & log cleanup...")
	actor := auth.ActorFromContext(r)
	go func() {
		summary, err := monitor.OptimizeDisk(req.ClearLogs, req.DockerPrune, req.PkgClean)
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Disk optimization failed: %v", err))
			return
		}
		db.RecordAudit(a.DB, actor, "system.optimize_disk", "disk", summary)
		a.finishBgJob(jobKey, "running", summary)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "running", "job": job})
}

func (a *App) handleListRuntimes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"runtimes": apps.ListRuntimes()})
}

func (a *App) handleInstallRuntime(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Language string `json:"language"`
		Version  string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Language == "" || req.Version == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "language and version are required"})
		return
	}
	jobKey := fmt.Sprintf("runtime-%s-%s", req.Language, req.Version)
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "installing"})
		return
	}
	job := a.startBgJob(jobKey, "runtime-install", fmt.Sprintf("Installing %s %s...", req.Language, req.Version))
	actor := auth.ActorFromContext(r)
	go func() {
		msg, err := apps.InstallRuntime(req.Language, req.Version)
		if err != nil {
			a.finishBgJob(jobKey, "failed", err.Error())
			return
		}
		db.RecordAudit(a.DB, actor, "runtime.install", req.Language, req.Version)
		a.finishBgJob(jobKey, "running", msg)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "installing", "job": job})
}

func (a *App) handleUninstallRuntime(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Language string `json:"language"`
		Version  string `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Language == "" || req.Version == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "language and version are required"})
		return
	}
	jobKey := fmt.Sprintf("runtime-uninstall-%s-%s", req.Language, req.Version)
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "uninstalling"})
		return
	}
	job := a.startBgJob(jobKey, "runtime-uninstall", fmt.Sprintf("Uninstalling %s %s...", req.Language, req.Version))
	actor := auth.ActorFromContext(r)
	go func() {
		msg, err := apps.UninstallRuntime(req.Language, req.Version)
		if err != nil {
			a.finishBgJob(jobKey, "failed", err.Error())
			return
		}
		db.RecordAudit(a.DB, actor, "runtime.uninstall", req.Language, req.Version)
		a.finishBgJob(jobKey, "running", msg)
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "uninstalling", "job": job})
}

func (a *App) handleFirewallRules(w http.ResponseWriter, r *http.Request) {
	rules, err := osdriver.FirewallStatus(a.OSDriver.Info().Family)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error(), "rules": rules})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"rules": rules})
}

func (a *App) handleFirewallDeny(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Port  int    `json:"port"`
		Proto string `json:"proto"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Port <= 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid port"})
		return
	}
	if req.Proto == "" {
		req.Proto = "tcp"
	}
	if err := a.OSDriver.DenyPort(req.Port, req.Proto); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "firewall.deny", fmt.Sprintf("%d/%s", req.Port, req.Proto), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "denied"})
}

func (a *App) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := a.DB.Query(`SELECT id, username, role, totp_enabled, created_at FROM users ORDER BY id ASC`)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	defer rows.Close()
	type userRow struct {
		ID          int    `json:"id"`
		Username    string `json:"username"`
		Role        string `json:"role"`
		TOTPEnabled bool   `json:"totp_enabled"`
		CreatedAt   string `json:"created_at"`
	}
	var users []userRow
	for rows.Next() {
		var u userRow
		if err := rows.Scan(&u.ID, &u.Username, &u.Role, &u.TOTPEnabled, &u.CreatedAt); err == nil {
			users = append(users, u)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (a *App) handleCreateUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidUsername(strings.TrimSpace(req.Username)) || len(req.Password) < 8 || hasHTMLOrControlChars(req.Password) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "username (3-32 chars: letters, numbers, ., _, -) and valid password (min 8 chars, no <, >, or control chars) required"})
		return
	}
	if req.Role == "" {
		req.Role = "admin"
	}
	switch req.Role {
	case "admin", "operator", "viewer":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "role must be admin, operator, or viewer"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if _, err := a.DB.Exec(`INSERT INTO users (username, password_hash, role) VALUES (?, ?, ?)`, strings.TrimSpace(req.Username), string(hash), req.Role); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "user.create", req.Username, req.Role)
	writeJSON(w, http.StatusOK, map[string]string{"status": "created"})
}

func (a *App) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if claims, ok := r.Context().Value(auth.UserContextKey).(*auth.Claims); ok && claims.UserID == id {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot delete currently logged-in user"})
		return
	}
	var targetRole, targetName string
	if err := a.DB.QueryRow(`SELECT username, role FROM users WHERE id = ?`, id).Scan(&targetName, &targetRole); err != nil {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "user not found"})
		return
	}
	if targetRole == "admin" {
		var adminCount int
		_ = a.DB.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&adminCount)
		if adminCount <= 1 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot delete the last remaining admin user"})
			return
		}
	}
	_, _ = a.DB.Exec(`DELETE FROM users WHERE id = ?`, id)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "user.delete", targetName, strconv.Itoa(id))
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleResetUserPassword(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Password) < 8 || hasHTMLOrControlChars(req.Password) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "password must be at least 8 characters and must not contain <, >, or control characters"})
		return
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	_, _ = a.DB.Exec(`UPDATE users SET password_hash = ?, token_version = COALESCE(token_version, 1) + 1 WHERE id = ?`, string(hash), id)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "user.reset_password", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "password reset"})
}

func (a *App) handleResetUser2FA(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	_, _ = a.DB.Exec(`UPDATE users SET totp_enabled = 0, totp_secret = '', token_version = COALESCE(token_version, 1) + 1 WHERE id = ?`, id)
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "user.reset_2fa", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "2fa reset"})
}

func (a *App) handleListDatabases(w http.ResponseWriter, r *http.Request) {
	out, _ := exec.Command("docker", "ps", "--format", "{{.Names}}").CombinedOutput()
	var containers []string
	pmaRunning := false
	type dbItem struct {
		Container string `json:"container"`
		Database  string `json:"database"`
		DBUser    string `json:"db_user"`
		StackName string `json:"stack_name"`
	}
	var dbs []dbItem

	// Load known stack db_user/db_name metadata
	type stackDBMeta struct {
		Name     string
		DBName   string
		User     string
		Template string
	}
	stackByDB := map[string]stackDBMeta{}
	var allStackDBs []stackDBMeta
	if sRows, sErr := a.DB.Query(`SELECT name, db_name, db_user, template FROM stacks WHERE template = 'wordpress' AND db_name != ''`); sErr == nil {
		for sRows.Next() {
			var m stackDBMeta
			if sRows.Scan(&m.Name, &m.DBName, &m.User, &m.Template) == nil {
				stackByDB[m.DBName] = m
				allStackDBs = append(allStackDBs, m)
			}
		}
		sRows.Close()
	}

	// Check if phpMyAdmin (:8088) is mapped to a domain in sites
	pmaDomain := ""
	_ = a.DB.QueryRow(`SELECT domain FROM sites WHERE upstream_target IN ('127.0.0.1:8088', 'localhost:8088', 'http://127.0.0.1:8088', 'https://127.0.0.1:8088') LIMIT 1`).Scan(&pmaDomain)

	seenDBs := map[string]bool{}
	for _, name := range strings.Split(string(out), "\n") {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if strings.Contains(name, "phpmyadmin") {
			pmaRunning = true
		}
		if strings.Contains(name, "db") || strings.Contains(name, "mariadb") || strings.Contains(name, "mysql") {
			containers = append(containers, name)
			qOut, err := exec.Command("docker", "exec", name, "sh", "-c", `mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" -Nse "SHOW DATABASES;" 2>/dev/null || mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -Nse "SHOW DATABASES;" 2>/dev/null`).CombinedOutput()
			if err == nil {
				for _, dbName := range strings.Split(string(qOut), "\n") {
					dbName = strings.TrimSpace(dbName)
					if dbName != "" && dbName != "information_schema" && dbName != "performance_schema" && dbName != "mysql" && dbName != "sys" {
						meta := stackByDB[dbName]
						dbUser := meta.User
						if dbUser == "" {
							dbUser = "root"
						}
						seenDBs[dbName] = true
						dbs = append(dbs, dbItem{
							Container: name,
							Database:  dbName,
							DBUser:    dbUser,
							StackName: meta.Name,
						})
					}
				}
			}
		}
	}

	// Ensure databases for deployed stacks (e.g. WordPress + Redis) are always listed
	// even if the DB container is still initializing or root credentials were changed.
	for _, m := range allStackDBs {
		if seenDBs[m.DBName] {
			continue
		}
		matchedContainer := m.Name + "-db-1"
		for _, c := range containers {
			if strings.HasPrefix(c, m.Name+"-") || strings.HasPrefix(c, m.Name+"_") {
				matchedContainer = c
				break
			}
		}
		dbUser := m.User
		if dbUser == "" {
			dbUser = "root"
		}
		dbs = append(dbs, dbItem{
			Container: matchedContainer,
			Database:  m.DBName,
			DBUser:    dbUser,
			StackName: m.Name,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"containers":         containers,
		"databases":          dbs,
		"phpmyadmin_running": pmaRunning,
		"phpmyadmin_domain":  pmaDomain,
	})
}

var validDBNameRe = regexp.MustCompile(`^[a-zA-Z0-9_$-]{1,64}$`)

func readContainerDBRootPassword(container string) (string, error) {
	out, err := exec.Command("docker", "inspect", "--format", "{{range .Config.Env}}{{println .}}{{end}}", container).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("inspect container %s failed: %w", container, err)
	}
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "MARIADB_ROOT_PASSWORD=") {
			return strings.TrimPrefix(line, "MARIADB_ROOT_PASSWORD="), nil
		}
		if strings.HasPrefix(line, "MYSQL_ROOT_PASSWORD=") {
			return strings.TrimPrefix(line, "MYSQL_ROOT_PASSWORD="), nil
		}
	}
	return "", fmt.Errorf("no MariaDB/MySQL root password found in container %s", container)
}

func (a *App) cleanupExpiredPMASessionsLocked(now time.Time) {
	for k, v := range a.pmaTokens {
		if now.After(v.ExpiresAt) {
			delete(a.pmaTokens, k)
		}
	}
	for k, v := range a.pmaSessions {
		if now.After(v.ExpiresAt) {
			delete(a.pmaSessions, k)
		}
	}
}

func (a *App) handleCreatePMASession(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Container string `json:"container"`
		Database  string `json:"database"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidContainerName(req.Container) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid MariaDB container is required"})
		return
	}
	if req.Database != "" && !validDBNameRe.MatchString(req.Database) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid database name"})
		return
	}
	rootPass, err := readContainerDBRootPassword(req.Container)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	tokBytes := make([]byte, 32)
	if _, err := rand.Read(tokBytes); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "failed to generate session token"})
		return
	}
	token := hex.EncodeToString(tokBytes)
	now := time.Now()
	actor := auth.ActorFromContext(r)

	a.pmaMu.Lock()
	a.cleanupExpiredPMASessionsLocked(now)
	if len(a.pmaTokens) >= 256 {
		a.pmaMu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "too many pending phpMyAdmin sessions; try again shortly"})
		return
	}
	a.pmaTokens[token] = &pmaSession{
		Container: req.Container,
		Database:  req.Database,
		User:      "root",
		Password:  rootPass,
		Actor:     actor,
		ExpiresAt: now.Add(60 * time.Second),
	}
	a.pmaMu.Unlock()

	db.RecordAudit(a.DB, actor, "database.pma_session", req.Container, req.Database)
	writeJSON(w, http.StatusOK, map[string]string{
		"sso_url": "/pma/vxpanel-sso",
		"token":   token,
	})
}

func (a *App) handlePMASSOLogin(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		http.Error(w, "Method not allowed: use POST to exchange the phpMyAdmin SSO token.", http.StatusMethodNotAllowed)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4096) // Prevent unauthenticated multipart disk spill (N-12)
	token := strings.TrimSpace(r.FormValue("token"))
	if token == "" {
		var body struct {
			Token string `json:"token"`
		}
		if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body); err == nil {
			token = strings.TrimSpace(body.Token)
		}
	}
	if len(token) != 64 {
		http.Error(w, "Invalid or missing phpMyAdmin session token.", http.StatusForbidden)
		return
	}
	now := time.Now()
	a.pmaMu.Lock()
	a.cleanupExpiredPMASessionsLocked(now)
	sess, ok := a.pmaTokens[token]
	if ok {
		delete(a.pmaTokens, token) // single-use token
	}
	if !ok || now.After(sess.ExpiresAt) {
		a.pmaMu.Unlock()
		http.Error(w, "phpMyAdmin session token expired or already used. Please launch again from Databases.", http.StatusForbidden)
		return
	}
	sidBytes := make([]byte, 32)
	if _, err := rand.Read(sidBytes); err != nil {
		a.pmaMu.Unlock()
		http.Error(w, "Failed to generate phpMyAdmin session.", http.StatusInternalServerError)
		return
	}
	sid := hex.EncodeToString(sidBytes)
	if len(a.pmaSessions) >= 256 {
		for k := range a.pmaSessions {
			delete(a.pmaSessions, k)
			break
		}
	}
	sess.ExpiresAt = now.Add(2 * time.Hour)
	a.pmaSessions[sid] = sess
	a.pmaMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     "vx_pma_auth",
		Value:    sid,
		Path:     "/pma/",
		MaxAge:   7200,
		HttpOnly: true,
		Secure:   r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https"),
		SameSite: http.SameSiteStrictMode,
	})
	dest := "/pma/"
	if sess.Database != "" {
		dest = "/pma/index.php?route=/database/structure&db=" + url.QueryEscape(sess.Database)
	}
	http.Redirect(w, r, dest, http.StatusSeeOther)
}

func (a *App) newPMAReverseProxy() http.Handler {
	target, _ := url.Parse("http://127.0.0.1:8088")
	rp := httputil.NewSingleHostReverseProxy(target)
	rp.Transport = &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   15 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		ResponseHeaderTimeout: 10 * time.Minute,
		IdleConnTimeout:       90 * time.Second,
	}
	rp.ModifyResponse = func(resp *http.Response) error {
		if loc := resp.Header.Get("Location"); loc != "" {
			for _, prefix := range []string{"http://127.0.0.1:8088/", "https://127.0.0.1:8088/", "http://localhost:8088/", "https://localhost:8088/"} {
				loc = strings.Replace(loc, prefix, "/pma/", 1)
			}
			resp.Header.Set("Location", loc)
		}
		h := resp.Header
		h.Del("X-VX-PMA-Host")
		h.Del("X-VX-PMA-User")
		h.Del("X-VX-PMA-Pass")
		h.Del("X-VX-PMA-DB")
		h.Del("X-Frame-Options")
		h.Del("X-Content-Type-Options")
		h.Del("Referrer-Policy")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		// phpMyAdmin requires inline scripts/eval for its UI & AJAX import progress bar
		h.Set("Content-Security-Policy", "default-src 'self' data: blob:; script-src 'self' 'unsafe-inline' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; frame-ancestors 'self'; form-action 'self';")
		return nil
	}
	rp.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
		http.Error(w, "phpMyAdmin backend (127.0.0.1:8088) is not reachable. Deploy or restart phpMyAdmin in Databases.", http.StatusBadGateway)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ck, err := r.Cookie("vx_pma_auth")
		if err != nil || len(ck.Value) != 64 {
			http.Error(w, "Unauthorized: please open phpMyAdmin from VXPanel -> Databases.", http.StatusUnauthorized)
			return
		}
		now := time.Now()
		a.pmaMu.Lock()
		a.cleanupExpiredPMASessionsLocked(now)
		sess, ok := a.pmaSessions[ck.Value]
		a.pmaMu.Unlock()
		if !ok || now.After(sess.ExpiresAt) {
			http.Error(w, "phpMyAdmin session expired. Please open phpMyAdmin again from VXPanel -> Databases.", http.StatusUnauthorized)
			return
		}

		if r.Method == http.MethodGet && r.URL.Path == "/pma/index.php" && r.URL.Query().Get("route") == "/import" {
			dest := "/pma/index.php?route=/server/import"
			if sess.Database != "" {
				dest = "/pma/index.php?route=/database/structure&db=" + url.QueryEscape(sess.Database)
			}
			http.Redirect(w, r, dest, http.StatusFound)
			return
		}

		// Strip any client-supplied credential headers before injecting server-verified session values
		r.Header.Del("X-VX-PMA-Host")
		r.Header.Del("X-VX-PMA-User")
		r.Header.Del("X-VX-PMA-Pass")
		r.Header.Del("X-VX-PMA-DB")
		r.Header.Set("X-VX-PMA-Host", sess.Container)
		r.Header.Set("X-VX-PMA-User", sess.User)
		r.Header.Set("X-VX-PMA-Pass", sess.Password)
		r.Header.Set("X-VX-PMA-DB", sess.Database)
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			r.Header.Set("X-Forwarded-Proto", "https")
		} else {
			r.Header.Set("X-Forwarded-Proto", "http")
		}
		if r.Host != "" {
			r.Header.Set("X-Forwarded-Host", r.Host)
		}
		http.StripPrefix("/pma", rp).ServeHTTP(w, r)
	})
}

func (a *App) handleUpdateDatabasePassword(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Container string `json:"container"`
		Username  string `json:"username"`
		Password  string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidContainerName(req.Container) || len(req.Password) < 6 || hasHTMLOrControlChars(req.Password) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid container and password (min 6 chars, no <, >, or control chars) are required"})
		return
	}
	cleanUser := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, req.Username)
	if cleanUser == "" {
		cleanUser = "root"
	}
	// With NO_BACKSLASH_ESCAPES enabled, only single quotes need doubling (doubling '\' corrupts passwords containing '\').
	// Pass SQL via stdin and root password via MYSQL_PWD so neither password appears in /proc/<pid>/cmdline.
	escapedPass := strings.ReplaceAll(req.Password, "'", "''")
	sqlStmt := fmt.Sprintf("SET sql_mode='NO_BACKSLASH_ESCAPES'; ALTER USER IF EXISTS '%s'@'%%' IDENTIFIED BY '%s'; ALTER USER IF EXISTS '%s'@'localhost' IDENTIFIED BY '%s'; FLUSH PRIVILEGES;", cleanUser, escapedPass, cleanUser, escapedPass)
	cmd := exec.Command("docker", "exec", "-i", req.Container, "sh", "-c", `export MYSQL_PWD="${MARIADB_ROOT_PASSWORD:-$MYSQL_ROOT_PASSWORD}"; if command -v mariadb >/dev/null 2>&1; then exec mariadb -uroot; else exec mysql -uroot; fi`)
	cmd.Stdin = strings.NewReader(sqlStmt)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := strings.TrimSpace(string(out))
		log.Printf("[DB] ALTER USER failed for %s/%s: %v (%s)", req.Container, cleanUser, err, msg)
		if msg == "" {
			msg = err.Error()
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": msg})
		return
	}
	// Automatically sync changed DB credentials (root or app user) into the matching
	// stack's docker-compose.yml and recreate affected containers in background.
	syncedStack := ""
	if rows, qErr := a.DB.Query(`SELECT name, template, db_user, compose_path FROM stacks WHERE compose_path != ''`); qErr == nil {
		type stackMatch struct {
			name        string
			template    string
			dbUser      string
			composePath string
		}
		var matches []stackMatch
		for rows.Next() {
			var m stackMatch
			if rows.Scan(&m.name, &m.template, &m.dbUser, &m.composePath) == nil {
				containerMatches := strings.HasPrefix(req.Container, m.name+"-") ||
					strings.HasPrefix(req.Container, m.name+"_") ||
					(m.template == "mariadb" && req.Container == "vxpanel_mariadb")
				if !containerMatches {
					continue
				}
				if cleanUser == "root" || m.dbUser == cleanUser || m.dbUser == "" {
					matches = append(matches, m)
				}
			}
		}
		rows.Close()
		for _, m := range matches {
			changed, err := updateComposeDBPassword(m.composePath, cleanUser, req.Password)
			if err != nil {
				log.Printf("[DB] failed to sync compose file %s for stack %s: %v", m.composePath, m.name, err)
				continue
			}
			if changed {
				syncedStack = m.name
				jobKey := "stack-pw-" + m.name
				a.startBgJob(jobKey, m.template, fmt.Sprintf("Syncing new DB password & restarting stack '%s'...", m.name))
				go func(stackName, cp, jk string) {
					upCmd := exec.Command("docker", "compose", "-f", cp, "up", "-d")
					if out, err := upCmd.CombinedOutput(); err != nil {
						a.finishBgJob(jk, "failed", fmt.Sprintf("Stack '%s' restart failed after DB password change: %s", stackName, strings.TrimSpace(string(out))))
						return
					}
					a.finishBgJob(jk, "running", fmt.Sprintf("Stack '%s' synced with new DB password and restarted.", stackName))
				}(m.name, m.composePath, jobKey)
			}
		}
	}

	db.RecordAudit(a.DB, auth.ActorFromContext(r), "database.password", req.Container+"/"+cleanUser, syncedStack)
	writeJSON(w, http.StatusOK, map[string]string{
		"status":       "password updated",
		"username":     cleanUser,
		"synced_stack": syncedStack,
	})
}

func updateComposeDBPassword(composePath, dbUser, newPass string) (bool, error) {
	cleanPath := filepath.Clean(composePath)
	stacksRoot := filepath.Clean(getEnv("VXPANEL_DATA_DIR", "/var/lib/vxpanel") + "/stacks")
	if !strings.HasPrefix(cleanPath, stacksRoot+string(os.PathSeparator)) {
		return false, fmt.Errorf("compose path outside stacks root: %s", cleanPath)
	}
	raw, err := os.ReadFile(cleanPath)
	if err != nil {
		return false, err
	}
	// Escape '$' as '$$' so Docker Compose does not interpolate password substrings as env vars.
	composeSafe := strings.ReplaceAll(newPass, "$", "$$")
	yamlQuoted := "'" + strings.ReplaceAll(composeSafe, "'", "''") + "'"
	lines := strings.Split(string(raw), "\n")
	keys := []string{"WORDPRESS_DB_PASSWORD:", "MARIADB_PASSWORD:", "MYSQL_PASSWORD:", "DB_PASSWORD:", "DB_POSTGRESDB_PASSWORD:"}
	if dbUser == "root" {
		keys = []string{"MARIADB_ROOT_PASSWORD:", "MYSQL_ROOT_PASSWORD:"}
	}
	changed := false
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(trimmed)]
		for _, k := range keys {
			if strings.HasPrefix(trimmed, k) {
				lines[i] = indent + k + " " + yamlQuoted
				changed = true
				break
			}
		}
	}
	if !changed {
		return false, nil
	}
	tmpPath := cleanPath + ".vxtmp"
	if err := os.WriteFile(tmpPath, []byte(strings.Join(lines, "\n")), 0600); err != nil {
		return false, err
	}
	return true, os.Rename(tmpPath, cleanPath)
}

func (a *App) handleListFTPUsers(w http.ResponseWriter, r *http.Request) {
	users, err := a.FTP.ListUsers()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"users":          users,
		"service_status": a.FTP.ServiceStatus(),
	})
}

func (a *App) handleCreateFTPUser(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Username  string `json:"username"`
		Password  string `json:"password"`
		HomeDir   string `json:"home_dir"`
		StackName string `json:"stack_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	cleanUser, cleanHome, err := ftp.ValidateCreateUser(req.Username, req.Password, req.HomeDir)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	jobKey := "ftp-" + cleanUser
	if a.isBgJobRunning(jobKey) {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "creating", "username": cleanUser})
		return
	}
	job := a.startBgJob(jobKey, "ftp", fmt.Sprintf("Creating FTP user '%s' (configuring vsftpd if needed)...", cleanUser))
	actor := auth.ActorFromContext(r)
	go func() {
		u, err := a.FTP.CreateUser(cleanUser, req.Password, cleanHome, req.StackName)
		if err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Create FTP user '%s' failed: %v", cleanUser, err))
			return
		}
		db.RecordAudit(a.DB, actor, "ftp.create", u.Username, u.HomeDir)
		a.finishBgJob(jobKey, "running", fmt.Sprintf("FTP user '%s' created (chroot: %s)", u.Username, u.HomeDir))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "creating", "username": cleanUser, "job": job})
}

func (a *App) handleUpdateFTPPassword(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	if err := a.FTP.UpdatePassword(id, req.Password); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "ftp.password", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "password updated"})
}

func (a *App) handleDeleteFTPUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.Atoi(chi.URLParam(r, "id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid id"})
		return
	}
	if err := a.FTP.DeleteUser(id); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "ftp.delete", strconv.Itoa(id), "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (a *App) handleCreateDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Container string `json:"container"`
		Database  string `json:"database"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || !isValidContainerName(req.Container) || req.Database == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid container and database are required"})
		return
	}
	cleanDB := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, req.Database)
	if cleanDB == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "database name must contain letters, numbers, or underscores"})
		return
	}
	sqlStmt := "CREATE DATABASE IF NOT EXISTS `" + cleanDB + "`;"
	jobKey := "db-" + cleanDB
	job := a.startBgJob(jobKey, "database", fmt.Sprintf("Creating database '%s' in %s...", cleanDB, req.Container))
	actor := auth.ActorFromContext(r)
	go func() {
		cmd := exec.Command("docker", "exec", "-e", "VX_SQL="+sqlStmt, req.Container, "sh", "-c", `mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" -e "$VX_SQL" 2>/dev/null || mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$VX_SQL"`)
		if out, err := cmd.CombinedOutput(); err != nil {
			a.finishBgJob(jobKey, "failed", fmt.Sprintf("Create database '%s' failed: %s", cleanDB, strings.TrimSpace(string(out))))
			return
		}
		db.RecordAudit(a.DB, actor, "database.create", cleanDB, req.Container)
		a.finishBgJob(jobKey, "running", fmt.Sprintf("Database '%s' created", cleanDB))
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "creating", "database": cleanDB, "job": job})
}

func (a *App) handleDeleteDatabase(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Container string `json:"container"`
		Database  string `json:"database"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Container == "" {
		req.Container = r.URL.Query().Get("container")
	}
	if req.Database == "" {
		req.Database = r.URL.Query().Get("database")
	}
	if !isValidContainerName(req.Container) || req.Database == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "valid container and database are required"})
		return
	}
	cleanDB := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
			return r
		}
		return -1
	}, req.Database)
	switch cleanDB {
	case "", "mysql", "information_schema", "performance_schema", "sys":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot delete system or invalid database"})
		return
	}

	var stackName string
	if err := a.DB.QueryRow(`SELECT name FROM stacks WHERE db_name = ? LIMIT 1`, cleanDB).Scan(&stackName); err == nil && stackName != "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{
			"error": fmt.Sprintf("Database '%s' belongs to stack '%s'. Delete that stack in AI & App Stacks to remove its database.", cleanDB, stackName),
		})
		return
	}

	sqlStmt := "DROP DATABASE IF EXISTS `" + cleanDB + "`;"
	cmd := exec.Command("docker", "exec", "-e", "VX_SQL="+sqlStmt, req.Container, "sh", "-c", `mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" -e "$VX_SQL" 2>/dev/null || mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$VX_SQL"`)
	if out, err := cmd.CombinedOutput(); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": strings.TrimSpace(string(out))})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "database.delete", cleanDB, req.Container)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "database": cleanDB})
}

func (a *App) handleVisitors(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	if days <= 0 {
		days = 10
	}
	report := monitor.GetVisitorReport(a.DB, days)
	writeJSON(w, http.StatusOK, report)
}

func (a *App) handleSecurityStatus(w http.ResponseWriter, r *http.Request) {
	a.bgMu.RLock()
	last := a.lastScan
	a.bgMu.RUnlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"trivy_available": security.IsTrivyInstalled(),
		"scanning":        a.isBgJobRunning("vuln-scan") || a.isBgJobRunning("install-trivy"),
		"last_report":     last,
	})
}

func (a *App) handleSecurityScan(w http.ResponseWriter, r *http.Request) {
	if a.isBgJobRunning("vuln-scan") {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "scanning"})
		return
	}
	job := a.startBgJob("vuln-scan", "security", "Running vulnerability & OS update scan...")
	family := a.OSDriver.Info().Family
	actor := auth.ActorFromContext(r)
	go func() {
		report := security.RunVulnerabilityScan(a.DB, family)
		a.bgMu.Lock()
		a.lastScan = report
		a.bgMu.Unlock()
		db.RecordAudit(a.DB, actor, "security.scan", "system", "")
		a.finishBgJob("vuln-scan", "running", "Vulnerability & update scan complete")
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "scanning", "job": job})
}

func (a *App) handleInstallTrivy(w http.ResponseWriter, r *http.Request) {
	if a.isBgJobRunning("install-trivy") {
		writeJSON(w, http.StatusAccepted, map[string]any{"status": "installing"})
		return
	}
	job := a.startBgJob("install-trivy", "security", "Installing Trivy CVE scanner...")
	actor := auth.ActorFromContext(r)
	go func() {
		if err := security.InstallTrivy(); err != nil {
			a.finishBgJob("install-trivy", "failed", fmt.Sprintf("Trivy install failed: %v", err))
			return
		}
		db.RecordAudit(a.DB, actor, "security.install_trivy", "trivy", "")
		a.finishBgJob("install-trivy", "running", "Trivy CVE scanner installed")
	}()
	writeJSON(w, http.StatusAccepted, map[string]any{"status": "installing", "job": job})
}

func (a *App) handleListNativeApps(w http.ResponseWriter, r *http.Request) {
	list, err := apps.ListNativeApps(a.DB)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"apps": list})
}

func (a *App) handleDeployNativeApp(w http.ResponseWriter, r *http.Request) {
	var req apps.NativeAppRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	rec, err := apps.DeployNativeApp(a.DB, a.OSDriver, req)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "native_app.deploy", rec.Name, rec.Runtime)
	writeJSON(w, http.StatusOK, map[string]any{"status": "deployed", "app": rec})
}

func (a *App) handleUpdateNativeAppRuntime(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	var req struct {
		RuntimeVersion string `json:"runtime_version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid payload"})
		return
	}
	rec, err := apps.UpdateNativeAppRuntime(a.DB, name, req.RuntimeVersion)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "native_app.runtime", name, req.RuntimeVersion)
	writeJSON(w, http.StatusOK, map[string]any{"status": "updated", "app": rec})
}

func (a *App) handleControlNativeApp(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	action := chi.URLParam(r, "action")
	if err := apps.ControlNativeApp(a.DB, name, action); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "native_app."+action, name, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": action})
}

func (a *App) handleDeleteNativeApp(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	if err := apps.DeleteNativeApp(a.DB, name); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	db.RecordAudit(a.DB, auth.ActorFromContext(r), "native_app.delete", name, "")
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted", "name": name})
}

func (a *App) handleNativeAppLogs(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	logs, err := apps.NativeAppLogs(name, lines)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"logs": logs})
}

// --- Helpers ---

func ensureAdminSeeded(database *sql.DB) {
	var count int
	if err := database.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err == nil && count > 0 {
		return
	}
	pass := getEnv("VXPANEL_ADMIN_PASS", "")
	if pass == "" {
		b := make([]byte, 12)
		_, _ = rand.Read(b)
		pass = hex.EncodeToString(b)
		dataDir := getEnv("VXPANEL_DATA_DIR", "/var/lib/vxpanel")
		_ = os.MkdirAll(dataDir, 0700)
		credPath := filepath.Join(dataDir, ".initial_admin_password")
		if wErr := os.WriteFile(credPath, []byte(pass+"\n"), 0600); wErr == nil {
			log.Printf("[VXPanel] First-boot admin password written to %s (mode 0600)", credPath)
		} else {
			log.Printf("[VXPanel] Failed to write initial admin password file: %v", wErr)
		}
	}
	if err := setAdminPassword(database, pass); err != nil {
		log.Printf("[VXPanel] Failed to seed admin user: %v", err)
	}
}

func setAdminPassword(database *sql.DB, plain string) error {
	hash, err := bcrypt.GenerateFromPassword([]byte(plain), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	_, err = database.Exec(`
		INSERT INTO users (username, password_hash, role)
		VALUES ('admin', ?, 'admin')
		ON CONFLICT(username) DO UPDATE SET password_hash = excluded.password_hash
	`, string(hash))
	return err
}

func selfUpgrade() error {
	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("unsupported architecture: %s", arch)
	}

	binName := fmt.Sprintf("vxpanel-linux-%s", arch)
	baseURL := "https://github.com/muraliwebworld/videxpulse-hosting-control-panel/releases/latest/download"
	client := &http.Client{Timeout: 120 * time.Second}

	// Fetch expected SHA-256 from checksums.txt and fail closed if unavailable
	csResp, err := client.Get(baseURL + "/checksums.txt")
	if err != nil {
		return fmt.Errorf("download checksums.txt: %w", err)
	}
	defer csResp.Body.Close()
	if csResp.StatusCode != http.StatusOK {
		return fmt.Errorf("checksums.txt returned HTTP %d", csResp.StatusCode)
	}
	csBody, err := io.ReadAll(io.LimitReader(csResp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read checksums.txt: %w", err)
	}
	expectedSHA := ""
	for _, line := range strings.Split(string(csBody), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Base(fields[1]) == binName {
			expectedSHA = strings.ToLower(fields[0])
			break
		}
	}
	if len(expectedSHA) != 64 {
		return fmt.Errorf("expected SHA-256 for %s not found in checksums.txt", binName)
	}

	tmpBin := "/usr/local/bin/vxpanel.new"
	resp, err := client.Get(baseURL + "/" + binName)
	if err != nil {
		return fmt.Errorf("download binary: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("release asset returned HTTP %d", resp.StatusCode)
	}

	outFile, err := os.OpenFile(tmpBin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("create temp binary: %w", err)
	}
	hasher := sha256.New()
	if _, err := io.Copy(io.MultiWriter(outFile, hasher), resp.Body); err != nil {
		outFile.Close()
		_ = os.Remove(tmpBin)
		return fmt.Errorf("write temp binary: %w", err)
	}
	outFile.Close()

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA) {
		_ = os.Remove(tmpBin)
		return fmt.Errorf("SHA-256 mismatch (expected %s, got %s)", expectedSHA, gotSHA)
	}

	magic := make([]byte, 4)
	if f, mErr := os.Open(tmpBin); mErr == nil {
		_, _ = io.ReadFull(f, magic)
		_ = f.Close()
	}
	if !bytes.Equal(magic, []byte{0x7f, 'E', 'L', 'F'}) {
		_ = os.Remove(tmpBin)
		return fmt.Errorf("downloaded file is not a valid Linux ELF binary")
	}

	if err := os.Rename(tmpBin, "/usr/local/bin/vxpanel"); err != nil {
		return fmt.Errorf("replace binary: %w", err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func getEnv(key, fallback string) string {
	if val := os.Getenv(key); val != "" {
		return val
	}
	return fallback
}
