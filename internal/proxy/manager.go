package proxy

import (
	"fmt"
	"strings"
)

type EngineType string

const (
	EngineCaddy      EngineType = "caddy"
	EngineNginx      EngineType = "nginx"
	NginxBackendAddr            = "127.0.0.1:18080"
)

type SiteRule struct {
	ID         int    `json:"id"`
	Domain     string `json:"domain"`
	RuleType   string `json:"rule_type"` // "redirect_301", "redirect_302", "rewrite"
	SourcePath string `json:"source_path"`
	TargetURL  string `json:"target_url"`
	Enabled    bool   `json:"enabled"`
}

type SiteConfig struct {
	Domain           string     `json:"domain"`
	Engine           EngineType `json:"proxy_engine"`    // "caddy" or "nginx"
	UpstreamTarget   string     `json:"upstream_target"` // e.g. "127.0.0.1:5678" or "http://127.0.0.1:3000"
	SSLEnabled       bool       `json:"ssl_enabled"`
	WAFEnabled       bool       `json:"waf_enabled"`
	WAFMode          string     `json:"waf_mode,omitempty"`     // "off" | "detect" | "block"
	WAFParanoia      int        `json:"waf_paranoia,omitempty"` // 1..4
	WAFRuleset       string     `json:"waf_ruleset,omitempty"`  // "owasp-crs" | "atomic-basic"
	WAFProfile       string     `json:"waf_profile,omitempty"`  // "generic" | "wordpress" | "spa-api"
	ModSecAvailable  bool       `json:"-"`
	CorazaAvailable  bool       `json:"-"`
	WAFDirectives    string     `json:"-"`
	ClientMaxBody    string     `json:"client_max_body"` // e.g. "100M" for n8n/AI
	ProxyReadTimeout string     `json:"proxy_read_timeout,omitempty"`
	GzipEnabled      bool       `json:"gzip_enabled,omitempty"`
	SecurityHeaders  bool       `json:"security_headers,omitempty"`
	ProxyBuffering   bool       `json:"proxy_buffering,omitempty"`
	ForceHTTPS       bool       `json:"force_https,omitempty"`
	RedirectWWW      bool       `json:"redirect_www,omitempty"`
	IndexFiles       string     `json:"index_files,omitempty"`
	CustomDirectives string     `json:"custom_directives,omitempty"`
	ApacheDirectives string     `json:"apache_directives,omitempty"`
	Rules            []SiteRule `json:"rules,omitempty"`
	CustomCertPath          string     `json:"custom_cert_path,omitempty"`
	CustomKeyPath           string     `json:"custom_key_path,omitempty"`
	PreserveUpstreamHeaders bool       `json:"-"`
}

type Driver interface {
	UpsertSite(cfg SiteConfig) error
	RemoveSite(domain string) error
	Reload() error
}

// DualProxyManager routes site operations to Caddy or Nginx based on the site's chosen engine.
type DualProxyManager struct {
	Caddy *CaddyDriver
	Nginx *NginxDriver
}

func NewDualProxyManager() *DualProxyManager {
	return &DualProxyManager{
		Caddy: NewCaddyDriver("http://127.0.0.1:2019"),
		Nginx: NewNginxDriver("/etc/vxpanel/nginx/sites-enabled"),
	}
}

func (m *DualProxyManager) UpsertSite(cfg SiteConfig) error {
	if cfg.Domain == "" || cfg.UpstreamTarget == "" {
		return fmt.Errorf("domain and upstream_target are required")
	}
	if cfg.ClientMaxBody == "" {
		cfg.ClientMaxBody = "100M"
	}

	switch cfg.Engine {
	case EngineCaddy, "":
		return m.Caddy.UpsertSite(cfg)
	case EngineNginx:
		if err := m.Nginx.UpsertSite(cfg); err != nil {
			return err
		}
		// Put Caddy in front of Nginx (Edge TLS on 80/443 -> Nginx HTTP loopback on 127.0.0.1:8080)
		// so every Nginx domain gets automatic HTTPS/ACME with zero port conflicts.
		edgeCfg := SiteConfig{
			Domain:                  cfg.Domain,
			Engine:                  EngineCaddy,
			UpstreamTarget:          NginxBackendAddr,
			SSLEnabled:              true,
			WAFEnabled:              false, // Handled by Nginx backend
			ForceHTTPS:              cfg.ForceHTTPS,
			RedirectWWW:             cfg.RedirectWWW,
			PreserveUpstreamHeaders: true, // Preserve Nginx custom CSP / X-Frame-Options headers
		}
		if err := m.Caddy.UpsertSite(edgeCfg); err != nil {
			return fmt.Errorf("nginx updated on %s, but caddy edge sync failed: %w", NginxBackendAddr, err)
		}
		return nil
	default:
		return fmt.Errorf("unsupported proxy engine: %s", cfg.Engine)
	}
}

func (m *DualProxyManager) RemoveSite(domain string, engine EngineType) error {
	switch engine {
	case EngineCaddy, "":
		return m.Caddy.RemoveSite(domain)
	case EngineNginx:
		_ = m.Caddy.RemoveSite(domain)
		return m.Nginx.RemoveSite(domain)
	default:
		return fmt.Errorf("unsupported proxy engine: %s", engine)
	}
}

// normalizeHostPort strips http:// or https:// for Caddy's reverse_proxy dial target.
func normalizeHostPort(upstream string) string {
	u := strings.TrimPrefix(upstream, "http://")
	u = strings.TrimPrefix(u, "https://")
	return strings.TrimSuffix(u, "/")
}

// normalizeHTTPURL ensures http:// prefix for Nginx proxy_pass.
func normalizeHTTPURL(upstream string) string {
	if strings.HasPrefix(upstream, "http://") || strings.HasPrefix(upstream, "https://") {
		return upstream
	}
	return "http://" + upstream
}
