package security

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	CorazaAuditLog       = "/var/log/caddy/coraza_audit.log"
	CorazaDownloadAPI    = "https://caddyserver.com/api/download"
	CorazaCaddyModule    = "github.com/corazawaf/coraza-caddy/v2"
	corazaHandlerName    = "http.handlers.waf"
	corazaLogrotatePath  = "/etc/logrotate.d/vxpanel-coraza"
	maxCorazaBinaryBytes = 100 * 1024 * 1024 // 100 MB hard cap on downloaded Caddy binary
)

var (
	corazaCacheMu     sync.Mutex
	corazaCachedAvail bool
	corazaCachedAt    time.Time
	corazaCacheTTL    = 30 * time.Second
)

// InvalidateCorazaCache clears the cached Coraza availability check after install/upgrade.
func InvalidateCorazaCache() {
	corazaCacheMu.Lock()
	corazaCachedAt = time.Time{}
	corazaCacheMu.Unlock()
}

// IsCorazaAvailable checks whether the installed Caddy binary includes http.handlers.waf.
// Results are cached briefly to keep status polling fast without spawning Caddy on every request.
func IsCorazaAvailable() bool {
	corazaCacheMu.Lock()
	if !corazaCachedAt.IsZero() && time.Since(corazaCachedAt) < corazaCacheTTL {
		v := corazaCachedAvail
		corazaCacheMu.Unlock()
		return v
	}
	corazaCacheMu.Unlock()

	avail := checkCaddyHasCoraza("")
	corazaCacheMu.Lock()
	corazaCachedAvail = avail
	corazaCachedAt = time.Now()
	corazaCacheMu.Unlock()
	return avail
}

func checkCaddyHasCoraza(binPath string) bool {
	if binPath == "" {
		p, err := exec.LookPath("caddy")
		if err != nil {
			return false
		}
		binPath = p
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binPath, "list-modules").CombinedOutput()
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(out), "\n") {
		if strings.TrimSpace(line) == corazaHandlerName || strings.HasPrefix(strings.TrimSpace(line), corazaHandlerName+" ") {
			return true
		}
	}
	return false
}

// EnsureCorazaAuditLog creates /var/log/caddy (owned by root:caddy 0750), the Coraza JSON
// audit log file (opened with O_NOFOLLOW + f.Chown to eliminate symlink TOCTOU), and logrotate rules.
func EnsureCorazaAuditLog() error {
	logDir := filepath.Dir(CorazaAuditLog)
	if err := os.MkdirAll(logDir, 0750); err != nil {
		return fmt.Errorf("create caddy log dir: %w", err)
	}
	f, err := os.OpenFile(CorazaAuditLog, os.O_CREATE|os.O_APPEND|os.O_WRONLY|syscall.O_NOFOLLOW, 0640)
	if err != nil {
		return fmt.Errorf("create coraza audit log: %w", err)
	}
	fi, statErr := f.Stat()
	if statErr != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return fmt.Errorf("refusing to use non-regular coraza audit log %s", CorazaAuditLog)
	}

	// Keep parent directory owned by root:caddy (0750) so unprivileged caddy cannot unlink/plant symlinks,
	// while transferring ownership of the open log file descriptor to caddy:caddy via f.Chown.
	if u, err := user.Lookup("caddy"); err == nil {
		uid, uErr := strconv.Atoi(u.Uid)
		gid, gErr := strconv.Atoi(u.Gid)
		if uErr == nil && gErr == nil {
			_ = os.Chown(logDir, 0, gid)
			_ = os.Chmod(logDir, 0750)
			_ = f.Chown(uid, gid)
		}
	}
	_ = f.Close()

	logrotate := `# Managed by VidexPulse - Coraza Caddy WAF audit log rotation
` + CorazaAuditLog + ` {
    su root caddy
    daily
    rotate 14
    compress
    delaycompress
    missingok
    notifempty
    copytruncate
    create 0640 caddy caddy
}
`
	if _, err := os.Stat(corazaLogrotatePath); os.IsNotExist(err) {
		_ = writeFileAtomic(corazaLogrotatePath, []byte(logrotate), 0644)
	}
	return nil
}

// InstallCorazaCaddy downloads Caddy built with corazawaf/coraza-caddy/v2, verifies it contains
// http.handlers.waf, atomically replaces the existing binary with backup, restarts Caddy, and
// rolls back automatically if the health check fails.
// Callers must hold the WAF op lock via TryAcquireWAFOp().
func InstallCorazaCaddy() error {
	caddyPath, err := exec.LookPath("caddy")
	if err != nil {
		caddyPath = "/usr/bin/caddy"
	}
	if realPath, rErr := filepath.EvalSymlinks(caddyPath); rErr == nil && realPath != "" {
		caddyPath = realPath
	}

	if err := EnsureCorazaAuditLog(); err != nil {
		return err
	}

	arch := runtime.GOARCH
	if arch != "amd64" && arch != "arm64" {
		return fmt.Errorf("unsupported architecture %q for automated Coraza-Caddy download; build manually with: xcaddy build --with %s", arch, CorazaCaddyModule)
	}

	downloadURL := fmt.Sprintf("%s?os=linux&arch=%s&p=github.com%%2Fcorazawaf%%2Fcoraza-caddy%%2Fv2", CorazaDownloadAPI, arch)
	client := &http.Client{
		Timeout: 5 * time.Minute,
		// Enforce HTTPS-only redirects to prevent MITM downgrade when downloading the binary (C-03).
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("stopped after 5 redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing insecure redirect to %s", req.URL.Scheme)
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, downloadURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "VXPanel-Coraza-Installer/1.0")

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to download Coraza-Caddy binary (you can build manually with: xcaddy build --with %s): %w", CorazaCaddyModule, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		bodySnippet, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("caddy download API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(bodySnippet)))
	}

	binDir := filepath.Dir(caddyPath)
	tmpFile, err := os.CreateTemp(binDir, "caddy-coraza.tmp-*")
	if err != nil {
		return fmt.Errorf("create temp binary in %s: %w", binDir, err)
	}
	tmpPath := tmpFile.Name()
	defer os.Remove(tmpPath)

	n, copyErr := io.Copy(tmpFile, io.LimitReader(resp.Body, maxCorazaBinaryBytes+1))
	_ = tmpFile.Close()
	if copyErr != nil {
		return fmt.Errorf("download Coraza-Caddy binary: %w", copyErr)
	}
	if n > maxCorazaBinaryBytes {
		return fmt.Errorf("downloaded Coraza-Caddy binary exceeds max size (%d bytes)", maxCorazaBinaryBytes)
	}
	if n < 1024*1024 {
		return fmt.Errorf("downloaded Coraza-Caddy binary is unexpectedly small (%d bytes)", n)
	}
	// Verify ELF magic bytes before marking executable or invoking (C-03).
	if hdr := make([]byte, 4); true {
		if rf, rErr := os.Open(tmpPath); rErr != nil {
			return fmt.Errorf("read downloaded binary header: %w", rErr)
		} else {
			_, _ = io.ReadFull(rf, hdr)
			_ = rf.Close()
		}
		if string(hdr) != "\x7fELF" {
			return fmt.Errorf("downloaded Coraza-Caddy file is not a valid Linux ELF binary")
		}
	}
	if err := os.Chmod(tmpPath, 0755); err != nil {
		return fmt.Errorf("chmod temp binary: %w", err)
	}

	// Verify the binary executes and includes http.handlers.waf before swapping.
	verCtx, verCancel := context.WithTimeout(context.Background(), 5*time.Second)
	verOut, verErr := exec.CommandContext(verCtx, tmpPath, "version").CombinedOutput()
	verCancel()
	if verErr != nil {
		return fmt.Errorf("downloaded Caddy binary failed version check: %w (%s)", verErr, strings.TrimSpace(string(verOut)))
	}
	if !checkCaddyHasCoraza(tmpPath) {
		return fmt.Errorf("downloaded Caddy binary does not include %s module", corazaHandlerName)
	}

	// Back up existing Caddy binary for automatic rollback.
	backupPath := caddyPath + ".bak"
	hadOld := false
	if _, statErr := os.Stat(caddyPath); statErr == nil {
		if err := copyFile(caddyPath, backupPath, 0755); err != nil {
			return fmt.Errorf("backup existing caddy binary: %w", err)
		}
		hadOld = true
	}

	// Atomic replace on the same filesystem.
	if err := os.Rename(tmpPath, caddyPath); err != nil {
		return fmt.Errorf("replace caddy binary: %w", err)
	}

	// Preserve Linux file capabilities if setcap is present so Caddy can bind :80/:443 as non-root.
	applyCaddyBindCap(caddyPath)

	if out, err := exec.Command("systemctl", "restart", "caddy").CombinedOutput(); err != nil {
		if hadOld {
			rollbackCaddyBinary(backupPath, caddyPath)
		}
		return fmt.Errorf("caddy restart failed (rolled back): %w (%s)", err, strings.TrimSpace(string(out)))
	}

	if err := waitForCaddyAdmin("http://127.0.0.1:2019/config/", 15*time.Second); err != nil {
		if hadOld {
			rollbackCaddyBinary(backupPath, caddyPath)
		}
		return fmt.Errorf("caddy admin API unhealthy after Coraza install (rolled back): %w", err)
	}

	InvalidateCorazaCache()
	return nil
}

func applyCaddyBindCap(caddyPath string) {
	if setcapPath, err := exec.LookPath("setcap"); err == nil {
		_ = exec.Command(setcapPath, "cap_net_bind_service=+ep", caddyPath).Run()
	}
}

// rollbackCaddyBinary restores the backup binary AND re-applies cap_net_bind_service (C-02).
func rollbackCaddyBinary(backupPath, caddyPath string) {
	if err := os.Rename(backupPath, caddyPath); err == nil {
		applyCaddyBindCap(caddyPath)
	}
	_ = exec.Command("systemctl", "restart", "caddy").Run()
}

func waitForCaddyAdmin(url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: 2 * time.Second}
	var lastErr error
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode < 500 {
				return nil
			}
			lastErr = fmt.Errorf("status %d", resp.StatusCode)
		} else {
			lastErr = err
		}
		time.Sleep(500 * time.Millisecond)
	}
	return lastErr
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// BuildCorazaDirectives generates validated Coraza SecLang directives for a Caddy site
// using Coraza's embedded OWASP CRS virtual filesystem (load_owasp_crs: true).
// All inputs are strictly validated to prevent raw SecLang directive injection.
func BuildCorazaDirectives(cfg WAFConfig, exclusions []WAFExclusion) (string, error) {
	if err := ValidateWAFConfig(&cfg); err != nil {
		return "", err
	}
	if cfg.Mode == "off" {
		return "", nil
	}

	engine := "DetectionOnly"
	if cfg.Mode == "block" {
		engine = "On"
	}

	var b strings.Builder
	b.WriteString("# Managed by VidexPulse - Coraza Caddy WAF\n")
	b.WriteString("Include @coraza.conf-recommended\n")
	b.WriteString("Include @crs-setup.conf.example\n")
	b.WriteString("SecRequestBodyAccess On\n")
	b.WriteString("SecRequestBodyLimit 13107200\n")
	b.WriteString("SecRequestBodyNoFilesLimit 131072\n")
	bodyLimitAction := "ProcessPartial"
	if cfg.Mode == "block" {
		bodyLimitAction = "Reject"
	}
	b.WriteString("SecRequestBodyLimitAction " + bodyLimitAction + "\n")
	b.WriteString("SecResponseBodyAccess Off\n")
	b.WriteString("SecAuditEngine RelevantOnly\n")
	// Go RE2 (used by Coraza) does not support PCRE negative lookahead (?!04).
	// Matches 5xx and 4xx except 404.
	b.WriteString("SecAuditLogRelevantStatus \"^(?:5|40[0-35-9]|4[1-9])\"\n")
	// ABFHZ excludes request/response bodies (C/E/I/J) so passwords, tokens, and uploads are never logged (W-03).
	b.WriteString("SecAuditLogParts ABFHZ\n")
	b.WriteString("SecAuditLogType Serial\n")
	b.WriteString("SecAuditLogFormat JSON\n")
	b.WriteString("SecAuditLog " + CorazaAuditLog + "\n")
	fmt.Fprintf(&b, "SecAction \"id:%d,phase:1,nolog,pass,t:none,setvar:tx.blocking_paranoia_level=%d\"\n", vxRuleIDParanoiaBlocking, cfg.Paranoia)
	fmt.Fprintf(&b, "SecAction \"id:%d,phase:1,nolog,pass,t:none,setvar:tx.detection_paranoia_level=%d\"\n", vxRuleIDParanoiaDetection, cfg.Paranoia)

	// Shared application tuning profiles matching Nginx ModSecurity rules.
	switch cfg.Profile {
	case "wordpress":
		b.WriteString("SecRule REQUEST_URI \"@beginsWith /wp-admin/\" \"id:1000501,phase:1,pass,nolog,ctl:ruleRemoveById=941100,ctl:ruleRemoveById=941160,ctl:ruleRemoveById=942100,ctl:ruleRemoveById=942200\"\n")
		b.WriteString("SecRule REQUEST_URI \"@beginsWith /wp-json/\" \"id:1000502,phase:1,pass,nolog,ctl:ruleRemoveById=941100,ctl:ruleRemoveById=942100\"\n")
		b.WriteString("SecRule REQUEST_URI \"@beginsWith /wp-login.php\" \"id:1000503,phase:1,pass,nolog,ctl:ruleRemoveById=942100\"\n")
	case "spa-api":
		b.WriteString("SecRule REQUEST_HEADERS:Content-Type \"@contains application/json\" \"id:1000601,phase:1,pass,nolog,ctl:ruleRemoveById=920420\"\n")
	}

	b.WriteString("Include @owasp_crs/*.conf\n")

	// Structured per-site exclusions (after CRS load so rule removals apply cleanly).
	// Use 1001000+ range so exclusions can never collide with profile rules 1000500-1000699 (C-01).
	const corazaExclusionBaseID = 1001000
	for i, ex := range exclusions {
		if !ex.Enabled {
			continue
		}
		if err := ValidateWAFExclusion(ex.RuleID, ex.PathPrefix); err != nil {
			continue
		}
		prefix := strings.TrimSpace(ex.PathPrefix)
		if prefix != "" {
			fmt.Fprintf(&b, "SecRule REQUEST_URI \"@beginsWith %s\" \"id:%d,phase:1,pass,nolog,ctl:ruleRemoveById=%d\"\n",
				prefix, corazaExclusionBaseID+i, ex.RuleID)
		} else {
			fmt.Fprintf(&b, "SecRuleRemoveById %d\n", ex.RuleID)
		}
	}

	b.WriteString("SecRuleEngine " + engine + "\n")
	return b.String(), nil
}

// SyncCorazaEvents incrementally parses new JSON lines from the Coraza Caddy audit log into SQLite.
// Uses coraza_audit_v3_offset so hosts upgraded from earlier parsers automatically re-ingest
// the latest 512 KB using the real Coraza v3 top-level messages[] / error_message format.
func SyncCorazaEvents(db *sql.DB) error {
	return syncAuditLogFile(db, CorazaAuditLog, "coraza_audit_v3_offset")
}
