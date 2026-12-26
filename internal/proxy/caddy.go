package proxy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type CaddyDriver struct {
	AdminURL string
	Client   *http.Client
}

func NewCaddyDriver(adminURL string) *CaddyDriver {
	return &CaddyDriver{
		AdminURL: strings.TrimSuffix(adminURL, "/"),
		Client:   &http.Client{Timeout: 10 * time.Second},
	}
}

const (
	// ACMEWebroot is stored outside /var/lib/vxpanel (which is chmod 700 root:root)
	// so the unprivileged caddy user can traverse and serve HTTP-01 challenge files (N-17).
	ACMEWebroot     = "/var/lib/vxpanel-acme"
	acmeRouteID     = "vx_acme_webroot"
	acmeChallengeGl = "/.well-known/acme-challenge/*"
)

// buildCaddyACMERoute returns the single server-level HTTP-01 ACME challenge route (N-17, N-18, N-22).
// pass_thru lets non-existent challenge paths fall through to the matched site/app instead of 403.
// No hide list is set because the route match already restricts it to /.well-known/acme-challenge/*
// and Caddy's file_server hide does not support '!' negation syntax (N-22).
func buildCaddyACMERoute() map[string]any {
	return map[string]any{
		"@id": acmeRouteID,
		"match": []map[string]any{{
			"method": []string{"GET", "HEAD"},
			"path":   []string{acmeChallengeGl},
		}},
		"handle": []map[string]any{{
			"handler":   "file_server",
			"root":      ACMEWebroot,
			"pass_thru": true,
		}},
	}
}

// EnsureACMERoute ensures the single hoisted ACME webroot route exists on an already-initialized server (N-23).
// It checks HTTP status codes on both PATCH and PUT and returns an explicit error on failure.
func (c *CaddyDriver) EnsureACMERoute() error {
	acmePayload, err := json.Marshal(buildCaddyACMERoute())
	if err != nil {
		return fmt.Errorf("marshal ACME route: %w", err)
	}
	checkResp, err := c.Client.Get(c.AdminURL + "/id/" + acmeRouteID)
	if err != nil {
		return fmt.Errorf("check ACME route: %w", err)
	}
	if checkResp.StatusCode == http.StatusOK {
		// Read existing route and skip redundant PATCH when it already matches desired semantics (N-29).
		existingRaw, readErr := io.ReadAll(io.LimitReader(checkResp.Body, 8192))
		checkResp.Body.Close()
		if readErr == nil && bytes.Equal(canonicalJSON(existingRaw), canonicalJSON(acmePayload)) {
			return nil
		}
		// Refresh in place so upgraded configs receive pass_thru/root/no-hide immediately.
		req, err := http.NewRequest(http.MethodPatch, c.AdminURL+"/id/"+acmeRouteID, bytes.NewReader(acmePayload))
		if err != nil {
			return fmt.Errorf("build ACME route PATCH: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.Client.Do(req)
		if err != nil {
			log.Printf("[Proxy] failed to patch ACME route %s: %v", acmeRouteID, err)
			return fmt.Errorf("patch ACME route: %w", err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			log.Printf("[Proxy] Caddy rejected ACME route PATCH (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBytes)))
			return fmt.Errorf("caddy rejected ACME route PATCH (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBytes)))
		}
		return nil
	}
	checkResp.Body.Close()

	// Insert at index 0 so it evaluates before site routes (which are terminal).
	req, err := http.NewRequest(http.MethodPut, c.AdminURL+"/config/apps/http/servers/vxpanel_srv/routes/0", bytes.NewReader(acmePayload))
	if err != nil {
		return fmt.Errorf("build ACME route PUT: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Client.Do(req)
	if err != nil {
		log.Printf("[Proxy] failed to insert ACME route %s: %v", acmeRouteID, err)
		return fmt.Errorf("insert ACME route: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		log.Printf("[Proxy] Caddy rejected ACME route PUT (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBytes)))
		return fmt.Errorf("caddy rejected ACME route PUT (%d): %s", resp.StatusCode, strings.TrimSpace(string(errBytes)))
	}
	return nil
}

// ensureBaseServer guarantees the primary HTTP/HTTPS server block ('vxpanel_srv') and its routes array exist in Caddy.
func (c *CaddyDriver) ensureBaseServer() error {
	resp, err := c.Client.Get(c.AdminURL + "/config/apps/http/servers/vxpanel_srv/routes")
	if err == nil {
		raw, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		trimmed := strings.TrimSpace(string(raw))
		if resp.StatusCode == http.StatusOK && readErr == nil && strings.HasPrefix(trimmed, "[") {
			// Best-effort: the ACME route is a prerequisite for Let's Encrypt, not for site
			// upsert. A failure here must not block unrelated site operations (N-27).
			if err := c.EnsureACMERoute(); err != nil {
				log.Printf("[Proxy] warning: could not ensure ACME webroot route: %v", err)
			}
			return nil
		}
	}

	baseConfig := map[string]any{
		"apps": map[string]any{
			"http": map[string]any{
				"servers": map[string]any{
					"vxpanel_srv": map[string]any{
						"listen": []string{":80", ":443"},
						"routes": []any{buildCaddyACMERoute()},
					},
				},
			},
		},
	}

	body, _ := json.Marshal(baseConfig)
	req, _ := http.NewRequest(http.MethodPost, c.AdminURL+"/load", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	res, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("caddy admin API unreachable: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(res.Body)
		return fmt.Errorf("caddy init failed (%d): %s", res.StatusCode, string(errBytes))
	}
	return nil
}

func (c *CaddyDriver) UpsertSite(cfg SiteConfig) error {
	if err := c.ensureBaseServer(); err != nil {
		return err
	}

	routeID := siteRouteID(cfg.Domain)
	dialTarget := normalizeHostPort(cfg.UpstreamTarget)
	rawTarget := strings.ToLower(strings.TrimSpace(cfg.UpstreamTarget))
	vxpanelUsesTLS := os.Getenv("VXPANEL_INSECURE_HTTP") != "true"
	isTLSUpstream := strings.HasPrefix(rawTarget, "https://") ||
		(!strings.HasPrefix(rawTarget, "http://") && vxpanelUsesTLS && (dialTarget == "127.0.0.1:8443" || dialTarget == "localhost:8443"))

	// Remove existing route with same ID if present (clean idempotent update)
	_ = c.RemoveSite(cfg.Domain)

	reverseProxyHandler := map[string]any{
		"handler": "reverse_proxy",
		"upstreams": []map[string]string{
			{"dial": dialTarget},
		},
		"headers": map[string]any{
			"request": map[string]any{
				"set": map[string][]string{
					"Host":              {"{http.request.host}"},
					"X-Forwarded-Proto": {"{http.request.scheme}"},
					"X-Real-IP":         {"{http.request.remote.host}"},
				},
			},
		},
	}
	if isTLSUpstream {
		tlsTransport := map[string]any{}
		if isLoopbackHostPort(dialTarget) {
			tlsTransport["insecure_skip_verify"] = true
		}
		reverseProxyHandler["transport"] = map[string]any{
			"protocol": "http",
			"tls":      tlsTransport,
		}
	}

	var handlers []map[string]any
	if cfg.PreserveUpstreamHeaders {
		handlers = []map[string]any{reverseProxyHandler}
	} else {
		handlers = []map[string]any{
			{
				"handler": "headers",
				"response": map[string]any{
					"set": map[string][]string{
						"X-Frame-Options":        {"SAMEORIGIN"},
						"X-Content-Type-Options": {"nosniff"},
						"Referrer-Policy":        {"strict-origin-when-cross-origin"},
					},
				},
			},
			reverseProxyHandler,
		}
	}

	subroutes := buildCaddySubroutes(cfg)
	subroutes = append(subroutes, map[string]any{"handle": handlers})

	routePayload := map[string]any{
		"@id": routeID,
		"match": []map[string]any{
			{"host": []string{cfg.Domain}},
		},
		"handle": []map[string]any{
			{
				"handler": "subroute",
				"routes":  subroutes,
			},
		},
		"terminal": true,
	}

	body, err := json.Marshal(routePayload)
	if err != nil {
		return err
	}

	endpoint := fmt.Sprintf("%s/config/apps/http/servers/vxpanel_srv/routes", c.AdminURL)
	req, _ := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")

	res, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("caddy add route failed: %w", err)
	}
	defer res.Body.Close()

	if res.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(res.Body)
		return fmt.Errorf("caddy rejected route (%d): %s", res.StatusCode, string(errBytes))
	}

	return nil
}

func buildCaddySubroutes(cfg SiteConfig) []map[string]any {
	subroutes := []map[string]any{}
	// Only apply non-www -> www redirect on apex/non-www domains to prevent self-redirect loops (V9-19, V9-24).
	// Exempt /.well-known/acme-challenge/* from redirects so HTTP-01 ACME validation always succeeds (V9-23).
	// The ACME file_server itself is hoisted once at the server level (vx_acme_webroot, N-18).
	isNonWWW := !strings.HasPrefix(strings.ToLower(cfg.Domain), "www.")
	if cfg.RedirectWWW && isNonWWW {
		scheme := "{http.request.scheme}"
		if cfg.ForceHTTPS {
			scheme = "https"
		}
		subroutes = append(subroutes, map[string]any{
			"match": []map[string]any{{
				"not": []map[string]any{{"path": []string{"/.well-known/acme-challenge/*"}}},
			}},
			"handle": []map[string]any{{
				"handler":     "static_response",
				"status_code": 301,
				"headers":     map[string][]string{"Location": {scheme + "://www." + cfg.Domain + "{http.request.uri}"}},
			}},
		})
	} else if cfg.ForceHTTPS {
		subroutes = append(subroutes, map[string]any{
			"match": []map[string]any{{
				"protocol": "http",
				"not":      []map[string]any{{"path": []string{"/.well-known/acme-challenge/*"}}},
			}},
			"handle": []map[string]any{{
				"handler":     "static_response",
				"status_code": 301,
				"headers":     map[string][]string{"Location": {"https://" + cfg.Domain + "{http.request.uri}"}},
			}},
		})
	}
	if cfg.WAFEnabled && cfg.WAFMode != "off" {
		if cfg.CorazaAvailable && cfg.WAFDirectives != "" {
			// Native Coraza-Caddy v2 (OWASP CRS v4) handler.
			// Valid HTTP-01 ACME challenges are already served at server route index 0 (vx_acme_webroot),
			// so non-existent /.well-known/acme-challenge/* paths cannot bypass WAF inspection.
			subroutes = append(subroutes, map[string]any{
				"handle": []map[string]any{{
					"handler":        "waf",
					"load_owasp_crs": true,
					"directives":     cfg.WAFDirectives,
				}},
			})
		} else {
			// Fallback built-in Caddy WAF rules when coraza-caddy module is not installed.
			subroutes = append(subroutes,
				map[string]any{
					"match": []map[string]any{{
						"path": []string{"/.env*", "/.git*", "/.htaccess*", "/.htpasswd*", "/wp-config.php*", "/xmlrpc.php", "*/.env*", "*/.git*", "*/.htaccess*", "*/.htpasswd*"},
					}},
					"handle": []map[string]any{{
						"handler":     "static_response",
						"status_code": 403,
						"body":        "Forbidden by VidexPulse WAF",
					}},
				},
				map[string]any{
					"match": []map[string]any{{
						"path_regexp": map[string]any{
							"name":    "vx_waf_path",
							"pattern": `(?i)(\.\./|\.\.\\|<script|%3cscript)`,
						},
					}},
					"handle": []map[string]any{{
						"handler":     "static_response",
						"status_code": 403,
						"body":        "Forbidden by VidexPulse WAF",
					}},
				},
			)
		}
	}
	for _, r := range cfg.Rules {
		if !r.Enabled || r.SourcePath == "" || r.TargetURL == "" {
			continue
		}
		src := r.SourcePath
		if !strings.HasPrefix(src, "/") {
			src = "/" + src
		}
		switch r.RuleType {
		case "redirect_301":
			subroutes = append(subroutes, map[string]any{
				"match": []map[string]any{{"path": []string{src}}},
				"handle": []map[string]any{{
					"handler":     "static_response",
					"status_code": 301,
					"headers":     map[string][]string{"Location": {r.TargetURL}},
				}},
			})
		case "redirect_302":
			subroutes = append(subroutes, map[string]any{
				"match": []map[string]any{{"path": []string{src}}},
				"handle": []map[string]any{{
					"handler":     "static_response",
					"status_code": 302,
					"headers":     map[string][]string{"Location": {r.TargetURL}},
				}},
			})
		case "rewrite":
			subroutes = append(subroutes, map[string]any{
				"match": []map[string]any{{"path": []string{src}}},
				"handle": []map[string]any{{
					"handler": "rewrite",
					"uri":     r.TargetURL,
				}},
			})
		}
	}
	return subroutes
}

func canonicalJSON(raw []byte) []byte {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	return b
}

func (c *CaddyDriver) RemoveSite(domain string) error {
	routeID := siteRouteID(domain)
	req, _ := http.NewRequest(http.MethodDelete, fmt.Sprintf("%s/id/%s", c.AdminURL, routeID), nil)
	res, err := c.Client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 && res.StatusCode != http.StatusNotFound {
		errBytes, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
		return fmt.Errorf("caddy rejected route delete (%d): %s", res.StatusCode, strings.TrimSpace(string(errBytes)))
	}
	return nil
}

func (c *CaddyDriver) Reload() error {
	// Caddy Admin API applies changes instantaneously without process reload
	return nil
}

// ApplyCustomCert loads a custom non-Let's Encrypt certificate pair into Caddy's TLS app.
func (c *CaddyDriver) ApplyCustomCert(domain, certPath, keyPath string) error {
	payload := map[string]any{
		"@id":         "vxpanel_cert_" + strings.ReplaceAll(domain, ".", "_"),
		"certificate": certPath,
		"key":         keyPath,
		"tags":        []string{domain},
	}
	// Ensure tls.certificates.load_files exists without wiping existing certs/policies.
	checkResp, checkErr := c.Client.Get(c.AdminURL + "/config/apps/tls/certificates/load_files")
	if checkErr != nil || checkResp.StatusCode != http.StatusOK {
		if checkResp != nil {
			checkResp.Body.Close()
		}
		_, _ = c.Client.Post(c.AdminURL+"/config/apps/tls", "application/json", bytes.NewReader([]byte(`{"certificates":{"load_files":[]}}`)))
	} else {
		checkResp.Body.Close()
	}

	body, _ := json.Marshal(payload)
	req, _ := http.NewRequest(http.MethodPost, c.AdminURL+"/config/apps/tls/certificates/load_files", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	res, err := c.Client.Do(req)
	if err != nil {
		return fmt.Errorf("caddy tls load_files failed: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		errBytes, _ := io.ReadAll(res.Body)
		return fmt.Errorf("caddy rejected custom cert (%d): %s", res.StatusCode, string(errBytes))
	}
	return nil
}

func siteRouteID(domain string) string {
	clean := strings.ReplaceAll(domain, ".", "_")
	return "vxpanel_site_" + clean
}

func isLoopbackHostPort(hostPort string) bool {
	h := hostPort
	if parsedHost, _, err := net.SplitHostPort(hostPort); err == nil {
		h = parsedHost
	}
	h = strings.Trim(strings.ToLower(strings.TrimSpace(h)), "[]")
	if h == "localhost" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}
