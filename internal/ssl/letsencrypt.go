package ssl

import (
	"database/sql"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/proxy"
)

var (
	leDomainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	leEmailRe  = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
	leIssueMu  sync.Mutex
)

func isServiceActive(name string) bool {
	return exec.Command("systemctl", "is-active", "--quiet", name).Run() == nil
}

func ensureCertbotInstalled() error {
	if _, err := exec.LookPath("certbot"); err == nil {
		return nil
	}
	if _, err := exec.LookPath("apt-get"); err == nil {
		cmd := exec.Command("apt-get", "install", "-y", "certbot")
		cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("install certbot failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	if _, err := exec.LookPath("dnf"); err == nil {
		if out, err := exec.Command("dnf", "install", "-y", "certbot").CombinedOutput(); err != nil {
			return fmt.Errorf("install certbot failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	return fmt.Errorf("certbot is not installed and no supported package manager (apt-get/dnf) was found")
}

// ACMEWebroot references proxy.ACMEWebroot so Certbot and Caddy never drift (N-17).
const ACMEWebroot = proxy.ACMEWebroot

// TryAcquireIssuance acquires the single global Let's Encrypt issuance lock (N-15).
// Callers that receive true must call ReleaseIssuance when finished.
func TryAcquireIssuance() bool {
	return leIssueMu.TryLock()
}

// ReleaseIssuance releases the single global Let's Encrypt issuance lock.
func ReleaseIssuance() {
	leIssueMu.Unlock()
}

// IssueLetsEncryptCert acquires the global issuance lock and obtains a Let's Encrypt TLS certificate.
func IssueLetsEncryptCert(db *sql.DB, certDir, domain, email string) (CustomCertRecord, error) {
	if !TryAcquireIssuance() {
		return CustomCertRecord{}, fmt.Errorf("another Let's Encrypt certificate issuance is already in progress; please wait and try again")
	}
	defer ReleaseIssuance()
	return IssueLetsEncryptCertLocked(db, certDir, domain, email)
}

// IssueLetsEncryptCertLocked obtains a free Let's Encrypt TLS certificate assuming the caller
// already holds the global lock via TryAcquireIssuance (N-15).
// It uses zero-downtime --webroot via Caddy's /.well-known/acme-challenge/* handler first (N-16).
func IssueLetsEncryptCertLocked(db *sql.DB, certDir, domain, email string) (CustomCertRecord, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	email = strings.TrimSpace(email)
	if !leDomainRe.MatchString(domain) {
		return CustomCertRecord{}, fmt.Errorf("invalid domain name: %s", domain)
	}
	if !leEmailRe.MatchString(email) {
		return CustomCertRecord{}, fmt.Errorf("valid email address is required for Let's Encrypt")
	}

	if err := ensureCertbotInstalled(); err != nil {
		return CustomCertRecord{}, err
	}

	challengeDir := filepath.Join(ACMEWebroot, ".well-known", "acme-challenge")
	if err := os.MkdirAll(challengeDir, 0755); err != nil {
		return CustomCertRecord{}, fmt.Errorf("create ACME webroot: %w", err)
	}
	for _, dir := range []string{ACMEWebroot, filepath.Join(ACMEWebroot, ".well-known"), challengeDir} {
		if err := os.Chmod(dir, 0755); err != nil {
			log.Printf("[SSL] warning: chmod 0755 %s failed: %v", dir, err)
		}
	}

	// Zero-downtime HTTP-01 challenge served by Caddy (does not pause any hosted site)
	webrootArgs := []string{
		"certonly",
		"--webroot",
		"-w", ACMEWebroot,
		"--non-interactive",
		"--agree-tos",
		"--keep-until-expiring",
		"--email", email,
		"-d", domain,
	}
	webrootOut, webrootErr := exec.Command("certbot", webrootArgs...).CombinedOutput()
	if webrootErr != nil {
		log.Printf("[SSL] certbot --webroot failed for %s: %v (%s) — falling back to --standalone", domain, webrootErr, strings.TrimSpace(string(webrootOut)))
		// Fall back to --standalone only if webroot challenge did not succeed (e.g. port 80 proxy not serving webroot yet)
		caddyWasActive := isServiceActive("caddy")
		nginxWasActive := isServiceActive("nginx")
		if caddyWasActive {
			_ = exec.Command("systemctl", "stop", "caddy").Run()
		}
		if nginxWasActive {
			_ = exec.Command("systemctl", "stop", "nginx").Run()
		}
		defer func() {
			if caddyWasActive {
				_ = exec.Command("systemctl", "start", "caddy").Run()
			}
			if nginxWasActive {
				_ = exec.Command("systemctl", "start", "nginx").Run()
			}
		}()

		standaloneArgs := []string{
			"certonly",
			"--standalone",
			"--non-interactive",
			"--agree-tos",
			"--keep-until-expiring",
			"--email", email,
			"-d", domain,
		}
		if out, err := exec.Command("certbot", standaloneArgs...).CombinedOutput(); err != nil {
			return CustomCertRecord{}, fmt.Errorf("certbot failed for %s (webroot: %s; standalone: %w: %s)", domain, strings.TrimSpace(string(webrootOut)), err, strings.TrimSpace(string(out)))
		}
	}

	liveDir := filepath.Join("/etc/letsencrypt/live", domain)
	certPEM, err := os.ReadFile(filepath.Join(liveDir, "fullchain.pem"))
	if err != nil {
		return CustomCertRecord{}, fmt.Errorf("read issued fullchain.pem: %w", err)
	}
	keyPEM, err := os.ReadFile(filepath.Join(liveDir, "privkey.pem"))
	if err != nil {
		return CustomCertRecord{}, fmt.Errorf("read issued privkey.pem: %w", err)
	}

	return SaveCustomCert(db, certDir, domain, string(certPEM), string(keyPEM))
}
