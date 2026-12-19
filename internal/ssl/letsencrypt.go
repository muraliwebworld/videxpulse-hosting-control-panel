package ssl

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	leDomainRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)
	leEmailRe  = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)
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

// IssueLetsEncryptCert obtains a free Let's Encrypt TLS certificate for domain using
// certbot --standalone, saves it into certDir + custom_certs, and restores any
// stopped proxy services (caddy/nginx) before returning.
func IssueLetsEncryptCert(db *sql.DB, certDir, domain, email string) (CustomCertRecord, error) {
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

	args := []string{
		"certonly",
		"--standalone",
		"--non-interactive",
		"--agree-tos",
		"--keep-until-expiring",
		"--email", email,
		"-d", domain,
	}
	if out, err := exec.Command("certbot", args...).CombinedOutput(); err != nil {
		return CustomCertRecord{}, fmt.Errorf("certbot failed for %s: %w (%s)", domain, err, strings.TrimSpace(string(out)))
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
