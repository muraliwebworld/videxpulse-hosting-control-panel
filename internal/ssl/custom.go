package ssl

import (
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

var validCustomCertDomainRe = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`)

type CustomCertRecord struct {
	ID        int    `json:"id"`
	Domain    string `json:"domain"`
	CertPath  string `json:"cert_path"`
	KeyPath   string `json:"key_path"`
	Issuer    string `json:"issuer"`
	NotAfter  string `json:"not_after"`
	CreatedAt string `json:"created_at"`
}

// SaveCustomCert validates a PEM certificate + private key pair, writes them to certDir, and records the domain mapping.
func SaveCustomCert(db *sql.DB, certDir, domain, certPEM, keyPEM string) (CustomCertRecord, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" || strings.TrimSpace(certPEM) == "" || strings.TrimSpace(keyPEM) == "" {
		return CustomCertRecord{}, fmt.Errorf("domain, cert_pem, and key_pem are required")
	}
	if !validCustomCertDomainRe.MatchString(domain) {
		return CustomCertRecord{}, fmt.Errorf("invalid domain %q", domain)
	}

	if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
		return CustomCertRecord{}, fmt.Errorf("invalid certificate/key pair: %w", err)
	}

	block, _ := pem.Decode([]byte(certPEM))
	if block == nil {
		return CustomCertRecord{}, fmt.Errorf("failed to parse PEM certificate")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return CustomCertRecord{}, fmt.Errorf("parse x509 certificate: %w", err)
	}

	if err := os.MkdirAll(certDir, 0700); err != nil {
		return CustomCertRecord{}, fmt.Errorf("create custom cert dir: %w", err)
	}

	safe := strings.NewReplacer("/", "_", "\\", "_", "..", "_", " ", "_").Replace(domain)
	certPath := filepath.Join(certDir, safe+".crt")
	keyPath := filepath.Join(certDir, safe+".key")

	if err := os.WriteFile(certPath, []byte(certPEM), 0644); err != nil {
		return CustomCertRecord{}, fmt.Errorf("write cert file: %w", err)
	}
	if err := os.WriteFile(keyPath, []byte(keyPEM), 0600); err != nil {
		return CustomCertRecord{}, fmt.Errorf("write key file: %w", err)
	}

	issuer := leaf.Issuer.CommonName
	if issuer == "" && len(leaf.Issuer.Organization) > 0 {
		issuer = leaf.Issuer.Organization[0]
	}
	notAfter := leaf.NotAfter.UTC().Format(time.RFC3339)

	_, err = db.Exec(`
		INSERT INTO custom_certs (domain, cert_path, key_path, issuer, not_after)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(domain) DO UPDATE SET
			cert_path = excluded.cert_path,
			key_path = excluded.key_path,
			issuer = excluded.issuer,
			not_after = excluded.not_after
	`, domain, certPath, keyPath, issuer, notAfter)
	if err != nil {
		return CustomCertRecord{}, err
	}

	return CustomCertRecord{
		Domain:   domain,
		CertPath: certPath,
		KeyPath:  keyPath,
		Issuer:   issuer,
		NotAfter: notAfter,
	}, nil
}

func ListCustomCerts(db *sql.DB) ([]CustomCertRecord, error) {
	rows, err := db.Query(`SELECT id, domain, cert_path, key_path, issuer, not_after, created_at FROM custom_certs ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]CustomCertRecord, 0)
	for rows.Next() {
		var c CustomCertRecord
		if err := rows.Scan(&c.ID, &c.Domain, &c.CertPath, &c.KeyPath, &c.Issuer, &c.NotAfter, &c.CreatedAt); err == nil {
			res = append(res, c)
		}
	}
	return res, nil
}

func DeleteCustomCert(db *sql.DB, domain string) error {
	var certPath, keyPath string
	_ = db.QueryRow(`SELECT cert_path, key_path FROM custom_certs WHERE domain = ?`, domain).Scan(&certPath, &keyPath)
	if certPath != "" {
		_ = os.Remove(certPath)
	}
	if keyPath != "" {
		_ = os.Remove(keyPath)
	}
	_, err := db.Exec(`DELETE FROM custom_certs WHERE domain = ?`, domain)
	return err
}
