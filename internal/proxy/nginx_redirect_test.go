package proxy

import (
	"strings"
	"testing"
)

func TestRenderNginxVhost_CaddyEdgeBackend(t *testing.T) {
	cfg := SiteConfig{
		Domain:         "test.sarwa.in",
		Engine:         EngineNginx,
		UpstreamTarget: "127.0.0.1:3100",
		ClientMaxBody:  "100M",
		ForceHTTPS:     true,
		RedirectWWW:    true,
	}
	out, err := renderNginxVhost(cfg)
	if err != nil {
		t.Fatalf("renderNginxVhost failed: %v", err)
	}
	if !strings.Contains(out, "listen 127.0.0.1:18080;") {
		t.Fatalf("expected Nginx to listen on loopback 127.0.0.1:18080 behind Caddy, got:\n%s", out)
	}
	if strings.Contains(out, "listen 80;") || strings.Contains(out, "listen 443 ssl;") {
		t.Fatalf("expected Nginx not to bind public ports 80/443 behind Caddy, got:\n%s", out)
	}
	if !strings.Contains(out, "set_real_ip_from 127.0.0.1;") {
		t.Fatalf("expected real IP trust for Caddy loopback, got:\n%s", out)
	}
	if !strings.Contains(out, "proxy_set_header X-Forwarded-Proto $http_x_forwarded_proto;") {
		t.Fatalf("expected forwarded proto propagation from Caddy, got:\n%s", out)
	}
	if strings.Contains(out, "return 301 https://") {
		t.Fatalf("expected HTTP->HTTPS redirect to be handled by Caddy edge, not Nginx loopback, got:\n%s", out)
	}
}
