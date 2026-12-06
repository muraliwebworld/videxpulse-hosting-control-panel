package ssl

import (
	"context"
	"crypto/tls"
	"database/sql"
	"fmt"
	"log"
	"net"
	"time"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
)

type CertStatus struct {
	Domain    string    `json:"domain"`
	Valid     bool      `json:"valid"`
	Issuer    string    `json:"issuer"`
	NotBefore time.Time `json:"not_before"`
	NotAfter  time.Time `json:"not_after"`
	DaysLeft  int       `json:"days_left"`
	Error     string    `json:"error,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

type Monitor struct {
	DB            *sql.DB
	EventBus      *events.Bus
	WarnThreshold int // Days left before firing warning event (default: 14)
}

func NewMonitor(db *sql.DB, bus *events.Bus) *Monitor {
	return &Monitor{
		DB:            db,
		EventBus:      bus,
		WarnThreshold: 14,
	}
}

// StartBackgroundLoop checks all active SSL domains every 6 hours.
func (m *Monitor) StartBackgroundLoop(ctx context.Context) {
	// Run an initial check 30 seconds after startup
	select {
	case <-ctx.Done():
		return
	case <-time.After(30 * time.Second):
		_, _ = m.CheckAll(ctx)
	}

	ticker := time.NewTicker(6 * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := m.CheckAll(ctx); err != nil {
				log.Printf("[SSLMonitor] CheckAll error: %v", err)
			}
		}
	}
}

// CheckAll inspects every SSL-enabled domain in SQLite and emits Event Bus alerts when needed.
func (m *Monitor) CheckAll(ctx context.Context) ([]CertStatus, error) {
	rows, err := m.DB.QueryContext(ctx, `SELECT domain FROM sites WHERE ssl_enabled = 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var domains []string
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err == nil {
			domains = append(domains, d)
		}
	}

	var results []CertStatus
	for _, domain := range domains {
		st := ProbeDomain(domain)
		results = append(results, st)

		if !st.Valid {
			m.emit(events.SeverityCritical, "ssl.probe_failed", map[string]any{
				"domain": domain,
				"error":  st.Error,
			})
		} else if st.DaysLeft <= m.WarnThreshold {
			sev := events.SeverityWarning
			if st.DaysLeft <= 3 {
				sev = events.SeverityCritical
			}
			m.emit(sev, "ssl.expiring_soon", map[string]any{
				"domain":    domain,
				"days_left": st.DaysLeft,
				"not_after": st.NotAfter.Format(time.RFC3339),
				"issuer":    st.Issuer,
			})
		}
	}

	return results, nil
}

// ProbeDomain performs a strict TLS 1.2+ handshake verifying chain validity and hostname SANs.
func ProbeDomain(domain string) CertStatus {
	now := time.Now().UTC()
	dialer := &net.Dialer{Timeout: 10 * time.Second}

	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(domain, "443"), &tls.Config{
		ServerName: domain,
		MinVersion: tls.VersionTLS12,
	})
	if err != nil {
		return CertStatus{
			Domain:    domain,
			Valid:     false,
			Error:     err.Error(),
			CheckedAt: now,
		}
	}
	defer conn.Close()

	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return CertStatus{
			Domain:    domain,
			Valid:     false,
			Error:     "no peer certificates presented",
			CheckedAt: now,
		}
	}

	leaf := certs[0]
	daysLeft := int(time.Until(leaf.NotAfter).Hours() / 24)

	return CertStatus{
		Domain:    domain,
		Valid:     now.Before(leaf.NotAfter) && now.After(leaf.NotBefore),
		Issuer:    leaf.Issuer.CommonName,
		NotBefore: leaf.NotBefore.UTC(),
		NotAfter:  leaf.NotAfter.UTC(),
		DaysLeft:  daysLeft,
		CheckedAt: now,
	}
}

func (m *Monitor) emit(sev events.Severity, eventType string, data map[string]any) {
	if m.EventBus != nil {
		m.EventBus.Publish(events.Event{
			Type:     eventType,
			Severity: sev,
			Source:   "ssl-monitor",
			Data:     data,
		})
	}
}

var _ = fmt.Sprintf
