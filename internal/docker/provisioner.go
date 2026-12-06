package docker

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/template"
)

type StackTemplate string

const (
	TemplateN8NQueue  StackTemplate = "n8n-queue"
	TemplateOllama    StackTemplate = "ollama"
	TemplateQdrant    StackTemplate = "qdrant"
	TemplateWordPress StackTemplate = "wordpress"
)

type DeployRequest struct {
	Name          string            `json:"name"`
	Template      StackTemplate     `json:"template"`
	Domain        string            `json:"domain"`
	HostPort      int               `json:"host_port"`      // For WordPress
	WorkerCount   int               `json:"worker_count"`   // For n8n-queue
	WorkerConc    int               `json:"worker_conc"`    // N8N_WORKER_CONCURRENCY
	OllamaThreads int               `json:"ollama_threads"` // OLLAMA_NUM_THREADS
	ExtraEnv      map[string]string `json:"extra_env"`
}

type StackRecord struct {
	ID          int    `json:"id"`
	Name        string `json:"name"`
	Template    string `json:"template"`
	ComposePath string `json:"compose_path"`
	Status      string `json:"status"`
	CreatedAt   string `json:"created_at"`
}

type Provisioner struct {
	BaseDir string
	DB      *sql.DB
}

func NewProvisioner(baseDir string, db *sql.DB) *Provisioner {
	_ = os.MkdirAll(baseDir, 0700)
	return &Provisioner{BaseDir: baseDir, DB: db}
}

func (p *Provisioner) Deploy(req DeployRequest) (string, error) {
	if req.Name == "" || req.Template == "" {
		return "", fmt.Errorf("stack name and template are required")
	}
	if req.WorkerCount <= 0 {
		req.WorkerCount = 2
	}
	if req.WorkerConc <= 0 {
		req.WorkerConc = 10
	}
	if req.HostPort <= 0 {
		req.HostPort = 8081
	}

	stackDir := filepath.Join(p.BaseDir, sanitizeName(req.Name))
	if err := os.MkdirAll(stackDir, 0700); err != nil {
		return "", fmt.Errorf("create stack dir: %w", err)
	}

	composePath := filepath.Join(stackDir, "docker-compose.yml")
	tmplStr, err := getComposeTemplate(req.Template)
	if err != nil {
		return "", err
	}

	data := map[string]any{
		"Name":          sanitizeName(req.Name),
		"Domain":        req.Domain,
		"HostPort":      req.HostPort,
		"EncryptionKey": randomHex(24),
		"DBPassword":    randomHex(16),
		"WorkerCount":   req.WorkerCount,
		"WorkerConc":    req.WorkerConc,
		"OllamaThreads": req.OllamaThreads,
	}

	tmpl, err := template.New("compose").Parse(tmplStr)
	if err != nil {
		return "", fmt.Errorf("parse compose template: %w", err)
	}

	var rendered bytes.Buffer
	if err := tmpl.Execute(&rendered, data); err != nil {
		return "", fmt.Errorf("render compose template: %w", err)
	}

	// Preserve existing compose secrets if redeploying
	if _, err := os.Stat(composePath); os.IsNotExist(err) {
		if err := os.WriteFile(composePath, rendered.Bytes(), 0600); err != nil {
			return "", fmt.Errorf("write docker-compose.yml: %w", err)
		}
	}

	cmd := exec.Command("docker", "compose", "-f", composePath, "up", "-d", "--remove-orphans")
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("docker compose up failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	_, err = p.DB.Exec(`
		INSERT INTO stacks (name, template, compose_path, status)
		VALUES (?, ?, ?, 'running')
		ON CONFLICT(name) DO UPDATE SET status = 'running', compose_path = excluded.compose_path
	`, req.Name, string(req.Template), composePath)

	return composePath, err
}

func (p *Provisioner) ControlStack(name, action string) error {
	composePath := filepath.Join(p.BaseDir, sanitizeName(name), "docker-compose.yml")
	if _, err := os.Stat(composePath); err != nil {
		return fmt.Errorf("stack not found: %s", name)
	}

	var args []string
	newStatus := "running"
	switch action {
	case "start", "restart", "pull":
		args = []string{"compose", "-f", composePath, action}
	case "stop":
		args = []string{"compose", "-f", composePath, "stop"}
		newStatus = "stopped"
	case "down":
		args = []string{"compose", "-f", composePath, "down"}
		newStatus = "stopped"
	default:
		return fmt.Errorf("unsupported stack action: %s", action)
	}

	cmd := exec.Command("docker", args...)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("docker compose %s failed: %w (%s)", action, err, strings.TrimSpace(string(out)))
	}

	_, _ = p.DB.Exec(`UPDATE stacks SET status = ? WHERE name = ?`, newStatus, name)
	return nil
}

func (p *Provisioner) ListStacks() ([]StackRecord, error) {
	rows, err := p.DB.Query(`SELECT id, name, template, compose_path, status, created_at FROM stacks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stacks []StackRecord
	for rows.Next() {
		var s StackRecord
		if err := rows.Scan(&s.ID, &s.Name, &s.Template, &s.ComposePath, &s.Status, &s.CreatedAt); err == nil {
			stacks = append(stacks, s)
		}
	}
	return stacks, nil
}

func getComposeTemplate(t StackTemplate) (string, error) {
	switch t {
	case TemplateN8NQueue:
		return n8nQueueComposeTemplate, nil
	case TemplateOllama:
		return ollamaComposeTemplate, nil
	case TemplateQdrant:
		return qdrantComposeTemplate, nil
	case TemplateWordPress:
		return wordPressComposeTemplate, nil
	default:
		return "", fmt.Errorf("unknown stack template: %s", t)
	}
}

const n8nQueueComposeTemplate = `# Managed by VXPanel - n8n Production Queue Mode Stack
services:
  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: n8n
      POSTGRES_PASSWORD: {{ .DBPassword }}
      POSTGRES_DB: n8n
    volumes:
      - ./pg_data:/var/lib/postgresql/data
    networks:
      - vxpanel_net
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U n8n"]
      interval: 5s
      timeout: 5s
      retries: 10

  redis:
    image: redis:7-alpine
    restart: unless-stopped
    command: redis-server --appendonly yes --maxmemory 512mb --maxmemory-policy noeviction
    volumes:
      - ./redis_data:/data
    networks:
      - vxpanel_net
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  n8n-main:
    image: n8nio/n8n:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:5678:5678"
    environment: &n8n_env
      DB_TYPE: postgresdb
      DB_POSTGRESDB_HOST: postgres
      DB_POSTGRESDB_PORT: 5432
      DB_POSTGRESDB_DATABASE: n8n
      DB_POSTGRESDB_USER: n8n
      DB_POSTGRESDB_PASSWORD: {{ .DBPassword }}
      EXECUTIONS_MODE: queue
      QUEUE_BULL_REDIS_HOST: redis
      QUEUE_BULL_REDIS_PORT: 6379
      N8N_ENCRYPTION_KEY: {{ .EncryptionKey }}
      WEBHOOK_URL: https://{{ .Domain }}/
      N8N_HOST: {{ .Domain }}
      N8N_PROTOCOL: https
      EXECUTIONS_DATA_PRUNE: "true"
      EXECUTIONS_DATA_MAX_AGE: "168"
      N8N_RUNNERS_ENABLED: "true"
      OFFLOAD_MANUAL_EXECUTIONS_TO_WORKERS: "true"
    volumes:
      - ./n8n_data:/home/node/.n8n
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy
    networks:
      - vxpanel_net

  n8n-worker:
    image: n8nio/n8n:latest
    restart: unless-stopped
    command: worker --concurrency={{ .WorkerConc }}
    deploy:
      replicas: {{ .WorkerCount }}
    environment: *n8n_env
    volumes:
      - ./n8n_data:/home/node/.n8n
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy
    networks:
      - vxpanel_net

networks:
  vxpanel_net:
    external: true
`

const ollamaComposeTemplate = `# Managed by VXPanel - Local Ollama Inference Engine
services:
  ollama:
    image: ollama/ollama:latest
    container_name: vxpanel_ollama
    restart: unless-stopped
    ports:
      - "127.0.0.1:11434:11434"
    environment:
      OLLAMA_HOST: 0.0.0.0:11434
      OLLAMA_KEEP_ALIVE: 15m
      {{- if gt .OllamaThreads 0 }}
      OLLAMA_NUM_THREADS: "{{ .OllamaThreads }}"
      {{- end }}
    volumes:
      - ./ollama_models:/root/.ollama
    networks:
      - vxpanel_net

networks:
  vxpanel_net:
    external: true
`

const qdrantComposeTemplate = `# Managed by VXPanel - Qdrant Vector Database
services:
  qdrant:
    image: qdrant/qdrant:latest
    container_name: vxpanel_qdrant
    restart: unless-stopped
    ports:
      - "127.0.0.1:6333:6333"
      - "127.0.0.1:6334:6334"
    volumes:
      - ./qdrant_storage:/qdrant/storage
    networks:
      - vxpanel_net

networks:
  vxpanel_net:
    external: true
`

const wordPressComposeTemplate = `# Managed by VXPanel - High-Performance WordPress + Redis Object Cache
services:
  db:
    image: mariadb:11.4
    restart: unless-stopped
    command: --character-set-server=utf8mb4 --collation-server=utf8mb4_unicode_ci
    environment:
      MARIADB_ROOT_PASSWORD: {{ .DBPassword }}_root
      MARIADB_DATABASE: wp_{{ .Name }}
      MARIADB_USER: wp_{{ .Name }}
      MARIADB_PASSWORD: {{ .DBPassword }}
    volumes:
      - ./db_data:/var/lib/mysql
    networks:
      - vxpanel_net
    healthcheck:
      test: ["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]
      interval: 5s
      timeout: 5s
      retries: 10

  redis:
    image: redis:7-alpine
    restart: unless-stopped
    # Ephemeral object cache configuration: 256MB cap + LRU eviction (no disk persistence)
    command: redis-server --maxmemory 256mb --maxmemory-policy allkeys-lru --save ""
    networks:
      - vxpanel_net
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  wordpress:
    image: wordpress:6-php8.3-apache
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{ .HostPort }}:80"
    environment:
      WORDPRESS_DB_HOST: db:3306
      WORDPRESS_DB_NAME: wp_{{ .Name }}
      WORDPRESS_DB_USER: wp_{{ .Name }}
      WORDPRESS_DB_PASSWORD: {{ .DBPassword }}
      WORDPRESS_CONFIG_EXTRA: |
        define('WP_REDIS_HOST', '{{ .Name }}-redis-1');
        define('WP_REDIS_PORT', 6379);
        define('WP_CACHE_KEY_SALT', '{{ .Domain }}:');
        define('WP_REDIS_MAXTTL', 86400);
        define('DISALLOW_FILE_EDIT', true);
    volumes:
      - ./wp_content:/var/www/html/wp-content
    depends_on:
      db:
        condition: service_healthy
      redis:
        condition: service_healthy
    networks:
      - vxpanel_net

networks:
  vxpanel_net:
    external: true
`

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func sanitizeName(name string) string {
	r := strings.NewReplacer(" ", "-", "/", "-", "..", "-")
	return strings.ToLower(strings.TrimSpace(r.Replace(name)))
}
