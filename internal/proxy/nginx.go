package proxy

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

type NginxDriver struct {
	SitesDir string
}

func NewNginxDriver(sitesDir string) *NginxDriver {
	_ = os.MkdirAll(sitesDir, 0755)
	return &NginxDriver{SitesDir: sitesDir}
}

const nginxVhostTemplate = `# Managed by VidexPulse - Do not edit manually
    {{- if and .ForceHTTPS .CustomCertPath }}
server {
    listen 80;
    listen [::]:80;
    server_name {{ .Domain }};
    return 301 https://{{ if .RedirectWWW }}www.{{ .NonWWWDomain }}{{ else }}{{ .Domain }}{{ end }}$request_uri;
}
{{- end }}
server {
    {{- if not (and .ForceHTTPS .CustomCertPath) }}
    listen 80;
    listen [::]:80;
    {{- end }}
    {{- if .CustomCertPath }}
    listen 443 ssl;
    listen [::]:443 ssl;
    ssl_certificate {{ .CustomCertPath }};
    ssl_certificate_key {{ .CustomKeyPath }};
    {{- end }}
    server_name {{ .Domain }};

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
    {{- if .CustomCertPath }}
    add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
    {{- end }}
    {{- end }}

    # Access & Error Logs for CrowdSec & AI Log Diagnostics
    access_log /var/log/nginx/{{ .SafeName }}.access.log;
    error_log  /var/log/nginx/{{ .SafeName }}.error.log warn;

    {{- if .WAFEnabled }}
    # Built-in VidexPulse WAF: block sensitive dotfiles, xmlrpc, and common SQLi/XSS/traversal patterns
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

    {{- if .RedirectWWW }}
    if ($host = '{{ .NonWWWDomain }}') {
        return 301 {{ if .ForceHTTPS }}https{{ else }}$scheme{{ end }}://www.{{ .NonWWWDomain }}$request_uri;
    }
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

        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;

        proxy_connect_timeout 60s;
        proxy_send_timeout {{ .ProxyReadTimeout }};
        proxy_read_timeout {{ .ProxyReadTimeout }};
    }
}
`

func renderNginxVhost(cfg SiteConfig) (string, error) {
	safeName := sanitizeDomainFilename(cfg.Domain)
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

	data := map[string]any{
		"Domain":           cfg.Domain,
		"SafeName":         safeName,
		"UpstreamURL":      normalizeHTTPURL(cfg.UpstreamTarget),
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

	safeName := sanitizeDomainFilename(cfg.Domain)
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
	safeName := sanitizeDomainFilename(domain)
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

func sanitizeDomainFilename(domain string) string {
	r := strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_")
	return r.Replace(strings.ToLower(strings.TrimSpace(domain)))
}
