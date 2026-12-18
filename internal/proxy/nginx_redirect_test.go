package proxy

import (
	"strings"
	"testing"
)

func TestRenderNginxVhost_Redirects_V9_19_V9_21(t *testing.T) {
	// 1. V9-19: www.* domain with RedirectWWW=true must NOT produce a self-referential 301 loop
	wwwCfg := SiteConfig{
		Domain:         "www.example.com",
		Engine:         EngineNginx,
		UpstreamTarget: "127.0.0.1:3100",
		ClientMaxBody:  "100M",
		RedirectWWW:    true,
		ForceHTTPS:     true,
		CustomCertPath: "/etc/ssl/example.crt",
		CustomKeyPath:  "/etc/ssl/example.key",
	}
	out, err := renderNginxVhost(wwwCfg)
	if err != nil {
		t.Fatalf("renderNginxVhost failed: %v", err)
	}
	if strings.Contains(out, "if ($host =") {
		t.Fatalf("expected www.example.com not to emit non-www->www if block, got:\n%s", out)
	}
	if !strings.Contains(out, "return 301 https://www.example.com$request_uri;") {
		t.Fatalf("expected HTTP->HTTPS 301 to www.example.com, got:\n%s", out)
	}

	// 2. V9-21: ForceHTTPS without RedirectWWW must use configured .Domain, not $host
	apexHTTPS := SiteConfig{
		Domain:         "example.com",
		Engine:         EngineNginx,
		UpstreamTarget: "127.0.0.1:3100",
		ClientMaxBody:  "100M",
		ForceHTTPS:     true,
		CustomCertPath: "/etc/ssl/example.crt",
		CustomKeyPath:  "/etc/ssl/example.key",
	}
	out, err = renderNginxVhost(apexHTTPS)
	if err != nil {
		t.Fatalf("renderNginxVhost failed: %v", err)
	}
	if strings.Contains(out, "https://$host$request_uri") {
		t.Fatalf("expected configured domain instead of $host in 301 target, got:\n%s", out)
	}
	if !strings.Contains(out, "return 301 https://example.com$request_uri;") {
		t.Fatalf("expected return 301 https://example.com$request_uri;, got:\n%s", out)
	}

	// 3. Apex domain with ForceHTTPS + RedirectWWW redirects to https://www.example.com
	apexWWW := SiteConfig{
		Domain:         "example.com",
		Engine:         EngineNginx,
		UpstreamTarget: "127.0.0.1:3100",
		ClientMaxBody:  "100M",
		ForceHTTPS:     true,
		RedirectWWW:    true,
		CustomCertPath: "/etc/ssl/example.crt",
		CustomKeyPath:  "/etc/ssl/example.key",
	}
	out, err = renderNginxVhost(apexWWW)
	if err != nil {
		t.Fatalf("renderNginxVhost failed: %v", err)
	}
	if !strings.Contains(out, "return 301 https://www.example.com$request_uri;") {
		t.Fatalf("expected return 301 https://www.example.com$request_uri;, got:\n%s", out)
	}
}
