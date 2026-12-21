package db

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	_ "modernc.org/sqlite"
)

// InitSQLite opens or creates the SQLite database in WAL mode and runs migrations.
func InitSQLite(dbPath string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(dbPath), 0700); err != nil {
		return nil, fmt.Errorf("create db dir: %w", err)
	}

	// Enable WAL mode, foreign keys, and 5s busy timeout via DSN pragmas
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	// SQLite handles concurrent readers well; single writer connection avoids lock contention
	db.SetMaxOpenConns(1)

	if err := migrate(db); err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return db, nil
}

func migrate(db *sql.DB) error {
	schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'admin',
		totp_secret TEXT NOT NULL DEFAULT '',
		totp_enabled BOOLEAN NOT NULL DEFAULT 0,
		token_version INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS login_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT NOT NULL,
		ip TEXT NOT NULL,
		user_agent TEXT DEFAULT '',
		success BOOLEAN NOT NULL DEFAULT 0,
		reason TEXT DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS sites (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT UNIQUE NOT NULL,
		proxy_engine TEXT NOT NULL DEFAULT 'caddy',
		upstream_target TEXT NOT NULL,
		ssl_enabled BOOLEAN NOT NULL DEFAULT 1,
		waf_enabled BOOLEAN NOT NULL DEFAULT 1,
		status TEXT NOT NULL DEFAULT 'active',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS stacks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		template TEXT NOT NULL,
		compose_path TEXT NOT NULL,
		host_port INTEGER NOT NULL DEFAULT 0,
		db_name TEXT NOT NULL DEFAULT '',
		db_user TEXT NOT NULL DEFAULT '',
		domain TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'running',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS ftp_users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		home_dir TEXT NOT NULL,
		stack_name TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'active',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS event_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		event_type TEXT NOT NULL,
		severity TEXT NOT NULL DEFAULT 'info',
		payload_json TEXT NOT NULL,
		dispatched_to_n8n BOOLEAN NOT NULL DEFAULT 0,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS webhooks (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		url TEXT UNIQUE NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		actor TEXT NOT NULL,
		action TEXT NOT NULL,
		target TEXT NOT NULL,
		details TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL
	);

	CREATE TABLE IF NOT EXISTS custom_certs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT UNIQUE NOT NULL,
		cert_path TEXT NOT NULL,
		key_path TEXT NOT NULL,
		issuer TEXT NOT NULL DEFAULT '',
		not_after TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS native_apps (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT UNIQUE NOT NULL,
		runtime TEXT NOT NULL,
		runtime_version TEXT NOT NULL DEFAULT '',
		root_dir TEXT NOT NULL,
		port INTEGER NOT NULL,
		start_cmd TEXT NOT NULL DEFAULT '',
		status TEXT NOT NULL DEFAULT 'running',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS cron_jobs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		schedule TEXT NOT NULL,
		command TEXT NOT NULL,
		run_as TEXT NOT NULL DEFAULT 'root',
		enabled BOOLEAN NOT NULL DEFAULT 1,
		last_run_at TEXT NOT NULL DEFAULT '',
		last_status TEXT NOT NULL DEFAULT '',
		last_output TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS site_rules (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT NOT NULL,
		rule_type TEXT NOT NULL,
		source_path TEXT NOT NULL,
		target_url TEXT NOT NULL,
		enabled BOOLEAN NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS waf_exclusions (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT NOT NULL,
		rule_id INTEGER NOT NULL,
		path_prefix TEXT NOT NULL DEFAULT '',
		reason TEXT NOT NULL DEFAULT '',
		enabled BOOLEAN NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS waf_events (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		domain TEXT NOT NULL DEFAULT '',
		client_ip TEXT NOT NULL DEFAULT '',
		method TEXT NOT NULL DEFAULT '',
		uri TEXT NOT NULL DEFAULT '',
		rule_id INTEGER NOT NULL DEFAULT 0,
		message TEXT NOT NULL DEFAULT '',
		severity TEXT NOT NULL DEFAULT 'WARNING',
		action TEXT NOT NULL DEFAULT 'detected',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE INDEX IF NOT EXISTS idx_waf_events_created ON waf_events(created_at DESC);
	CREATE INDEX IF NOT EXISTS idx_waf_events_domain ON waf_events(domain, created_at DESC);

	CREATE TABLE IF NOT EXISTS mail_accounts (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		email TEXT UNIQUE NOT NULL,
		domain TEXT NOT NULL,
		local_part TEXT NOT NULL,
		password_hash TEXT NOT NULL,
		quota_mb INTEGER NOT NULL DEFAULT 1024,
		status TEXT NOT NULL DEFAULT 'active',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);
	`
	_, err := db.Exec(schema)
	if err != nil {
		return err
	}
	// Safe idempotent column migrations for existing databases
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN totp_secret TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN totp_enabled BOOLEAN NOT NULL DEFAULT 0`)
	_, _ = db.Exec(`ALTER TABLE users ADD COLUMN token_version INTEGER NOT NULL DEFAULT 1`)
	_, _ = db.Exec(`ALTER TABLE stacks ADD COLUMN host_port INTEGER NOT NULL DEFAULT 0`)
	_, _ = db.Exec(`ALTER TABLE stacks ADD COLUMN db_name TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE stacks ADD COLUMN db_user TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE stacks ADD COLUMN domain TEXT NOT NULL DEFAULT ''`)
	_, _ = db.Exec(`ALTER TABLE sites ADD COLUMN site_settings TEXT NOT NULL DEFAULT '{}'`)
	_, _ = db.Exec(`ALTER TABLE sites ADD COLUMN waf_mode TEXT NOT NULL DEFAULT 'detect'`)
	_, _ = db.Exec(`ALTER TABLE sites ADD COLUMN waf_paranoia INTEGER NOT NULL DEFAULT 1`)
	_, _ = db.Exec(`ALTER TABLE sites ADD COLUMN waf_ruleset TEXT NOT NULL DEFAULT 'owasp-crs'`)
	_, _ = db.Exec(`ALTER TABLE sites ADD COLUMN waf_profile TEXT NOT NULL DEFAULT 'generic'`)
	_, _ = db.Exec(`ALTER TABLE native_apps ADD COLUMN runtime_version TEXT NOT NULL DEFAULT ''`)
	return nil
}

// RecordAudit writes an administrative action to the audit_logs table.
func RecordAudit(db *sql.DB, actor, action, target, details string) {
	if db == nil {
		return
	}
	_, _ = db.Exec(
		`INSERT INTO audit_logs (actor, action, target, details) VALUES (?, ?, ?, ?)`,
		actor, action, target, details,
	)
}
