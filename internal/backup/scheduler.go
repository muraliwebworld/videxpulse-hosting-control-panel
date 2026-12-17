package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	vxcrypto "github.com/muraliwebworld/vxpanel-web-panel/internal/crypto"
	"github.com/muraliwebworld/vxpanel-web-panel/internal/events"
)

type S3Config struct {
	Endpoint         string `json:"endpoint"`          // e.g. "https://s3.us-west-004.backblazeb2.com"
	Region           string `json:"region"`            // e.g. "us-west-004" or "auto"
	Bucket           string `json:"bucket"`
	AccessKeyID      string `json:"access_key_id"`
	SecretAccessKey  string `json:"secret_access_key"`
	EncryptionSecret string `json:"encryption_secret"` // AES-256 passphrase
	IntervalHours    int    `json:"interval_hours"`    // e.g. 24
	Enabled          bool   `json:"enabled"`
}

type Scheduler struct {
	DB       *sql.DB
	EventBus *events.Bus
	WorkDir  string
	Targets  []string
	SealKey  []byte
}

func NewScheduler(db *sql.DB, bus *events.Bus, workDir string) *Scheduler {
	_ = os.MkdirAll(workDir, 0700)
	return &Scheduler{
		DB:       db,
		EventBus: bus,
		WorkDir:  workDir,
		Targets: []string{
			"/etc/vxpanel",
			"/var/lib/vxpanel/stacks",
			"/var/www",
		},
	}
}

// SaveConfig persists backup settings in SQLite settings table with sensitive secrets sealed at rest.
func (s *Scheduler) SaveConfig(cfg S3Config) error {
	if cfg.SecretAccessKey == "" || cfg.EncryptionSecret == "" {
		if existing, err := s.LoadConfig(); err == nil {
			if cfg.SecretAccessKey == "" {
				cfg.SecretAccessKey = existing.SecretAccessKey
			}
			if cfg.EncryptionSecret == "" {
				cfg.EncryptionSecret = existing.EncryptionSecret
			}
		}
	}
	if len(s.SealKey) == 32 {
		if v, err := vxcrypto.Seal(s.SealKey, cfg.SecretAccessKey); err == nil {
			cfg.SecretAccessKey = v
		}
		if v, err := vxcrypto.Seal(s.SealKey, cfg.EncryptionSecret); err == nil {
			cfg.EncryptionSecret = v
		}
	}
	raw, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	_, err = s.DB.Exec(
		`INSERT INTO settings (key, value) VALUES ('backup_s3_config', ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
		string(raw),
	)
	return err
}

// LoadConfig retrieves persisted backup settings from SQLite and unseals sensitive secrets.
func (s *Scheduler) LoadConfig() (S3Config, error) {
	var raw string
	err := s.DB.QueryRow(`SELECT value FROM settings WHERE key = 'backup_s3_config'`).Scan(&raw)
	if err != nil {
		return S3Config{}, err
	}
	var cfg S3Config
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return S3Config{}, err
	}
	if len(s.SealKey) == 32 {
		if v, err := vxcrypto.Open(s.SealKey, cfg.SecretAccessKey); err == nil {
			cfg.SecretAccessKey = v
		}
		if v, err := vxcrypto.Open(s.SealKey, cfg.EncryptionSecret); err == nil {
			cfg.EncryptionSecret = v
		}
	}
	return cfg, nil
}

// StartCron runs the automated background backup loop on the configured interval.
func (s *Scheduler) StartCron(ctx context.Context, cfg S3Config) {
	if cfg.IntervalHours <= 0 {
		cfg.IntervalHours = 24
	}
	ticker := time.NewTicker(time.Duration(cfg.IntervalHours) * time.Hour)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if _, err := s.RunNow(ctx, cfg); err != nil {
				log.Printf("[Backup] Scheduled backup failed: %v", err)
			}
		}
	}
}

// RunNow creates an encrypted archive of VXPanel state + sites and uploads it to S3/Backblaze.
func (s *Scheduler) RunNow(ctx context.Context, cfg S3Config) (string, error) {
	if cfg.Bucket == "" || cfg.AccessKeyID == "" || cfg.EncryptionSecret == "" {
		return "", fmt.Errorf("bucket, access_key_id, and encryption_secret are required")
	}

	hostname, _ := os.Hostname()
	stamp := time.Now().UTC().Format("20060102-150405")
	archiveName := fmt.Sprintf("vxpanel-%s-%s.tar.gz.enc", hostname, stamp)
	rawTarPath := filepath.Join(s.WorkDir, fmt.Sprintf("tmp-%s.tar.gz", stamp))
	encPath := filepath.Join(s.WorkDir, archiveName)

	defer os.Remove(rawTarPath)
	defer os.Remove(encPath)

	// 1. Create consistent SQLite snapshot before archiving
	dbSnapPath := filepath.Join(s.WorkDir, fmt.Sprintf("vxpanel-%s.db", stamp))
	defer os.Remove(dbSnapPath)
	_, _ = s.DB.Exec(fmt.Sprintf("VACUUM INTO '%s'", dbSnapPath))

	pathsToArchive := append([]string{dbSnapPath}, s.Targets...)
	if err := createTarGz(rawTarPath, pathsToArchive); err != nil {
		s.emitBackupEvent(events.SeverityCritical, "backup.failed", map[string]any{"error": err.Error()})
		return "", fmt.Errorf("create archive: %w", err)
	}

	// 2. Encrypt archive locally using AES-256-GCM
	if err := encryptFileAES256(rawTarPath, encPath, cfg.EncryptionSecret); err != nil {
		s.emitBackupEvent(events.SeverityCritical, "backup.failed", map[string]any{"error": err.Error()})
		return "", fmt.Errorf("encrypt archive: %w", err)
	}

	// 3. Upload to S3 / Backblaze B2
	objectKey := fmt.Sprintf("backups/%s/%s", hostname, archiveName)
	if err := uploadToS3(ctx, cfg, encPath, objectKey); err != nil {
		s.emitBackupEvent(events.SeverityCritical, "backup.failed", map[string]any{"error": err.Error()})
		return "", fmt.Errorf("s3 upload: %w", err)
	}

	info, _ := os.Stat(encPath)
	var sizeBytes int64
	if info != nil {
		sizeBytes = info.Size()
	}

	s.emitBackupEvent(events.SeverityInfo, "backup.completed", map[string]any{
		"object_key": objectKey,
		"bucket":     cfg.Bucket,
		"size_bytes": sizeBytes,
	})

	return objectKey, nil
}

// DecryptFileAES256 decrypts a .tar.gz.enc archive created by VXPanel.
func DecryptFileAES256(srcPath, dstPath, passphrase string) error {
	ciphertext, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}

	key := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}

	nonceSize := gcm.NonceSize()
	if len(ciphertext) < nonceSize {
		return fmt.Errorf("ciphertext too short")
	}

	nonce, encData := ciphertext[:nonceSize], ciphertext[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, encData, nil)
	if err != nil {
		return fmt.Errorf("decryption failed (wrong passphrase or corrupted archive): %w", err)
	}

	return os.WriteFile(dstPath, plaintext, 0600)
}

func (s *Scheduler) emitBackupEvent(sev events.Severity, eventType string, data map[string]any) {
	if s.EventBus != nil {
		s.EventBus.Publish(events.Event{
			Type:     eventType,
			Severity: sev,
			Source:   "backup-scheduler",
			Data:     data,
		})
	}
}

func createTarGz(destPath string, sources []string) error {
	outFile, err := os.Create(destPath)
	if err != nil {
		return err
	}
	defer outFile.Close()

	gw := gzip.NewWriter(outFile)
	defer gw.Close()

	tw := tar.NewWriter(gw)
	defer tw.Close()

	for _, src := range sources {
		if _, err := os.Stat(src); os.IsNotExist(err) {
			continue
		}
		err := filepath.Walk(src, func(file string, fi os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			// Skip transient sockets, large node_modules caches, and initial credential files
			base := filepath.Base(file)
			if fi.Mode()&os.ModeSocket != 0 || strings.Contains(file, "node_modules") ||
				base == "initial-credentials.txt" || base == ".initial_admin_password" {
				return nil
			}
			header, err := tar.FileInfoHeader(fi, fi.Name())
			if err != nil {
				return err
			}
			header.Name = strings.TrimPrefix(file, "/")
			if err := tw.WriteHeader(header); err != nil {
				return err
			}
			if !fi.Mode().IsRegular() {
				return nil
			}
			f, err := os.Open(file)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.Copy(tw, f)
			return err
		})
		if err != nil {
			return err
		}
	}
	return nil
}

func encryptFileAES256(srcPath, dstPath, passphrase string) error {
	plaintext, err := os.ReadFile(srcPath)
	if err != nil {
		return err
	}

	key := sha256.Sum256([]byte(passphrase))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}

	ciphertext := gcm.Seal(nonce, nonce, plaintext, nil)
	return os.WriteFile(dstPath, ciphertext, 0600)
}

func uploadToS3(ctx context.Context, cfg S3Config, filePath, objectKey string) error {
	region := cfg.Region
	if region == "" {
		region = "us-east-1"
	}

	awsCfg, err := config.LoadDefaultConfig(ctx,
		config.WithRegion(region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, "")),
	)
	if err != nil {
		return err
	}

	client := s3.NewFromConfig(awsCfg, func(o *s3.Options) {
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(cfg.Endpoint)
			o.UsePathStyle = true
		}
	})

	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	_, err = client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:      aws.String(cfg.Bucket),
		Key:         aws.String(objectKey),
		Body:        f,
		ContentType: aws.String("application/octet-stream"),
	})
	return err
}
