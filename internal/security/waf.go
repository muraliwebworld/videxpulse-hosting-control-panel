package security

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/proxy"
)

const (
	ModSecDir       = "/etc/nginx/modsec"
	ModSecAuditLog  = "/var/log/nginx/modsec_audit.log"
	ModSecModuleSo  = "/usr/lib/nginx/modules/ngx_http_modsecurity_module.so"
	ModSecEnableCfg     = "/etc/nginx/modules-enabled/50-mod-http-modsecurity.conf"
	modsecLogrotatePath = "/etc/logrotate.d/vxpanel-modsec"
	OWASPCRSVersion = "4.14.0"
	OWASPCRSURL     = "https://github.com/coreruleset/coreruleset/archive/refs/tags/v4.14.0.tar.gz"
	maxCRSBytes     = 50 * 1024 * 1024 // 50 MB hard cap on extracted ruleset
)

var (
	wafOpMu          sync.Mutex
	wafSyncMu        sync.Mutex
	wafPathPrefixRe  = regexp.MustCompile(`^/[A-Za-z0-9._/\-]*$`)
	wafSafeCommentRe = regexp.MustCompile(`[\r\n]`)
	corazaRuleIDRe   = regexp.MustCompile(`\[id "(\d+)"\]`)
	corazaMsgRe      = regexp.MustCompile(`\[msg "([^"]*)"\]`)
	corazaSeverityRe = regexp.MustCompile(`\[severity "([^"]*)"\]`)
	validWAFModes    = map[string]bool{"off": true, "detect": true, "block": true}
	validWAFRulesets = map[string]bool{"owasp-crs": true}
	validWAFProfiles = map[string]bool{"generic": true, "wordpress": true, "spa-api": true}
)

const (
	// Private rule ID range outside OWASP CRS reserved 900000-999999 (W-04).
	vxRuleIDParanoiaBlocking  = 1000000
	vxRuleIDParanoiaDetection = 1000001
	vxRuleIDExclusionBase     = 1000100
)

type WAFConfig struct {
	Enabled  bool   `json:"waf_enabled"`
	Mode     string `json:"waf_mode"`     // "off" | "detect" | "block"
	Paranoia int    `json:"waf_paranoia"` // 1..4
	Ruleset  string `json:"waf_ruleset"`  // "owasp-crs" | "atomic-basic"
	Profile  string `json:"waf_profile"`  // "generic" | "wordpress" | "spa-api"
}

type WAFExclusion struct {
	ID         int    `json:"id"`
	Domain     string `json:"domain"`
	RuleID     int    `json:"rule_id"`
	PathPrefix string `json:"path_prefix"`
	Reason     string `json:"reason"`
	Enabled    bool   `json:"enabled"`
	CreatedAt  string `json:"created_at"`
}

type WAFEvent struct {
	ID        int    `json:"id"`
	Domain    string `json:"domain"`
	ClientIP  string `json:"client_ip"`
	Method    string `json:"method"`
	URI       string `json:"uri"`
	RuleID    int    `json:"rule_id"`
	Message   string `json:"message"`
	Severity  string `json:"severity"`
	Action    string `json:"action"` // "detected" | "blocked"
	CreatedAt string `json:"created_at"`
}

type WAFStatus struct {
	ModSecAvailable     bool   `json:"modsec_available"`
	ModulePath          string `json:"module_path"`
	CRSInstalled        bool   `json:"crs_installed"`
	CRSVersion          string `json:"crs_version"`
	AuditLogPath        string `json:"audit_log_path"`
	CorazaAvailable     bool   `json:"coraza_available"`
	CorazaAuditLogPath  string `json:"coraza_audit_log_path"`
	Blocked24h          int    `json:"blocked_24h"`
	Detected24h         int    `json:"detected_24h"`
	SitesBlocking       int    `json:"sites_blocking"`
	SitesDetecting      int    `json:"sites_detecting"`
	SitesOff            int    `json:"sites_off"`
	SitesCaddyOnly      int    `json:"sites_caddy_only"`
	CaddySitesBlocking  int    `json:"caddy_sites_blocking"`
	CaddySitesDetecting int    `json:"caddy_sites_detecting"`
	CaddySitesOff       int    `json:"caddy_sites_off"`
}

// TryAcquireWAFOp serializes ModSecurity install and OWASP CRS update jobs.
func TryAcquireWAFOp() bool { return wafOpMu.TryLock() }

// ReleaseWAFOp releases the global WAF maintenance lock.
func ReleaseWAFOp() { wafOpMu.Unlock() }

// IsModSecAvailable checks whether Nginx ModSecurity v3 dynamic module, base config,
// and the full OWASP CRS ruleset tree exist so nginx -t will not fail on missing Includes (W-06).
func IsModSecAvailable() bool {
	moduleOK := false
	for _, p := range []string{ModSecModuleSo, "/usr/lib64/nginx/modules/ngx_http_modsecurity_module.so"} {
		if _, err := os.Stat(p); err == nil {
			moduleOK = true
			break
		}
	}
	if !moduleOK {
		return false
	}
	for _, p := range []string{
		filepath.Join(ModSecDir, "modsecurity.conf"),
		filepath.Join(ModSecDir, "crs", "crs-setup.conf"),
		filepath.Join(ModSecDir, "profiles", "generic.conf"),
	} {
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	if m, _ := filepath.Glob(filepath.Join(ModSecDir, "crs", "rules", "*.conf")); len(m) == 0 {
		return false
	}
	return true
}

// SanitizeDomainFile delegates to proxy.SanitizeDomainFilename so Nginx and ModSecurity
// always use identical filenames (W-10).
func SanitizeDomainFile(domain string) string {
	return proxy.SanitizeDomainFilename(domain)
}

// ValidateWAFConfig enforces strict allowlists on all WAF configuration fields.
func ValidateWAFConfig(cfg *WAFConfig) error {
	cfg.Mode = strings.ToLower(strings.TrimSpace(cfg.Mode))
	if cfg.Mode == "" {
		if cfg.Enabled {
			cfg.Mode = "detect"
		} else {
			// Fail closed: never infer "off" from an empty/ambiguous request (W-01).
			return fmt.Errorf("waf_mode is required (allowed: off, detect, block)")
		}
	}
	if !validWAFModes[cfg.Mode] {
		return fmt.Errorf("invalid waf_mode %q (allowed: off, detect, block)", cfg.Mode)
	}
	if cfg.Paranoia == 0 {
		cfg.Paranoia = 1
	}
	if cfg.Paranoia < 1 || cfg.Paranoia > 4 {
		return fmt.Errorf("invalid waf_paranoia %d (allowed: 1..4)", cfg.Paranoia)
	}
	cfg.Ruleset = strings.ToLower(strings.TrimSpace(cfg.Ruleset))
	if cfg.Ruleset == "" {
		cfg.Ruleset = "owasp-crs"
	}
	if !validWAFRulesets[cfg.Ruleset] {
		return fmt.Errorf("invalid waf_ruleset %q (allowed: owasp-crs)", cfg.Ruleset)
	}
	cfg.Profile = strings.ToLower(strings.TrimSpace(cfg.Profile))
	if cfg.Profile == "" {
		cfg.Profile = "generic"
	}
	if !validWAFProfiles[cfg.Profile] {
		return fmt.Errorf("invalid waf_profile %q (allowed: generic, wordpress, spa-api)", cfg.Profile)
	}
	if cfg.Mode == "off" {
		cfg.Enabled = false
	} else {
		cfg.Enabled = true
	}
	return nil
}

// ValidateWAFExclusion prevents raw SecLang directive injection in structured exclusions.
func ValidateWAFExclusion(ruleID int, pathPrefix string) error {
	if ruleID < 1 || ruleID > 9999999 {
		return fmt.Errorf("invalid rule_id %d (must be 1..9999999)", ruleID)
	}
	p := strings.TrimSpace(pathPrefix)
	if p != "" {
		if strings.Contains(p, "..") || !wafPathPrefixRe.MatchString(p) {
			return fmt.Errorf("invalid path_prefix %q (must start with '/' and contain only safe URL path characters)", pathPrefix)
		}
	}
	return nil
}

// SetSiteWAF enables or disables WAF protection for a specific site in SQLite (backward-compatible).
func SetSiteWAF(db *sql.DB, domain string, enabled bool) error {
	mode := "off"
	if enabled {
		mode = "detect"
	}
	res, err := db.Exec(`UPDATE sites SET waf_enabled = ?, waf_mode = ? WHERE domain = ?`, enabled, mode, domain)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("site not found: %s", domain)
	}
	return nil
}

// GetSiteWAFConfig reads per-site WAF settings from SQLite with safe defaults.
func GetSiteWAFConfig(db *sql.DB, domain string) (WAFConfig, error) {
	var cfg WAFConfig
	err := db.QueryRow(`
		SELECT waf_enabled,
		       COALESCE(NULLIF(waf_mode, ''), CASE WHEN waf_enabled = 1 THEN 'detect' ELSE 'off' END),
		       COALESCE(NULLIF(waf_paranoia, 0), 1),
		       COALESCE(NULLIF(waf_ruleset, ''), 'owasp-crs'),
		       COALESCE(NULLIF(waf_profile, ''), 'generic')
		FROM sites WHERE domain = ?`, domain).
		Scan(&cfg.Enabled, &cfg.Mode, &cfg.Paranoia, &cfg.Ruleset, &cfg.Profile)
	if err != nil {
		return cfg, err
	}
	if err := ValidateWAFConfig(&cfg); err != nil {
		cfg.Mode = "detect"
		cfg.Paranoia = 1
		cfg.Ruleset = "owasp-crs"
		cfg.Profile = "generic"
	}
	return cfg, nil
}

// SetSiteWAFConfig validates and persists full ModSecurity WAF settings for a site.
func SetSiteWAFConfig(db *sql.DB, domain string, cfg WAFConfig) error {
	if err := ValidateWAFConfig(&cfg); err != nil {
		return err
	}
	res, err := db.Exec(
		`UPDATE sites SET waf_enabled = ?, waf_mode = ?, waf_paranoia = ?, waf_ruleset = ?, waf_profile = ? WHERE domain = ?`,
		cfg.Enabled, cfg.Mode, cfg.Paranoia, cfg.Ruleset, cfg.Profile, domain,
	)
	if err != nil {
		return err
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("site not found: %s", domain)
	}
	return nil
}

func ListWAFExclusions(db *sql.DB, domain string) ([]WAFExclusion, error) {
	rows, err := db.Query(
		`SELECT id, domain, rule_id, path_prefix, reason, enabled, created_at FROM waf_exclusions WHERE domain = ? ORDER BY id DESC`,
		domain,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WAFExclusion, 0)
	for rows.Next() {
		var e WAFExclusion
		if err := rows.Scan(&e.ID, &e.Domain, &e.RuleID, &e.PathPrefix, &e.Reason, &e.Enabled, &e.CreatedAt); err == nil {
			out = append(out, e)
		}
	}
	return out, nil
}

func AddWAFExclusion(db *sql.DB, domain string, ruleID int, pathPrefix, reason string) (int64, error) {
	pathPrefix = strings.TrimSpace(pathPrefix)
	if err := ValidateWAFExclusion(ruleID, pathPrefix); err != nil {
		return 0, err
	}
	reason = wafSafeCommentRe.ReplaceAllString(strings.TrimSpace(reason), " ")
	if len(reason) > 200 {
		reason = reason[:200]
	}
	res, err := db.Exec(
		`INSERT INTO waf_exclusions (domain, rule_id, path_prefix, reason, enabled) VALUES (?, ?, ?, ?, 1)`,
		domain, ruleID, pathPrefix, reason,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func DeleteWAFExclusion(db *sql.DB, domain string, id int) error {
	_, err := db.Exec(`DELETE FROM waf_exclusions WHERE id = ? AND domain = ?`, id, domain)
	return err
}

// RenderSiteModSecFiles renders the per-site ModSecurity entrypoint and override files safely.
func RenderSiteModSecFiles(domain string, cfg WAFConfig, exclusions []WAFExclusion) (mainConf, siteConf string, err error) {
	if err := ValidateWAFConfig(&cfg); err != nil {
		return "", "", err
	}
	safe := SanitizeDomainFile(domain)
	engine := "DetectionOnly"
	if cfg.Mode == "block" {
		engine = "On"
	} else if cfg.Mode == "off" {
		engine = "Off"
	}

	var sb strings.Builder
	sb.WriteString("# Managed by VidexPulse - Per-site ModSecurity overrides\n")
	sb.WriteString("SecRuleEngine " + engine + "\n")
	sb.WriteString(fmt.Sprintf("SecAction \"id:%d,phase:1,pass,nolog,setvar:tx.blocking_paranoia_level=%d\"\n", vxRuleIDParanoiaBlocking, cfg.Paranoia))
	sb.WriteString(fmt.Sprintf("SecAction \"id:%d,phase:1,pass,nolog,setvar:tx.detection_paranoia_level=%d\"\n", vxRuleIDParanoiaDetection, cfg.Paranoia))

	// Structured exclusions only — no raw SecLang allowed
	ctlID := vxRuleIDExclusionBase
	for _, ex := range exclusions {
		if !ex.Enabled {
			continue
		}
		if err := ValidateWAFExclusion(ex.RuleID, ex.PathPrefix); err != nil {
			continue
		}
		if ex.PathPrefix == "" {
			sb.WriteString(fmt.Sprintf("SecRuleRemoveById %d\n", ex.RuleID))
		} else {
			sb.WriteString(fmt.Sprintf("SecRule REQUEST_URI \"@beginsWith %s\" \"id:%d,phase:1,pass,nolog,ctl:ruleRemoveById=%d\"\n",
				ex.PathPrefix, ctlID, ex.RuleID))
			ctlID++
		}
	}
	siteConf = sb.String()

	var mb strings.Builder
	mb.WriteString("# Managed by VidexPulse - ModSecurity entrypoint for " + safe + "\n")
	mb.WriteString("Include " + filepath.Join(ModSecDir, "modsecurity.conf") + "\n")
	mb.WriteString("Include " + filepath.Join(ModSecDir, "sites", safe+".conf") + "\n")
	mb.WriteString("Include " + filepath.Join(ModSecDir, "crs", "crs-setup.conf") + "\n")
	mb.WriteString("Include " + filepath.Join(ModSecDir, "profiles", cfg.Profile+".conf") + "\n")
	mb.WriteString("Include " + filepath.Join(ModSecDir, "crs", "rules", "*.conf") + "\n")
	mainConf = mb.String()
	return mainConf, siteConf, nil
}

// WriteSiteModSecFiles atomically writes the per-site ModSecurity entrypoint and override files.
func WriteSiteModSecFiles(domain string, cfg WAFConfig, exclusions []WAFExclusion) error {
	mainConf, siteConf, err := RenderSiteModSecFiles(domain, cfg, exclusions)
	if err != nil {
		return err
	}
	if err := EnsureModSecBaseFiles(); err != nil {
		return err
	}
	// Verify every CRS include target exists before emitting the entrypoint (W-06).
	for _, inc := range []string{
		filepath.Join(ModSecDir, "crs", "crs-setup.conf"),
		filepath.Join(ModSecDir, "profiles", cfg.Profile+".conf"),
	} {
		if _, err := os.Stat(inc); err != nil {
			return fmt.Errorf("ModSecurity include target missing: %s", inc)
		}
	}
	safe := SanitizeDomainFile(domain)
	sitesDir := filepath.Join(ModSecDir, "sites")
	if err := os.MkdirAll(sitesDir, 0750); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(sitesDir, safe+".conf"), []byte(siteConf), 0640); err != nil {
		return err
	}
	return writeFileAtomic(filepath.Join(ModSecDir, "main-"+safe+".conf"), []byte(mainConf), 0640)
}

// RemoveSiteModSecFiles removes generated ModSecurity files for a deleted site and reports real errors (W-14).
func RemoveSiteModSecFiles(domain string) error {
	safe := SanitizeDomainFile(domain)
	var errs []string
	for _, p := range []string{
		filepath.Join(ModSecDir, "main-"+safe+".conf"),
		filepath.Join(ModSecDir, "sites", safe+".conf"),
	} {
		if err := os.Remove(p); err != nil && !os.IsNotExist(err) {
			errs = append(errs, fmt.Sprintf("%s: %v", p, err))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("remove ModSecurity files: %s", strings.Join(errs, "; "))
	}
	return nil
}

// EnsureModSecBaseFiles creates the base ModSecurity configuration and built-in app tuning profiles.
func EnsureModSecBaseFiles() error {
	for _, dir := range []string{ModSecDir, filepath.Join(ModSecDir, "profiles"), filepath.Join(ModSecDir, "sites")} {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return err
		}
	}
	basePath := filepath.Join(ModSecDir, "modsecurity.conf")
	if _, err := os.Stat(basePath); os.IsNotExist(err) {
		base := `# Managed by VidexPulse - ModSecurity v3 Base Config
SecRuleEngine DetectionOnly
SecRequestBodyAccess On
SecRequestBodyLimit 13107200
SecRequestBodyNoFilesLimit 131072
SecRequestBodyLimitAction ProcessPartial
SecPcreMatchLimit 100000
SecPcreMatchLimitRecursion 100000
SecResponseBodyAccess Off
# SecTmpDir / SecDataDir are ignored by ModSecurity v3; request body buffering is controlled by Nginx.
SecAuditEngine RelevantOnly
SecAuditLogRelevantStatus "^(?:5|4(?!04))"
# ABFHZ excludes request/response bodies (C/E/I/J) so passwords, tokens, and uploads are never logged (W-03).
SecAuditLogParts ABFHZ
SecAuditLogType Serial
SecAuditLogFormat JSON
SecAuditLog ` + ModSecAuditLog + `
SecArgumentSeparator &
SecCookieFormat 0
`
		if err := writeFileAtomic(basePath, []byte(base), 0640); err != nil {
			return err
		}
	}
	profiles := map[string]string{
		"generic.conf": "# VidexPulse Generic profile (default OWASP CRS behaviour)\n",
		"wordpress.conf": `# VidexPulse WordPress tuning profile
SecRule REQUEST_URI "@beginsWith /wp-admin/" "id:1000501,phase:1,pass,nolog,ctl:ruleRemoveById=941100,ctl:ruleRemoveById=941160,ctl:ruleRemoveById=942100,ctl:ruleRemoveById=942200"
SecRule REQUEST_URI "@beginsWith /wp-json/" "id:1000502,phase:1,pass,nolog,ctl:ruleRemoveById=941100,ctl:ruleRemoveById=942100"
SecRule REQUEST_URI "@beginsWith /wp-login.php" "id:1000503,phase:1,pass,nolog,ctl:ruleRemoveById=942100"
`,
		"spa-api.conf": `# VidexPulse SPA + JSON API tuning profile
SecRule REQUEST_HEADERS:Content-Type "@contains application/json" "id:1000601,phase:1,pass,nolog,ctl:ruleRemoveById=920420"
`,
	}
	for name, content := range profiles {
		p := filepath.Join(ModSecDir, "profiles", name)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			if err := writeFileAtomic(p, []byte(content), 0640); err != nil {
				return err
			}
		}
	}
	EnsureModSecLogrotate()
	return nil
}

// EnsureModSecLogrotate writes a copytruncate logrotate rule so OS log rotation does not
// rename modsec_audit.log out from under libmodsecurity3 (which ignores USR1/reload).
func EnsureModSecLogrotate() {
	if _, err := os.Stat("/etc/logrotate.d"); err != nil {
		return
	}
	if _, err := os.Stat(modsecLogrotatePath); err == nil {
		return
	}
	logUser := "www-data"
	if _, err := user.Lookup("nginx"); err == nil {
		logUser = "nginx"
	}
	logrotate := `# Managed by VidexPulse - ModSecurity v3 audit log rotation
# copytruncate is required because libmodsecurity3 does not reopen SecAuditLog on nginx reload/USR1.
` + ModSecAuditLog + ` {
    daily
    rotate 14
    compress
    delaycompress
    missingok
    notifempty
    copytruncate
    create 0640 ` + logUser + ` root
}
`
	_ = writeFileAtomic(modsecLogrotatePath, []byte(logrotate), 0644)
}

// InstallModSecurity installs libmodsecurity3, the Nginx connector (where packaged), base configs, and OWASP CRS v4.
// Supports Debian/Ubuntu (apt-get) and AlmaLinux/Rocky/RHEL (dnf).
// Callers must hold the WAF op lock via TryAcquireWAFOp().
func InstallModSecurity() error {
	if _, err := exec.LookPath("apt-get"); err == nil {
		cmd := exec.Command("apt-get", "update")
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("apt-get update failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		pkgCmd := exec.Command("apt-get", "install", "-y", "libmodsecurity3", "libnginx-mod-http-modsecurity")
		pkgCmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := pkgCmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install libmodsecurity3 / libnginx-mod-http-modsecurity failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		if _, err := os.Stat(ModSecEnableCfg); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(ModSecEnableCfg), 0755); err == nil {
				_ = os.WriteFile(ModSecEnableCfg, []byte("load_module modules/ngx_http_modsecurity_module.so;\n"), 0644)
			}
		}
	} else if _, err := exec.LookPath("dnf"); err == nil {
		// AlmaLinux / Rocky / RHEL: enable EPEL and try packaged connector first,
		// falling back to building only ngx_http_modsecurity_module.so against the installed nginx version.
		if out, err := exec.Command("dnf", "install", "-y", "epel-release").CombinedOutput(); err != nil {
			return fmt.Errorf("dnf install epel-release failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		if _, err := exec.Command("dnf", "install", "-y", "libmodsecurity", "nginx-mod-http-modsecurity").CombinedOutput(); err != nil {
			log.Printf("[WAF] nginx-mod-http-modsecurity not packaged; compiling dynamic module for AlmaLinux/RHEL...")
			if bErr := buildModSecNginxModuleRHEL(); bErr != nil {
				return fmt.Errorf("ModSecurity dynamic module build failed: %w", bErr)
			}
		}
		rhelModCfg := "/usr/share/nginx/modules/50-mod-http-modsecurity.conf"
		if _, err := os.Stat(rhelModCfg); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(rhelModCfg), 0755); err == nil {
				_ = os.WriteFile(rhelModCfg, []byte("load_module /usr/lib64/nginx/modules/ngx_http_modsecurity_module.so;\n"), 0644)
			}
		}
	} else {
		return fmt.Errorf("no supported package manager (apt-get or dnf) found; please install libmodsecurity and ngx_http_modsecurity_module.so manually")
	}
	if err := EnsureModSecBaseFiles(); err != nil {
		return err
	}
	if err := UpdateOWASPCRSLocked(); err != nil {
		return err
	}
	// Ensure audit log exists with safe perms
	if f, err := os.OpenFile(ModSecAuditLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0640); err == nil {
		_ = f.Close()
	}
	if out, err := exec.Command("nginx", "-t").CombinedOutput(); err != nil {
		return fmt.Errorf("nginx -t failed after ModSecurity install: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	_ = exec.Command("systemctl", "reload", "nginx").Run()
	return nil
}

// buildModSecNginxModuleRHEL compiles only the dynamic ngx_http_modsecurity_module.so
// connector against the installed Nginx version on AlmaLinux/Rocky/RHEL when EPEL does not
// ship nginx-mod-http-modsecurity.
func buildModSecNginxModuleRHEL() error {
	_ = exec.Command("dnf", "config-manager", "--set-enabled", "crb").Run()
	deps := []string{
		"install", "-y",
		"libmodsecurity", "libmodsecurity-devel",
		"gcc", "gcc-c++", "make", "git",
		"pcre-devel", "pcre2-devel", "zlib-devel", "openssl-devel",
	}
	if out, err := exec.Command("dnf", deps...).CombinedOutput(); err != nil {
		return fmt.Errorf("install build dependencies failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	verOut, err := exec.Command("nginx", "-v").CombinedOutput()
	if err != nil {
		return fmt.Errorf("detect nginx version: %w", err)
	}
	verMatch := regexp.MustCompile(`nginx/(\d+\.\d+\.\d+)`).FindStringSubmatch(string(verOut))
	if len(verMatch) < 2 {
		return fmt.Errorf("could not parse nginx version from %q", strings.TrimSpace(string(verOut)))
	}
	ngxVer := verMatch[1]

	workDir, err := os.MkdirTemp("", "vxpanel-modsec-build-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(workDir)

	modSrc := filepath.Join(workDir, "ModSecurity-nginx")
	if out, err := exec.Command("git", "clone", "--depth", "1", "https://github.com/owasp-modsecurity/ModSecurity-nginx.git", modSrc).CombinedOutput(); err != nil {
		return fmt.Errorf("clone ModSecurity-nginx failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	ngxURL := "https://nginx.org/download/nginx-" + ngxVer + ".tar.gz"
	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refused non-HTTPS redirect to %s", req.URL.Scheme)
			}
			return nil
		},
	}
	resp, err := client.Get(ngxURL)
	if err != nil {
		return fmt.Errorf("download nginx %s source: %w", ngxVer, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download nginx %s source returned HTTP %d", ngxVer, resp.StatusCode)
	}
	tarPath := filepath.Join(workDir, "nginx.tar.gz")
	tf, err := os.Create(tarPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(tf, io.LimitReader(resp.Body, 25*1024*1024)); err != nil {
		_ = tf.Close()
		return err
	}
	_ = tf.Close()

	ngxDir := filepath.Join(workDir, "nginx-src")
	if err := os.MkdirAll(ngxDir, 0750); err != nil {
		return err
	}
	if err := safeExtractTarGzStripTop(tarPath, ngxDir, 100*1024*1024); err != nil {
		return fmt.Errorf("extract nginx source: %w", err)
	}

	// Ensure ./configure is executable after extraction
	_ = os.Chmod(filepath.Join(ngxDir, "configure"), 0755)
	cfgCmd := exec.Command("./configure", "--with-compat", "--add-dynamic-module="+modSrc)
	cfgCmd.Dir = ngxDir
	if out, err := cfgCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nginx configure failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	makeCmd := exec.Command("make", "modules")
	makeCmd.Dir = ngxDir
	if out, err := makeCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nginx make modules failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	srcSo := filepath.Join(ngxDir, "objs", "ngx_http_modsecurity_module.so")
	dstDir := "/usr/lib64/nginx/modules"
	if err := os.MkdirAll(dstDir, 0755); err != nil {
		return err
	}
	soBytes, err := os.ReadFile(srcSo)
	if err != nil {
		return fmt.Errorf("read built module: %w", err)
	}
	return writeFileAtomic(filepath.Join(dstDir, "ngx_http_modsecurity_module.so"), soBytes, 0755)
}

// UpdateOWASPCRSLocked downloads pinned OWASP CRS v4, extracts safely, swaps atomically, and validates nginx -t.
// Callers must hold the WAF op lock via TryAcquireWAFOp().
func UpdateOWASPCRSLocked() error {
	if err := EnsureModSecBaseFiles(); err != nil {
		return err
	}
	client := &http.Client{
		Timeout: 60 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refused non-HTTPS redirect to %s", req.URL.Scheme)
			}
			if len(via) >= 5 {
				return fmt.Errorf("too many redirects downloading OWASP CRS")
			}
			return nil
		},
	}
	resp, err := client.Get(OWASPCRSURL)
	if err != nil {
		return fmt.Errorf("download OWASP CRS v%s: %w", OWASPCRSVersion, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download OWASP CRS failed: HTTP %d", resp.StatusCode)
	}

	tmpTar, err := os.CreateTemp("", "vxpanel-crs-*.tar.gz")
	if err != nil {
		return err
	}
	tmpTarPath := tmpTar.Name()
	defer os.Remove(tmpTarPath)

	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmpTar, h), io.LimitReader(resp.Body, maxCRSBytes)); err != nil {
		_ = tmpTar.Close()
		return err
	}
	_ = tmpTar.Close()
	digest := hex.EncodeToString(h.Sum(nil))

	stageDir := filepath.Join(ModSecDir, "crs.new")
	_ = os.RemoveAll(stageDir)
	if err := os.MkdirAll(stageDir, 0750); err != nil {
		return err
	}
	if err := safeExtractTarGzStripTop(tmpTarPath, stageDir, maxCRSBytes); err != nil {
		_ = os.RemoveAll(stageDir)
		return fmt.Errorf("extract OWASP CRS: %w", err)
	}
	// Promote crs-setup.conf.example -> crs-setup.conf if needed
	setupPath := filepath.Join(stageDir, "crs-setup.conf")
	if _, err := os.Stat(setupPath); os.IsNotExist(err) {
		if ex, err := os.ReadFile(filepath.Join(stageDir, "crs-setup.conf.example")); err == nil {
			_ = os.WriteFile(setupPath, ex, 0640)
		}
	}
	_ = os.WriteFile(filepath.Join(stageDir, ".vxpanel_version"), []byte(OWASPCRSVersion+"\n"+digest+"\n"), 0640)

	crsDir := filepath.Join(ModSecDir, "crs")
	backupDir := filepath.Join(ModSecDir, "crs.bak")
	_ = os.RemoveAll(backupDir)
	hadOld := false
	if _, err := os.Stat(crsDir); err == nil {
		hadOld = true
		if err := os.Rename(crsDir, backupDir); err != nil {
			_ = os.RemoveAll(stageDir)
			return err
		}
	}
	if err := os.Rename(stageDir, crsDir); err != nil {
		if hadOld {
			_ = os.Rename(backupDir, crsDir)
		}
		return err
	}
	if IsModSecAvailable() {
		if out, err := exec.Command("nginx", "-t").CombinedOutput(); err != nil {
			_ = os.RemoveAll(crsDir)
			if hadOld {
				_ = os.Rename(backupDir, crsDir)
			}
			return fmt.Errorf("nginx -t failed with new CRS (rolled back): %w (%s)", err, strings.TrimSpace(string(out)))
		}
		_ = exec.Command("systemctl", "reload", "nginx").Run()
	}
	_ = os.RemoveAll(backupDir)
	return nil
}

// SyncModSecEvents incrementally parses new JSON lines from the ModSecurity audit log into SQLite.
// Serialized with wafSyncMu and wrapped in a SQLite transaction so parallel UI polls cannot
// duplicate rows or skip lines (W-08).
func SyncModSecEvents(db *sql.DB) error {
	return syncAuditLogFile(db, ModSecAuditLog, "waf_audit_offset")
}

func syncAuditLogFile(db *sql.DB, logPath, offsetKey string) error {
	wafSyncMu.Lock()
	defer wafSyncMu.Unlock()

	f, err := os.Open(logPath)
	if err != nil {
		return nil // Log doesn't exist yet on fresh installs
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil
	}
	var offset int64
	var rawOff string
	if db.QueryRow(`SELECT value FROM settings WHERE key = ?`, offsetKey).Scan(&rawOff) == nil {
		offset, _ = strconv.ParseInt(strings.TrimSpace(rawOff), 10, 64)
	}
	// Reset offset if log was rotated/truncated or jump to last 512 KB on very large initial files
	if offset < 0 || offset > info.Size() {
		offset = 0
	}
	if offset == 0 && info.Size() > 512*1024 {
		offset = info.Size() - 512*1024
	}
	if offset == info.Size() {
		return nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil
	}

	type rawMsg struct {
		Message      string `json:"message"`
		ErrorMessage string `json:"error_message"`
		Details      struct {
			RuleID   any `json:"ruleId"`
			Severity any `json:"severity"`
		} `json:"details"`
	}
	type rawEntry struct {
		Transaction struct {
			Timestamp string `json:"timestamp"`
			ClientIP  string `json:"client_ip"`
			ServerID  string `json:"server_id"`
			Request   struct {
				Method  string         `json:"method"`
				URI     string         `json:"uri"`
				Headers map[string]any `json:"headers"`
			} `json:"request"`
			Response struct {
				HTTPCode int `json:"http_code"`
				Status   int `json:"status"`
			} `json:"response"`
			IsInterrupted bool     `json:"is_interrupted"`
			Messages      []rawMsg `json:"messages"`
		} `json:"transaction"`
		// Coraza v3 emits messages at the top level rather than inside transaction.
		Messages []rawMsg `json:"messages"`
	}

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	// Use bufio.Reader so we only advance newOffset past complete '\n'-terminated lines
	// (preventing partial-write drops at EOF), skip only individual oversized lines (> 1 MB),
	// and cap per-sync work (2 MB / 2,000 events) so WAF floods cannot stall SQLite.
	const (
		maxSyncBytes = 2 * 1024 * 1024
		maxLineBytes = 1024 * 1024
		maxSyncRows  = 2000
	)
	reader := bufio.NewReaderSize(f, 64*1024)
	newOffset := offset
	var bytesRead int64
	rowsInserted := 0

	for bytesRead < maxSyncBytes && rowsInserted < maxSyncRows {
		rawLine, readErr := reader.ReadBytes('\n')
		if len(rawLine) == 0 {
			break
		}
		if readErr == io.EOF && rawLine[len(rawLine)-1] != '\n' {
			// Incomplete line at EOF (writer mid-flush): leave newOffset before it for the next sync.
			break
		}
		newOffset += int64(len(rawLine))
		bytesRead += int64(len(rawLine))

		if len(rawLine) > maxLineBytes {
			// Skip only this oversized line without losing subsequent events.
			continue
		}
		line := strings.TrimSpace(string(rawLine))
		if !strings.HasPrefix(line, "{") {
			if readErr != nil {
				break
			}
			continue
		}
		var e rawEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			if readErr != nil {
				break
			}
			continue
		}
		msgs := e.Transaction.Messages
		if len(msgs) == 0 {
			msgs = e.Messages
		}
		if len(msgs) == 0 {
			if readErr != nil {
				break
			}
			continue
		}
		msg := msgs[0]
		ruleID := parseAnyInt(msg.Details.RuleID)
		severity := parseAnyString(msg.Details.Severity)
		messageText := strings.TrimSpace(msg.Message)
		if msg.ErrorMessage != "" {
			if ruleID == 0 {
				if m := corazaRuleIDRe.FindStringSubmatch(msg.ErrorMessage); len(m) == 2 {
					ruleID, _ = strconv.Atoi(m[1])
				}
			}
			if messageText == "" {
				if m := corazaMsgRe.FindStringSubmatch(msg.ErrorMessage); len(m) == 2 {
					messageText = strings.TrimSpace(m[1])
				} else {
					messageText = strings.TrimSpace(msg.ErrorMessage)
				}
			}
			if severity == "" {
				if m := corazaSeverityRe.FindStringSubmatch(msg.ErrorMessage); len(m) == 2 {
					severity = strings.TrimSpace(m[1])
				}
			}
		}
		httpStatus := e.Transaction.Response.HTTPCode
		if httpStatus == 0 {
			httpStatus = e.Transaction.Response.Status
		}
		action := "detected"
		if httpStatus == 403 || e.Transaction.IsInterrupted {
			action = "blocked"
		}
		host := headerFirstValue(e.Transaction.Request.Headers, "Host", "host")
		if host == "" {
			host = strings.TrimSpace(e.Transaction.ServerID)
		}
		createdAt := normalizeAuditTimestamp(e.Transaction.Timestamp)
		if createdAt != "" {
			if _, err := tx.Exec(
				`INSERT INTO waf_events (domain, client_ip, method, uri, rule_id, message, severity, action, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				host, e.Transaction.ClientIP, e.Transaction.Request.Method, e.Transaction.Request.URI, ruleID, messageText, severity, action, createdAt,
			); err != nil {
				return err
			}
		} else {
			if _, err := tx.Exec(
				`INSERT INTO waf_events (domain, client_ip, method, uri, rule_id, message, severity, action) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
				host, e.Transaction.ClientIP, e.Transaction.Request.Method, e.Transaction.Request.URI, ruleID, messageText, severity, action,
			); err != nil {
				return err
			}
		}
		rowsInserted++
		if readErr != nil {
			break
		}
	}
	// Save exact consumed offset atomically with inserts so each audit entry is ingested exactly once.
	if _, err := tx.Exec(
		`INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		offsetKey, strconv.FormatInt(newOffset, 10),
	); err != nil {
		return err
	}
	// Prune old events (> 14 days)
	_, _ = tx.Exec(`DELETE FROM waf_events WHERE created_at < datetime('now', '-14 days')`)
	return tx.Commit()
}

func headerFirstValue(headers map[string]any, keys ...string) string {
	for _, k := range keys {
		raw, ok := headers[k]
		if !ok || raw == nil {
			continue
		}
		switch v := raw.(type) {
		case string:
			if s := strings.TrimSpace(v); s != "" {
				return s
			}
		case []any:
			for _, item := range v {
				if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
					return strings.TrimSpace(s)
				}
			}
		}
	}
	return ""
}

func parseAnyInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	default:
		return 0
	}
}

func parseAnyString(v any) string {
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case float64:
		return strconv.Itoa(int(x))
	case int:
		return strconv.Itoa(x)
	default:
		return ""
	}
}

func normalizeAuditTimestamp(ts string) string {
	s := strings.TrimSpace(ts)
	if s == "" {
		return ""
	}
	// Coraza uses "2026/12/24 11:59:26"
	if t, err := time.Parse("2006/01/02 15:04:05", s); err == nil {
		return t.UTC().Format("2006-01-02 15:04:05")
	}
	// Standard SQLite UTC format
	if t, err := time.Parse("2006-01-02 15:04:05", s); err == nil {
		return t.UTC().Format("2006-01-02 15:04:05")
	}
	return ""
}

func ListWAFEvents(db *sql.DB, domain, action string, limit int) ([]WAFEvent, error) {
	events, _, err := ListWAFEventsPaged(db, domain, action, 1, limit)
	return events, err
}

func ListWAFEventsPaged(db *sql.DB, domain, action string, page, limit int) ([]WAFEvent, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 20
	}
	if page < 1 {
		page = 1
	}
	where := ` WHERE 1=1`
	args := []any{}
	if strings.TrimSpace(domain) != "" {
		where += ` AND domain = ?`
		args = append(args, strings.TrimSpace(domain))
	}
	if action == "blocked" || action == "detected" {
		where += ` AND action = ?`
		args = append(args, action)
	}

	var total int
	if err := db.QueryRow(`SELECT COUNT(*) FROM waf_events`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	offset := (page - 1) * limit
	query := `SELECT id, domain, client_ip, method, uri, rule_id, message, severity, action, created_at FROM waf_events` + where + ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	queryArgs := append(append([]any{}, args...), limit, offset)

	rows, err := db.Query(query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]WAFEvent, 0)
	for rows.Next() {
		var ev WAFEvent
		if err := rows.Scan(&ev.ID, &ev.Domain, &ev.ClientIP, &ev.Method, &ev.URI, &ev.RuleID, &ev.Message, &ev.Severity, &ev.Action, &ev.CreatedAt); err == nil {
			out = append(out, ev)
		}
	}
	return out, total, nil
}

// ClearWAFEvents deletes all WAF events or only those older than olderThanDays (> 0).
func ClearWAFEvents(db *sql.DB, olderThanDays int) (int64, error) {
	var res sql.Result
	var err error
	if olderThanDays > 0 {
		res, err = db.Exec(`DELETE FROM waf_events WHERE created_at < datetime('now', ?)`, fmt.Sprintf("-%d days", olderThanDays))
	} else {
		res, err = db.Exec(`DELETE FROM waf_events`)
	}
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, nil
}

func GetWAFStatus(db *sql.DB) (WAFStatus, error) {
	st := WAFStatus{
		ModSecAvailable:    IsModSecAvailable(),
		ModulePath:         ModSecModuleSo,
		AuditLogPath:       ModSecAuditLog,
		CorazaAvailable:    IsCorazaAvailable(),
		CorazaAuditLogPath: CorazaAuditLog,
	}
	if raw, err := os.ReadFile(filepath.Join(ModSecDir, "crs", ".vxpanel_version")); err == nil {
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if len(lines) > 0 && lines[0] != "" {
			st.CRSInstalled = true
			st.CRSVersion = lines[0]
		}
	}
	_ = db.QueryRow(`SELECT COUNT(*) FROM waf_events WHERE action = 'blocked' AND created_at >= datetime('now', '-1 day')`).Scan(&st.Blocked24h)
	_ = db.QueryRow(`SELECT COUNT(*) FROM waf_events WHERE action = 'detected' AND created_at >= datetime('now', '-1 day')`).Scan(&st.Detected24h)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'nginx' AND waf_enabled = 1 AND waf_mode = 'block'`).Scan(&st.SitesBlocking)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'nginx' AND waf_enabled = 1 AND COALESCE(NULLIF(waf_mode, ''), 'detect') = 'detect'`).Scan(&st.SitesDetecting)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'nginx' AND (waf_enabled = 0 OR waf_mode = 'off')`).Scan(&st.SitesOff)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'caddy'`).Scan(&st.SitesCaddyOnly)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'caddy' AND waf_enabled = 1 AND waf_mode = 'block'`).Scan(&st.CaddySitesBlocking)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'caddy' AND waf_enabled = 1 AND COALESCE(NULLIF(waf_mode, ''), 'detect') = 'detect'`).Scan(&st.CaddySitesDetecting)
	_ = db.QueryRow(`SELECT COUNT(*) FROM sites WHERE proxy_engine = 'caddy' AND (waf_enabled = 0 OR waf_mode = 'off')`).Scan(&st.CaddySitesOff)
	return st, nil
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

// safeExtractTarGzStripTop extracts a gzipped tarball safely (rejecting traversal, absolute paths, and symlinks).
func safeExtractTarGzStripTop(tarPath, dstDir string, maxBytes int64) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gzr, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gzr.Close()
	tr := tar.NewReader(gzr)
	cleanDst := filepath.Clean(dstDir) + string(os.PathSeparator)
	var written int64
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		// Reject symlinks/hardlinks/devices
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			continue
		}
		parts := strings.SplitN(filepath.ToSlash(strings.TrimPrefix(hdr.Name, "./")), "/", 2)
		if len(parts) < 2 || parts[1] == "" {
			continue
		}
		rel := filepath.FromSlash(parts[1])
		target := filepath.Clean(filepath.Join(dstDir, rel))
		if !strings.HasPrefix(target, cleanDst) {
			return fmt.Errorf("blocked path traversal in archive: %s", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0750); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0750); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0640)
			if err != nil {
				return err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxBytes-written+1))
			_ = out.Close()
			if copyErr != nil {
				return copyErr
			}
			written += n
			if written > maxBytes {
				return fmt.Errorf("archive exceeds max extracted size (%d bytes)", maxBytes)
			}
		}
	}
	return nil
}
