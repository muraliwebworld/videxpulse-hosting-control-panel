package proxy

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

var safeDomainFileRe = regexp.MustCompile(`[^a-z0-9._\-]`)

type NginxDriver struct {
	SitesDir string
}

func NewNginxDriver(sitesDir string) *NginxDriver {
	_ = os.MkdirAll(sitesDir, 0755)
	return &NginxDriver{SitesDir: sitesDir}
}

const nginxVhostTemplate = `# Managed by VidexPulse - Backend Nginx behind Caddy Edge TLS (127.0.0.1:18080)
# Do not edit manually. Caddy handles ports 80/443, Auto-SSL, and HTTP->HTTPS redirects.
server {
    listen 127.0.0.1:18080;
    server_name {{ .Domain }};

    # Trust Caddy loopback proxy for real visitor IP & HTTPS detection
    set_real_ip_from 127.0.0.1;
    real_ip_header X-Forwarded-For;
    real_ip_recursive on;

    client_max_body_size {{ .ClientMaxBody }};
    {{- if .IndexFiles }}
    index {{ .IndexFiles }};
    {{- end }}
    {{- if .GzipEnabled }}
    gzip on;
    gzip_vary on;
    gzip_types text/plain text/css application/json application/javascript text/xml application/xml;
    {{- end }}

    {{- if .SecurityHeaders }}
    # Security Headers
    add_header X-Frame-Options "SAMEORIGIN" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
    add_header Permissions-Policy "camera=(), display-capture=(), geolocation=(), microphone=(), payment=(), usb=()" always;
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    {{- end }}

    # Access & Error Logs for CrowdSec & AI Log Diagnostics
    access_log /var/log/nginx/{{ .SafeName }}.access.log;
    error_log  /var/log/nginx/{{ .SafeName }}.error.log warn;

    {{- if and .WAFEnabled .ModSecAvailable (ne .WAFMode "off") }}
    # ModSecurity v3 + OWASP CRS v4 (managed by VidexPulse)
    modsecurity on;
    modsecurity_rules_file /etc/nginx/modsec/main-{{ .SafeName }}.conf;
    {{- else if .WAFEnabled }}
    # Built-in VidexPulse WAF (fallback when ModSecurity module is not installed)
    location ~* /\.(env|git|hg|svn|htaccess) { return 403; }
    location ~* /(wp-config\.php|xmlrpc\.php) { return 403; }
    if ($request_uri ~* "(\.\./|<script|%3cscript|union\+select|union%20select)") { return 403; }
    {{- end }}

    {{- range .Rules }}
    {{- if .Enabled }}
    {{- if eq .RuleType "redirect_301" }}
    location {{ .SourcePath }} { return 301 {{ .TargetURL }}; }
    {{- else if eq .RuleType "redirect_302" }}
    location {{ .SourcePath }} { return 302 {{ .TargetURL }}; }
    {{- else if eq .RuleType "rewrite" }}
    rewrite ^{{ .SourcePath }}(.*)$ {{ .TargetURL }} last;
    {{- end }}
    {{- end }}
    {{- end }}

    {{- if .CustomDirectives }}
    {{ .CustomDirectives }}
    {{- end }}

    location / {
        proxy_pass {{ .UpstreamURL }};
        proxy_http_version 1.1;

        # WebSocket & Server-Sent Events (SSE) support for n8n & AI streaming
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
        {{- if .ProxyBuffering }}
        proxy_buffering on;
        {{- else }}
        proxy_buffering off;
        proxy_cache off;
        {{- end }}

        set $vx_proto http;
        if ($http_x_forwarded_proto = "https") {
            set $vx_proto https;
        }
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $vx_proto;

        proxy_connect_timeout 60s;
        proxy_send_timeout {{ .ProxyReadTimeout }};
        proxy_read_timeout {{ .ProxyReadTimeout }};
    }
}
`

func renderNginxVhost(cfg SiteConfig) (string, error) {
	safeName := SanitizeDomainFilename(cfg.Domain)
	tmpl, err := template.New("nginx_vhost").Parse(nginxVhostTemplate)
	if err != nil {
		return "", fmt.Errorf("parse nginx template: %w", err)
	}

	readTimeout := cfg.ProxyReadTimeout
	if readTimeout == "" {
		readTimeout = "300s"
	}
	nonWWW := strings.TrimPrefix(cfg.Domain, "www.")
	canRedirectWWW := cfg.RedirectWWW && !strings.HasPrefix(strings.ToLower(cfg.Domain), "www.")

	wafMode := strings.ToLower(strings.TrimSpace(cfg.WAFMode))
	if wafMode == "" {
		if cfg.WAFEnabled {
			wafMode = "detect"
		} else {
			wafMode = "off"
		}
	}

	data := map[string]any{
		"Domain":           cfg.Domain,
		"SafeName":         safeName,
		"UpstreamURL":      normalizeHTTPURL(cfg.UpstreamTarget),
		"WAFEnabled":       cfg.WAFEnabled,
		"WAFMode":          wafMode,
		"ModSecAvailable":  cfg.ModSecAvailable,
		"ClientMaxBody":    cfg.ClientMaxBody,
		"ProxyReadTimeout": readTimeout,
		"GzipEnabled":      cfg.GzipEnabled,
		"SecurityHeaders":  cfg.SecurityHeaders,
		"ProxyBuffering":   cfg.ProxyBuffering,
		"ForceHTTPS":       cfg.ForceHTTPS,
		"RedirectWWW":      canRedirectWWW,
		"NonWWWDomain":     nonWWW,
		"IndexFiles":       cfg.IndexFiles,
		"CustomDirectives": cfg.CustomDirectives,
		"Rules":            cfg.Rules,
		"CustomCertPath":   cfg.CustomCertPath,
		"CustomKeyPath":    cfg.CustomKeyPath,
	}

	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, data); err != nil {
		return "", fmt.Errorf("render nginx vhost: %w", err)
	}
	return rendered.String(), nil
}

func (n *NginxDriver) UpsertSite(cfg SiteConfig) error {
	if err := os.MkdirAll(n.SitesDir, 0755); err != nil {
		return err
	}

	safeName := SanitizeDomainFilename(cfg.Domain)
	finalPath := filepath.Join(n.SitesDir, safeName+".conf")
	backupPath := finalPath + ".bak"
	tempPath := finalPath + ".tmp"

	// Backup existing config if updating
	hadExisting := false
	if existing, err := os.ReadFile(finalPath); err == nil {
		hadExisting = true
		_ = os.WriteFile(backupPath, existing, 0644)
	}

	rendered, err := renderNginxVhost(cfg)
	if err != nil {
		return err
	}

	// Write staging file and atomically rename into place
	if err := os.WriteFile(tempPath, []byte(rendered), 0644); err != nil {
		return fmt.Errorf("write temp vhost: %w", err)
	}
	if err := os.Rename(tempPath, finalPath); err != nil {
		return fmt.Errorf("atomic swap vhost: %w", err)
	}

	// Validate with nginx -t before reloading
	if err := n.testConfig(); err != nil {
		// Rollback immediately on invalid syntax
		if hadExisting {
			_ = os.Rename(backupPath, finalPath)
		} else {
			_ = os.Remove(finalPath)
		}
		return fmt.Errorf("nginx config validation failed (rolled back): %w", err)
	}

	_ = os.Remove(backupPath)
	return n.Reload()
}

func (n *NginxDriver) RemoveSite(domain string) error {
	safeName := SanitizeDomainFilename(domain)
	finalPath := filepath.Join(n.SitesDir, safeName+".conf")
	if err := os.Remove(finalPath); err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := n.testConfig(); err != nil {
		return err
	}
	return n.Reload()
}

func (n *NginxDriver) testConfig() error {
	cmd := exec.Command("nginx", "-t")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (n *NginxDriver) Reload() error {
	if exec.Command("systemctl", "is-active", "--quiet", "nginx").Run() != nil {
		cmd := exec.Command("systemctl", "start", "nginx")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("nginx start failed (check if Caddy is already bound to ports 80/443): %w (%s)", err, strings.TrimSpace(string(out)))
		}
		return nil
	}
	cmd := exec.Command("systemctl", "reload", "nginx")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("nginx reload failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// SanitizeDomainFilename normalizes a domain into a safe filename token.
// Single source of truth shared by Nginx vhost and ModSecurity entrypoint filenames (W-10).
func SanitizeDomainFilename(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	d = strings.ReplaceAll(d, "..", "_")
	return safeDomainFileRe.ReplaceAllString(d, "_")
}
