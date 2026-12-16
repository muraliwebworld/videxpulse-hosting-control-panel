package events

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

type Severity string

const (
	SeverityInfo     Severity = "info"
	SeverityWarning  Severity = "warning"
	SeverityCritical Severity = "critical"
)

type Event struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`     // e.g., "proxy.502.spike", "server.cpu.high"
	Severity  Severity       `json:"severity"` // info, warning, critical
	Source    string         `json:"source"`   // e.g., "caddy", "nginx", "crowdsec"
	Timestamp time.Time      `json:"timestamp"`
	Data      map[string]any `json:"data"`
}

type WebhookRecord struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
}

type EventLogRecord struct {
	ID              int    `json:"id"`
	EventType       string `json:"event_type"`
	Severity        string `json:"severity"`
	PayloadJSON     string `json:"payload_json"`
	DispatchedToN8N bool   `json:"dispatched_to_n8n"`
	CreatedAt       string `json:"created_at"`
}

type Bus struct {
	DB          *sql.DB
	SecretKey   string
	HTTPClient  *http.Client
	mu          sync.RWMutex
	webhooks    []string
	subscribers []chan Event
}

func NewBus(db *sql.DB, secretKey string) *Bus {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	b := &Bus{
		DB:        db,
		SecretKey: secretKey,
		HTTPClient: &http.Client{
			Timeout: 8 * time.Second,
			Transport: &http.Transport{
				DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
					host, port, err := net.SplitHostPort(addr)
					if err != nil {
						return nil, err
					}
					ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
					if err != nil || len(ips) == 0 {
						return nil, fmt.Errorf("webhook DNS lookup failed")
					}
					for _, ipAddr := range ips {
						if isBlockedWebhookIP(ipAddr.IP) {
							return nil, fmt.Errorf("webhook resolved to blocked non-public IP")
						}
					}
					return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].IP.String(), port))
				},
			},
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	b.loadWebhooksFromDB()
	return b
}

func (b *Bus) loadWebhooksFromDB() {
	if b.DB == nil {
		return
	}
	rows, err := b.DB.Query(`SELECT url FROM webhooks WHERE enabled = 1`)
	if err != nil {
		return
	}
	defer rows.Close()

	b.mu.Lock()
	defer b.mu.Unlock()
	b.webhooks = nil
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err == nil {
			b.webhooks = append(b.webhooks, u)
		}
	}
}

func isBlockedWebhookIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified()
}

// ValidateWebhookURL blocks loopback, RFC1918 private, and cloud metadata endpoints (SSRF protection).
func ValidateWebhookURL(rawURL string) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" {
		return fmt.Errorf("webhook url must be a valid http(s) URL")
	}
	host := strings.ToLower(u.Hostname())
	if host == "localhost" || host == "metadata.google.internal" || host == "169.254.169.254" {
		return fmt.Errorf("loopback and metadata endpoints are blocked")
	}
	if ip := net.ParseIP(host); ip != nil {
		if isBlockedWebhookIP(ip) {
			return fmt.Errorf("webhook host must be a public IP address")
		}
		return nil
	}
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if isBlockedWebhookIP(ip) {
				return fmt.Errorf("webhook host resolves to a blocked private/loopback address")
			}
		}
	}
	return nil
}

func (b *Bus) RegisterWebhook(name, rawURL string) error {
	if err := ValidateWebhookURL(rawURL); err != nil {
		return err
	}
	if b.DB != nil {
		if name == "" {
			name = "n8n-webhook"
		}
		_, err := b.DB.Exec(
			`INSERT INTO webhooks (name, url, enabled) VALUES (?, ?, 1) ON CONFLICT(url) DO UPDATE SET name = excluded.name, enabled = 1`,
			name, rawURL,
		)
		if err != nil {
			return err
		}
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	for _, existing := range b.webhooks {
		if existing == rawURL {
			return nil
		}
	}
	b.webhooks = append(b.webhooks, rawURL)
	return nil
}

func (b *Bus) RemoveWebhook(id int) error {
	if b.DB != nil {
		if _, err := b.DB.Exec(`DELETE FROM webhooks WHERE id = ?`, id); err != nil {
			return err
		}
	}
	b.loadWebhooksFromDB()
	return nil
}

func (b *Bus) ListWebhooks() ([]WebhookRecord, error) {
	if b.DB == nil {
		return nil, nil
	}
	rows, err := b.DB.Query(`SELECT id, name, url, enabled, created_at FROM webhooks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var res []WebhookRecord
	for rows.Next() {
		var w WebhookRecord
		if err := rows.Scan(&w.ID, &w.Name, &w.URL, &w.Enabled, &w.CreatedAt); err == nil {
			res = append(res, w)
		}
	}
	return res, nil
}

func (b *Bus) ListRecentEvents(limit int) ([]EventLogRecord, error) {
	if b.DB == nil {
		return nil, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := b.DB.Query(
		`SELECT id, event_type, severity, payload_json, dispatched_to_n8n, created_at FROM event_logs ORDER BY id DESC LIMIT ?`,
		limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var res []EventLogRecord
	for rows.Next() {
		var e EventLogRecord
		if err := rows.Scan(&e.ID, &e.EventType, &e.Severity, &e.PayloadJSON, &e.DispatchedToN8N, &e.CreatedAt); err == nil {
			res = append(res, e)
		}
	}
	return res, nil
}

func (b *Bus) Subscribe() chan Event {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan Event, 32)
	b.subscribers = append(b.subscribers, ch)
	return ch
}

func (b *Bus) Unsubscribe(ch chan Event) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i, sub := range b.subscribers {
		if sub == ch {
			b.subscribers = append(b.subscribers[:i], b.subscribers[i+1:]...)
			close(ch)
			return
		}
	}
}

// Publish records the event in SQLite, broadcasts to UI SSE listeners, and dispatches to n8n.
func (b *Bus) Publish(evt Event) {
	if evt.Timestamp.IsZero() {
		evt.Timestamp = time.Now().UTC()
	}
	if evt.ID == "" {
		evt.ID = fmt.Sprintf("evt_%d", evt.Timestamp.UnixNano())
	}

	payloadBytes, _ := json.Marshal(evt)

	// 1. Persist to SQLite
	var rowID int64
	if b.DB != nil {
		res, err := b.DB.Exec(`
			INSERT INTO event_logs (event_type, severity, payload_json, dispatched_to_n8n)
			VALUES (?, ?, ?, 0)
		`, evt.Type, string(evt.Severity), string(payloadBytes))
		if err == nil {
			rowID, _ = res.LastInsertId()
		}
	}

	// 2. Broadcast to live UI SSE channels
	b.mu.RLock()
	for _, ch := range b.subscribers {
		select {
		case ch <- evt:
		default:
		}
	}
	targets := append([]string(nil), b.webhooks...)
	b.mu.RUnlock()

	// 3. Dispatch asynchronously to registered n8n webhooks
	if len(targets) > 0 {
		go b.dispatchWebhooks(rowID, payloadBytes, targets)
	}
}

func (b *Bus) dispatchWebhooks(rowID int64, payload []byte, urls []string) {
	mac := hmac.New(sha256.New, []byte(b.SecretKey))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))

	allSucceeded := true
	for _, target := range urls {
		req, err := http.NewRequest(http.MethodPost, target, bytes.NewReader(payload))
		if err != nil {
			allSucceeded = false
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-VXPanel-Signature", sig)

		resp, err := b.HTTPClient.Do(req)
		if err != nil {
			log.Printf("[EventBus] webhook dispatch failed (%s): %v", target, err)
			allSucceeded = false
			continue
		}
		_ = resp.Body.Close()
		if resp.StatusCode >= 300 {
			allSucceeded = false
		}
	}

	if allSucceeded && rowID > 0 && b.DB != nil {
		_, _ = b.DB.Exec(`UPDATE event_logs SET dispatched_to_n8n = 1 WHERE id = ?`, rowID)
	}
}
