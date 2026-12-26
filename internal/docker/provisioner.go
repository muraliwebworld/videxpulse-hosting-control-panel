package docker

import (
	"bytes"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"text/template"
	"time"

	"gopkg.in/yaml.v3"
)

type StackTemplate string

const (
	TemplateN8NLite   StackTemplate = "n8n-lite"
	TemplateN8NQueue  StackTemplate = "n8n-queue"
	TemplateOllama    StackTemplate = "ollama"
	TemplateQdrant    StackTemplate = "qdrant"
	TemplateWordPress  StackTemplate = "wordpress"
	TemplatePhpMyAdmin StackTemplate = "phpmyadmin"
	TemplateMariaDB    StackTemplate = "mariadb"
	TemplateCustom     StackTemplate = "custom"
)

type DeployRequest struct {
	Name          string            `json:"name"`
	Template      StackTemplate     `json:"template"`
	Domain        string            `json:"domain"`
	HostPort      int               `json:"host_port"`      // For WordPress & custom image
	ContainerPort int               `json:"container_port"` // For custom image
	Image         string            `json:"image"`          // For custom image
	CustomCompose string            `json:"custom_compose"` // Raw docker-compose.yml
	GitURL        string            `json:"git_url"`        // Optional GitHub/Git repository URL
	GitBranch     string            `json:"git_branch"`     // Optional branch name
	ComposeFile   string            `json:"compose_file"`   // Optional compose file path in repo
	DBName        string            `json:"db_name"`        // Optional custom DB name
	DBUser        string            `json:"db_user"`        // Optional custom DB user
	DBPassword    string            `json:"db_password"`    // Optional custom DB password
	SharedDB      bool              `json:"shared_db"`      // Use shared vxpanel_mariadb + vxpanel_redis for WordPress (Low RAM)
	WorkerCount   int               `json:"worker_count"`   // For n8n-queue
	WorkerConc    int               `json:"worker_conc"`    // N8N_WORKER_CONCURRENCY
	OllamaThreads int               `json:"ollama_threads"` // OLLAMA_NUM_THREADS
	ExtraEnv      map[string]string `json:"extra_env"`
}

type StackRecord struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Template     string `json:"template"`
	ComposePath  string `json:"compose_path"`
	DataDir      string `json:"data_dir"`
	HostPort     int    `json:"host_port"`
	DBName       string `json:"db_name"`
	DBUser       string `json:"db_user"`
	Domain       string `json:"domain"`
	MappedDomain string `json:"mapped_domain"`
	Status       string `json:"status"`
	CreatedAt    string `json:"created_at"`
}

type DeployJob struct {
	Name        string `json:"name"`
	Template    string `json:"template"`
	Status      string `json:"status"` // "deploying", "running", "failed"
	Message     string `json:"message"`
	ComposePath string `json:"compose_path"`
	StartedAt   string `json:"started_at"`
	FinishedAt  string `json:"finished_at,omitempty"`
}

type Provisioner struct {
	BaseDir string
	DB      *sql.DB
	jobsMu  sync.RWMutex
	jobs    map[string]*DeployJob
}

func NewProvisioner(baseDir string, db *sql.DB) *Provisioner {
	_ = os.MkdirAll(baseDir, 0700)
	return &Provisioner{
		BaseDir: baseDir,
		DB:      db,
		jobs:    make(map[string]*DeployJob),
	}
}

func (p *Provisioner) prepareStack(req DeployRequest) (string, string, error) {
	if req.Name == "" || req.Template == "" {
		return "", "", fmt.Errorf("stack name and template are required")
	}
	if req.WorkerCount <= 0 {
		req.WorkerCount = 2
	}
	if req.WorkerConc <= 0 {
		req.WorkerConc = 10
	}
	if req.HostPort <= 0 {
		switch req.Template {
		case TemplateN8NLite:
			req.HostPort = 5678
		case TemplateN8NQueue:
			req.HostPort = 5679
		case TemplateOllama:
			req.HostPort = 11434
		case TemplateQdrant:
			req.HostPort = 6333
		case TemplatePhpMyAdmin:
			req.HostPort = 8088
		case TemplateMariaDB:
			req.HostPort = 3306
		default:
			req.HostPort = 8081
		}
	}
	if req.ContainerPort <= 0 {
		req.ContainerPort = 3000
	}

	cleanName := sanitizeName(req.Name)
	if !validStackNameRe.MatchString(cleanName) {
		return "", "", fmt.Errorf("invalid stack name %q (must match ^[a-z0-9][a-z0-9_-]{0,62}$)", req.Name)
	}
	if req.Domain != "" && !validStackDomainRe.MatchString(strings.TrimSpace(req.Domain)) {
		return "", "", fmt.Errorf("invalid stack domain %q", req.Domain)
	}
	if req.Image != "" && !validDockerImageRe.MatchString(strings.TrimSpace(req.Image)) {
		return "", "", fmt.Errorf("invalid docker image reference %q", req.Image)
	}
	dbName := ""
	dbUser := ""
	if req.Template == TemplateWordPress {
		dbName = strings.TrimSpace(req.DBName)
		if dbName == "" {
			dbName = "wp_" + cleanName
		}
		dbUser = strings.TrimSpace(req.DBUser)
		if dbUser == "" {
			dbUser = "wp_" + cleanName
		}
		if err := validateDBIdent(dbName); err != nil {
			return "", "", fmt.Errorf("invalid db_name: %w", err)
		}
		if err := validateDBIdent(dbUser); err != nil {
			return "", "", fmt.Errorf("invalid db_user: %w", err)
		}
	}
	dbPassword := strings.TrimSpace(req.DBPassword)
	if dbPassword == "" {
		dbPassword = randomHex(16)
	}
	if strings.ContainsAny(dbPassword, "\r\n\x00") {
		return "", "", fmt.Errorf("db_password must not contain newlines or control characters")
	}

	stackDir := filepath.Join(p.BaseDir, cleanName)
	if err := os.MkdirAll(stackDir, 0755); err != nil {
		return "", "", fmt.Errorf("create stack dir: %w", err)
	}
	if req.Template == TemplateN8NLite || req.Template == TemplateN8NQueue {
		n8nDataDir := filepath.Join(stackDir, "n8n_data")
		_ = os.MkdirAll(n8nDataDir, 0755)
		ensureN8NPerms(stackDir)
	}

	composePath := filepath.Join(stackDir, "docker-compose.yml")

	if req.Template == TemplateCustom {
		if strings.TrimSpace(req.GitURL) != "" {
			if err := validateGitURL(req.GitURL); err != nil {
				return "", "", err
			}
			repoDir := filepath.Join(stackDir, "repo")
			if _, statErr := os.Stat(filepath.Join(repoDir, ".git")); statErr == nil {
				pullCmd := exec.Command("git", "-C", repoDir, "pull", "--ff-only")
				if out, err := pullCmd.CombinedOutput(); err != nil {
					return "", "", fmt.Errorf("git pull failed: %w (%s)", err, strings.TrimSpace(string(out)))
				}
			} else {
				_ = os.RemoveAll(repoDir)
				cloneArgs := []string{"clone", "--depth", "1"}
				if br := strings.TrimSpace(req.GitBranch); br != "" {
					cloneArgs = append(cloneArgs, "-b", br)
				}
				cloneArgs = append(cloneArgs, strings.TrimSpace(req.GitURL), repoDir)
				cloneCmd := exec.Command("git", cloneArgs...)
				if out, err := cloneCmd.CombinedOutput(); err != nil {
					return "", "", fmt.Errorf("git clone failed: %w (%s)", err, strings.TrimSpace(string(out)))
				}
			}

			candidates := []string{}
			if cf := strings.TrimSpace(req.ComposeFile); cf != "" {
				candidates = append(candidates, cf)
			}
			candidates = append(candidates, "docker-compose.yml", "docker-compose.yaml", "compose.yml", "compose.yaml")
			foundCompose := ""
			resolvedRepoDir, _ := filepath.EvalSymlinks(repoDir)
			if resolvedRepoDir == "" {
				resolvedRepoDir = filepath.Clean(repoDir)
			}
			for _, c := range candidates {
				pCandidate := filepath.Join(repoDir, c)
				resolvedCand, rErr := filepath.EvalSymlinks(pCandidate)
				if rErr != nil {
					continue
				}
				rel, relErr := filepath.Rel(resolvedRepoDir, resolvedCand)
				if relErr != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
					return "", "", fmt.Errorf("compose_file %q escapes repository directory", c)
				}
				if fi, err := os.Stat(resolvedCand); err == nil && !fi.IsDir() {
					foundCompose = resolvedCand
					break
				}
			}
			if foundCompose != "" {
				rawCompose, rErr := os.ReadFile(foundCompose)
				if rErr != nil {
					return "", "", fmt.Errorf("read repository compose file: %w", rErr)
				}
				if err := validateComposeSecurity(string(rawCompose)); err != nil {
					return "", "", err
				}
				composePath = foundCompose
			} else if _, err := os.Stat(filepath.Join(repoDir, "Dockerfile")); err == nil {
				generated := fmt.Sprintf(`services:
  app:
    build: ./repo
    container_name: vxpanel_%s
    restart: unless-stopped
    ports:
      - "127.0.0.1:%d:%d"
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`, cleanName, req.HostPort, req.ContainerPort)
				if err := os.WriteFile(composePath, []byte(generated), 0600); err != nil {
					return "", "", fmt.Errorf("write generated docker-compose.yml: %w", err)
				}
			} else {
				return "", "", fmt.Errorf("no docker-compose.yml or Dockerfile found in repository")
			}
		} else if strings.TrimSpace(req.CustomCompose) != "" {
			if err := validateComposeSecurity(req.CustomCompose); err != nil {
				return "", "", err
			}
			if err := os.WriteFile(composePath, []byte(req.CustomCompose), 0600); err != nil {
				return "", "", fmt.Errorf("write custom docker-compose.yml: %w", err)
			}
		} else if strings.TrimSpace(req.Image) != "" {
			tmpl, err := template.New("custom_compose").Parse(customImageComposeTemplate)
			if err != nil {
				return "", "", fmt.Errorf("parse custom compose template: %w", err)
			}
			var rendered bytes.Buffer
			if err := tmpl.Execute(&rendered, map[string]any{
				"Name":          cleanName,
				"Image":         strings.TrimSpace(req.Image),
				"HostPort":      req.HostPort,
				"ContainerPort": req.ContainerPort,
			}); err != nil {
				return "", "", fmt.Errorf("render custom compose: %w", err)
			}
			if err := os.WriteFile(composePath, rendered.Bytes(), 0600); err != nil {
				return "", "", fmt.Errorf("write custom docker-compose.yml: %w", err)
			}
		} else {
			return "", "", fmt.Errorf("custom_compose or image is required for custom stack")
		}
	} else {
		tmplStr, err := getComposeTemplate(req.Template)
		if err != nil {
			return "", "", err
		}
		if req.Template == TemplateWordPress && req.SharedDB {
			tmplStr = wordPressSharedComposeTemplate
			if err := ensureSharedWPInfra(p.BaseDir, dbName, dbUser, dbPassword); err != nil {
				return "", "", fmt.Errorf("shared MariaDB/Redis setup failed: %w", err)
			}
		}

		data := map[string]any{
			"Name":          cleanName,
			"Domain":        req.Domain,
			"HostPort":      req.HostPort,
			"EncryptionKey": randomHex(24),
			"DBName":        dbName,
			"DBUser":        dbUser,
			"DBPassword":    dbPassword,
			"WorkerCount":   req.WorkerCount,
			"WorkerConc":    req.WorkerConc,
			"OllamaThreads": req.OllamaThreads,
		}

		tmpl, err := template.New("compose").Parse(tmplStr)
		if err != nil {
			return "", "", fmt.Errorf("parse compose template: %w", err)
		}

		var rendered bytes.Buffer
		if err := tmpl.Execute(&rendered, data); err != nil {
			return "", "", fmt.Errorf("render compose template: %w", err)
		}

		// Preserve existing compose secrets if redeploying (except phpMyAdmin utility which holds no secrets
		// and needs refreshed SSO/upload-limit mounts on redeploy).
		if req.Template == TemplatePhpMyAdmin {
			if err := writePhpMyAdminConfigs(stackDir); err != nil {
				return "", "", fmt.Errorf("write phpMyAdmin configs: %w", err)
			}
			if err := os.WriteFile(composePath, rendered.Bytes(), 0600); err != nil {
				return "", "", fmt.Errorf("write docker-compose.yml: %w", err)
			}
		} else if _, err := os.Stat(composePath); os.IsNotExist(err) {
			if err := os.WriteFile(composePath, rendered.Bytes(), 0600); err != nil {
				return "", "", fmt.Errorf("write docker-compose.yml: %w", err)
			}
		}
	}

	_, err := p.DB.Exec(`
		INSERT INTO stacks (name, template, compose_path, host_port, db_name, db_user, domain, status)
		VALUES (?, ?, ?, ?, ?, ?, ?, 'deploying')
		ON CONFLICT(name) DO UPDATE SET
			status = 'deploying',
			compose_path = excluded.compose_path,
			host_port = CASE WHEN excluded.host_port > 0 THEN excluded.host_port ELSE stacks.host_port END,
			db_name = CASE WHEN excluded.db_name != '' THEN excluded.db_name ELSE stacks.db_name END,
			db_user = CASE WHEN excluded.db_user != '' THEN excluded.db_user ELSE stacks.db_user END,
			domain = CASE WHEN excluded.domain != '' THEN excluded.domain ELSE stacks.domain END
	`, cleanName, string(req.Template), composePath, req.HostPort, dbName, dbUser, strings.TrimSpace(req.Domain))

	return cleanName, composePath, err
}

func (p *Provisioner) Deploy(req DeployRequest) (string, error) {
	cleanName, composePath, err := p.prepareStack(req)
	if err != nil {
		return "", err
	}
	cmd := exec.Command("docker", "compose", "-f", composePath, "up", "-d", "--remove-orphans")
	if out, err := cmd.CombinedOutput(); err != nil {
		_, _ = p.DB.Exec(`UPDATE stacks SET status = 'failed' WHERE name = ?`, cleanName)
		return "", fmt.Errorf("docker compose up failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	_, _ = p.DB.Exec(`UPDATE stacks SET status = 'running' WHERE name = ?`, cleanName)
	return composePath, nil
}

// DeployAsync prepares the stack compose file immediately and runs docker compose up in the background.
func (p *Provisioner) DeployAsync(req DeployRequest) (DeployJob, error) {
	cleanName, composePath, err := p.prepareStack(req)
	if err != nil {
		return DeployJob{}, err
	}

	job := &DeployJob{
		Name:        cleanName,
		Template:    string(req.Template),
		Status:      "deploying",
		Message:     fmt.Sprintf("Pulling images & starting '%s' (%s)...", cleanName, req.Template),
		ComposePath: composePath,
		StartedAt:   time.Now().UTC().Format(time.RFC3339),
	}

	p.jobsMu.Lock()
	p.jobs[cleanName] = job
	p.jobsMu.Unlock()

	go func(name, tpl, cPath string) {
		cmd := exec.Command("docker", "compose", "-f", cPath, "up", "-d", "--build", "--remove-orphans")
		out, runErr := cmd.CombinedOutput()
		finished := time.Now().UTC().Format(time.RFC3339)

		p.jobsMu.Lock()
		defer p.jobsMu.Unlock()
		j := p.jobs[name]
		if j == nil {
			j = &DeployJob{Name: name, Template: tpl, ComposePath: cPath}
			p.jobs[name] = j
		}
		j.FinishedAt = finished
		if runErr != nil {
			j.Status = "failed"
			j.Message = fmt.Sprintf("Deploy '%s' failed: %s", name, strings.TrimSpace(string(out)))
			_, _ = p.DB.Exec(`UPDATE stacks SET status = 'failed' WHERE name = ?`, name)
		} else {
			var hostPort int
			_ = p.DB.QueryRow(`SELECT host_port FROM stacks WHERE name = ?`, name).Scan(&hostPort)
			if hostPort > 0 {
				j.Message = fmt.Sprintf("Containers started; waiting for '%s' on 127.0.0.1:%d to become ready...", name, hostPort)
				p.jobsMu.Unlock()
				waitForPortReady(hostPort, 90*time.Second)
				p.jobsMu.Lock()
				j = p.jobs[name]
				if j == nil {
					j = &DeployJob{Name: name, Template: tpl, ComposePath: cPath}
					p.jobs[name] = j
				}
			}
			j.FinishedAt = time.Now().UTC().Format(time.RFC3339)
			j.Status = "running"
			j.Message = fmt.Sprintf("Stack '%s' (%s) is running and ready.", name, tpl)
			_, _ = p.DB.Exec(`UPDATE stacks SET status = 'running' WHERE name = ?`, name)
		}
	}(cleanName, string(req.Template), composePath)

	return *job, nil
}

// ListDeployJobs returns active deployments and recently completed jobs (within 2 minutes).
func (p *Provisioner) ListDeployJobs() []DeployJob {
	p.jobsMu.RLock()
	defer p.jobsMu.RUnlock()

	cutoff := time.Now().UTC().Add(-2 * time.Minute)
	var out []DeployJob
	for _, j := range p.jobs {
		if j.Status == "deploying" {
			out = append(out, *j)
			continue
		}
		if j.FinishedAt != "" {
			if t, err := time.Parse(time.RFC3339, j.FinishedAt); err == nil && t.After(cutoff) {
				out = append(out, *j)
			}
		}
	}
	return out
}

// DismissJob removes a finished deploy job from the in-memory list.
func (p *Provisioner) DismissJob(name string) {
	p.jobsMu.Lock()
	defer p.jobsMu.Unlock()
	if j, ok := p.jobs[name]; ok && j.Status != "deploying" {
		delete(p.jobs, name)
	}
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
		ensureN8NPerms(filepath.Dir(composePath))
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

	if action == "start" || action == "restart" {
		var hostPort int
		_ = p.DB.QueryRow(`SELECT host_port FROM stacks WHERE name = ?`, name).Scan(&hostPort)
		if hostPort > 0 {
			waitForPortReady(hostPort, 60*time.Second)
		}
	}

	_, _ = p.DB.Exec(`UPDATE stacks SET status = ? WHERE name = ?`, newStatus, name)
	return nil
}

func waitForPortReady(port int, timeout time.Duration) {
	if port <= 0 {
		return
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	url := fmt.Sprintf("http://127.0.0.1:%d/", port)
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			return
		}
		// Fallback for non-HTTP TCP services: ensure socket accepts without immediate EOF
		if conn, dialErr := net.DialTimeout("tcp", addr, 1*time.Second); dialErr == nil {
			_ = conn.Close()
			// Give HTTP servers a chance to respond before assuming raw TCP
			if !strings.Contains(err.Error(), "EOF") && !strings.Contains(err.Error(), "connection reset") {
				return
			}
		}
		time.Sleep(1500 * time.Millisecond)
	}
}

// ensureN8NPerms ensures n8n_data is owned by UID/GID 1000 (the node user inside n8nio/n8n).
func ensureN8NPerms(stackDir string) {
	n8nDataDir := filepath.Join(stackDir, "n8n_data")
	if _, err := os.Stat(n8nDataDir); err != nil {
		return
	}
	_ = os.Chmod(stackDir, 0755)
	_ = filepath.Walk(n8nDataDir, func(path string, info os.FileInfo, err error) error {
		if err == nil {
			_ = os.Chown(path, 1000, 1000)
		}
		return nil
	})
}

// DeleteStack stops and removes containers, deletes the stack directory, and removes the DB record.
func (p *Provisioner) DeleteStack(name string) error {
	cleanName := sanitizeName(name)
	if cleanName == "" || strings.Contains(cleanName, "..") || strings.ContainsAny(cleanName, "/\\") {
		return fmt.Errorf("invalid stack name")
	}

	var tpl, dbName, dbUser string
	_ = p.DB.QueryRow(`SELECT template, COALESCE(db_name, ''), COALESCE(db_user, '') FROM stacks WHERE name = ? OR name = ? LIMIT 1`, cleanName, name).Scan(&tpl, &dbName, &dbUser)

	// Guard shared standalone MariaDB server if native apps or WordPress stacks still depend on it
	if tpl == string(TemplateMariaDB) || cleanName == "mariadb" {
		var appCount, wpCount int
		_ = p.DB.QueryRow(`SELECT COUNT(*) FROM native_apps`).Scan(&appCount)
		_ = p.DB.QueryRow(`SELECT COUNT(*) FROM stacks WHERE template = 'wordpress'`).Scan(&wpCount)
		if appCount > 0 || wpCount > 0 {
			return fmt.Errorf("cannot delete shared MariaDB server while %d native app(s) and %d WordPress stack(s) exist", appCount, wpCount)
		}
	}

	stackDir := filepath.Join(p.BaseDir, cleanName)
	composePath := filepath.Join(stackDir, "docker-compose.yml")

	// Explicitly drop the WordPress database and user from the stack's DB container before teardown
	if tpl == string(TemplateWordPress) && dbName != "" {
		safeDB := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
				return r
			}
			return -1
		}, dbName)
		safeUser := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_' {
				return r
			}
			return -1
		}, dbUser)
		if safeDB != "" {
			dropSQL := fmt.Sprintf("DROP DATABASE IF EXISTS `%s`;", safeDB)
			if safeUser != "" && safeUser != "root" {
				dropSQL += fmt.Sprintf(" DROP USER IF EXISTS '%s'@'%%'; FLUSH PRIVILEGES;", safeUser)
			}
			dbContainer := cleanName + "-db-1"
			if _, statErr := os.Stat(composePath); statErr == nil {
				if qOut, qErr := exec.Command("docker", "compose", "-f", composePath, "ps", "-q", "db").CombinedOutput(); qErr == nil {
					if cid := strings.TrimSpace(string(qOut)); cid != "" {
						dbContainer = cid
					}
				}
			}
			_ = exec.Command("docker", "exec", "-e", "VX_SQL="+dropSQL, dbContainer, "sh", "-c", `mariadb -uroot -p"$MARIADB_ROOT_PASSWORD" -e "$VX_SQL" 2>/dev/null || mysql -uroot -p"$MYSQL_ROOT_PASSWORD" -e "$VX_SQL" 2>/dev/null`).Run()
		}
	}

	if _, err := os.Stat(composePath); err == nil {
		_ = exec.Command("docker", "compose", "-f", composePath, "down", "--volumes", "--remove-orphans").Run()
	}
	// Clean up any orphaned containers if compose file was missing or project name differed
	if isValidSafeSlug(cleanName) {
		for _, cName := range []string{
			cleanName + "-wordpress-1",
			cleanName + "-db-1",
			cleanName + "-redis-1",
			"vxpanel_" + cleanName,
		} {
			_ = exec.Command("docker", "rm", "-f", cName).Run()
		}
	}
	_ = os.RemoveAll(stackDir)

	p.jobsMu.Lock()
	delete(p.jobs, cleanName)
	p.jobsMu.Unlock()

	_, err := p.DB.Exec(`DELETE FROM stacks WHERE name = ? OR name = ?`, cleanName, name)
	return err
}

func isValidSafeSlug(s string) bool {
	if len(s) == 0 || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		b := s[i]
		if !((b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '-' || b == '_') {
			return false
		}
	}
	return true
}

// StackLogs returns the recent container stdout/stderr logs for a deployed stack.
func (p *Provisioner) StackLogs(name string, tail int) (string, error) {
	if tail <= 0 || tail > 500 {
		tail = 120
	}
	composePath := filepath.Join(p.BaseDir, sanitizeName(name), "docker-compose.yml")
	if _, err := os.Stat(composePath); err != nil {
		return "", fmt.Errorf("stack not found: %s", name)
	}
	cmd := exec.Command("docker", "compose", "-f", composePath, "logs", fmt.Sprintf("--tail=%d", tail), "--timestamps", "--no-color")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker logs failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

type EnvVar struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

func (p *Provisioner) resolveComposePath(name string) (string, string) {
	cleanName := sanitizeName(name)
	var dbCompose string
	if p.DB != nil {
		_ = p.DB.QueryRow(`SELECT compose_path FROM stacks WHERE name = ? OR name = ? LIMIT 1`, cleanName, name).Scan(&dbCompose)
	}
	if dbCompose != "" {
		if _, err := os.Stat(dbCompose); err == nil {
			return dbCompose, filepath.Dir(dbCompose)
		}
	}
	stackDir := filepath.Join(p.BaseDir, cleanName)
	return filepath.Join(stackDir, "docker-compose.yml"), stackDir
}

// ClearStackLogs permanently truncates the container JSON log files for a stack.
func (p *Provisioner) ClearStackLogs(name string) error {
	composePath, _ := p.resolveComposePath(name)
	if _, err := os.Stat(composePath); err != nil {
		return fmt.Errorf("stack not found: %s", name)
	}
	out, err := exec.Command("docker", "compose", "-f", composePath, "ps", "-aq").CombinedOutput()
	if err != nil {
		return fmt.Errorf("list containers failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	for _, cid := range strings.Fields(string(out)) {
		lpOut, lErr := exec.Command("docker", "inspect", "--format={{.LogPath}}", cid).CombinedOutput()
		if lErr != nil {
			continue
		}
		logPath := strings.TrimSpace(string(lpOut))
		if logPath != "" && logPath != "<no value>" {
			_ = os.Truncate(logPath, 0)
		}
	}
	return nil
}

// GetStackEnv reads the stack's .env file (and returns key/value pairs).
func (p *Provisioner) GetStackEnv(name string) ([]EnvVar, error) {
	composePath, dir := p.resolveComposePath(name)
	if _, err := os.Stat(composePath); err != nil {
		return nil, fmt.Errorf("stack not found: %s", name)
	}
	envPath := filepath.Join(dir, ".env")
	raw, err := os.ReadFile(envPath)
	if err != nil {
		if os.IsNotExist(err) {
			return []EnvVar{}, nil
		}
		return nil, err
	}
	var vars []EnvVar
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if idx := strings.IndexByte(trimmed, '='); idx > 0 {
			k := strings.TrimSpace(trimmed[:idx])
			v := strings.TrimSpace(trimmed[idx+1:])
			vars = append(vars, EnvVar{Key: k, Value: v})
		}
	}
	return vars, nil
}

// SaveStackEnv writes .env, ensures docker-compose.yml loads .env, and optionally restarts the stack.
func (p *Provisioner) SaveStackEnv(name string, vars []EnvVar, restart bool) error {
	composePath, dir := p.resolveComposePath(name)
	if _, err := os.Stat(composePath); err != nil {
		return fmt.Errorf("stack not found: %s", name)
	}
	var buf strings.Builder
	for _, v := range vars {
		k := strings.TrimSpace(v.Key)
		if k == "" || strings.ContainsAny(k, "=\n\r ") {
			continue
		}
		val := strings.ReplaceAll(v.Value, "\n", "")
		buf.WriteString(k)
		buf.WriteByte('=')
		buf.WriteString(val)
		buf.WriteByte('\n')
	}
	envPath := filepath.Join(dir, ".env")
	if err := os.WriteFile(envPath, []byte(buf.String()), 0600); err != nil {
		return fmt.Errorf("write .env: %w", err)
	}

	// Ensure docker-compose.yml injects .env into containers via env_file
	if rawCompose, err := os.ReadFile(composePath); err == nil {
		content := string(rawCompose)
		if !strings.Contains(content, "env_file:") && strings.Contains(content, "image:") {
			lines := strings.Split(content, "\n")
			var outLines []string
			for _, ln := range lines {
				outLines = append(outLines, ln)
				trimmed := strings.TrimSpace(ln)
				if strings.HasPrefix(trimmed, "image:") || strings.HasPrefix(trimmed, "build:") {
					indent := ln[:len(ln)-len(strings.TrimLeft(ln, " "))]
					outLines = append(outLines, indent+"env_file:", indent+"  - .env")
				}
			}
			_ = os.WriteFile(composePath, []byte(strings.Join(outLines, "\n")), 0600)
		}
	}

	if restart {
		cmd := exec.Command("docker", "compose", "-f", composePath, "up", "-d", "--remove-orphans")
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("restart with updated env failed: %w (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// DeleteStackEnvKey removes a single key from the stack's .env file.
func (p *Provisioner) DeleteStackEnvKey(name, key string, restart bool) error {
	vars, err := p.GetStackEnv(name)
	if err != nil {
		return err
	}
	var kept []EnvVar
	for _, v := range vars {
		if v.Key != key {
			kept = append(kept, v)
		}
	}
	return p.SaveStackEnv(name, kept, restart)
}

func (p *Provisioner) ListStacks() ([]StackRecord, error) {
	// Map upstream port -> domain from sites table first (single SQLite connection in pool!)
	siteByTarget := map[string]string{}
	if sRows, sErr := p.DB.Query(`SELECT domain, upstream_target FROM sites`); sErr == nil {
		for sRows.Next() {
			var dom, target string
			if sRows.Scan(&dom, &target) == nil {
				siteByTarget[strings.TrimSpace(target)] = dom
			}
		}
		sRows.Close()
	}

	rows, err := p.DB.Query(`SELECT id, name, template, compose_path, host_port, db_name, db_user, domain, status, created_at FROM stacks ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var stacks []StackRecord
	for rows.Next() {
		var s StackRecord
		if err := rows.Scan(&s.ID, &s.Name, &s.Template, &s.ComposePath, &s.HostPort, &s.DBName, &s.DBUser, &s.Domain, &s.Status, &s.CreatedAt); err == nil {
			s.DataDir = filepath.Dir(s.ComposePath)
			if s.HostPort > 0 {
				for _, candidate := range []string{
					fmt.Sprintf("127.0.0.1:%d", s.HostPort),
					fmt.Sprintf("localhost:%d", s.HostPort),
					fmt.Sprintf("https://127.0.0.1:%d", s.HostPort),
				} {
					if dom, ok := siteByTarget[candidate]; ok {
						s.MappedDomain = dom
						break
					}
				}
			}
			if s.MappedDomain == "" && s.Domain != "" {
				s.MappedDomain = s.Domain
			}
			stacks = append(stacks, s)
		}
	}
	return stacks, nil
}

func getComposeTemplate(t StackTemplate) (string, error) {
	switch t {
	case TemplateN8NLite:
		return n8nLiteComposeTemplate, nil
	case TemplateN8NQueue:
		return n8nQueueComposeTemplate, nil
	case TemplateOllama:
		return ollamaComposeTemplate, nil
	case TemplateQdrant:
		return qdrantComposeTemplate, nil
	case TemplateWordPress:
		return wordPressComposeTemplate, nil
	case TemplatePhpMyAdmin:
		return phpMyAdminComposeTemplate, nil
	case TemplateMariaDB:
		return mariaDBComposeTemplate, nil
	default:
		return "", fmt.Errorf("unknown stack template: %s", t)
	}
}

const n8nLiteComposeTemplate = `# Managed by VXPanel - Lightweight Single-Container n8n (SQLite) for 1GB-2GB RAM VPS
services:
  n8n:
    image: n8nio/n8n:latest
    container_name: vxpanel_{{ .Name }}
    restart: unless-stopped
    mem_limit: 900m
    ports:
      - "127.0.0.1:{{ .HostPort }}:5678"
    environment:
      DB_TYPE: sqlite
      DB_SQLITE_POOL_SIZE: "2"
      EXECUTIONS_MODE: regular
      N8N_ENCRYPTION_KEY: {{ .EncryptionKey }}
      {{- if .Domain }}
      {{- if .Domain }}
      WEBHOOK_URL: https://{{ .Domain }}/
      N8N_HOST: {{ .Domain }}
      N8N_PROTOCOL: https
      {{- else }}
      N8N_SECURE_COOKIE: "false"
      {{- end }}
      {{- else }}
      N8N_SECURE_COOKIE: "false"
      {{- end }}
      NODE_OPTIONS: "--max-old-space-size=768"
      EXECUTIONS_DATA_PRUNE: "true"
      EXECUTIONS_DATA_MAX_AGE: "72"
      N8N_DIAGNOSTICS_ENABLED: "false"
      N8N_PERSONALIZATION_ENABLED: "false"
      N8N_PROXY_HOPS: "1"
    volumes:
      - ./n8n_data:/home/node/.n8n
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

const n8nQueueComposeTemplate = `# Managed by VXPanel - n8n Production Queue Mode Stack
services:
  postgres:
    image: postgres:17-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: n8n
      POSTGRES_PASSWORD: {{ .DBPassword }}
      POSTGRES_DB: n8n
    volumes:
      - ./pg_data:/var/lib/postgresql/data
    networks:
      - videxpulse_net
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U n8n"]
      interval: 5s
      timeout: 5s
      retries: 10

  redis:
    image: redis:alpine
    restart: unless-stopped
    command: redis-server --appendonly yes --maxmemory 512mb --maxmemory-policy noeviction
    volumes:
      - ./redis_data:/data
    networks:
      - videxpulse_net
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  n8n-main:
    image: n8nio/n8n:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{ .HostPort }}:5678"
    environment: &n8n_env
      DB_TYPE: postgresdb
      DB_POSTGRESDB_HOST: {{ .Name }}-postgres-1
      DB_POSTGRESDB_PORT: 5432
      DB_POSTGRESDB_DATABASE: n8n
      DB_POSTGRESDB_USER: n8n
      DB_POSTGRESDB_PASSWORD: {{ .DBPassword }}
      EXECUTIONS_MODE: queue
      QUEUE_BULL_REDIS_HOST: {{ .Name }}-redis-1
      QUEUE_BULL_REDIS_PORT: 6379
      N8N_ENCRYPTION_KEY: {{ .EncryptionKey }}
      {{- if .Domain }}
      WEBHOOK_URL: https://{{ .Domain }}/
      N8N_HOST: {{ .Domain }}
      N8N_PROTOCOL: https
      {{- else }}
      N8N_SECURE_COOKIE: "false"
      {{- end }}
      EXECUTIONS_DATA_PRUNE: "true"
      EXECUTIONS_DATA_MAX_AGE: "168"
      N8N_PROXY_HOPS: "1"
      OFFLOAD_MANUAL_EXECUTIONS_TO_WORKERS: "true"
    volumes:
      - ./n8n_data:/home/node/.n8n
    depends_on:
      postgres:
        condition: service_healthy
      redis:
        condition: service_healthy
    networks:
      - videxpulse_net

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
      - videxpulse_net

networks:
  videxpulse_net:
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
      - videxpulse_net

networks:
  videxpulse_net:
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
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

const wordPressComposeTemplate = `# Managed by VXPanel - High-Performance WordPress + Redis Object Cache
services:
  db:
    image: mariadb:lts
    restart: unless-stopped
    # Low-memory tuning (~35-60 MB per site instead of 150-240 MB default)
    command: --character-set-server=utf8mb4 --collation-server=utf8mb4_unicode_ci --performance-schema=OFF --innodb-buffer-pool-size=32M --innodb-log-buffer-size=4M --max-connections=40 --table-open-cache=200
    environment:
      MARIADB_ROOT_PASSWORD: {{ .DBPassword }}_root
      MARIADB_DATABASE: {{ .DBName }}
      MARIADB_USER: {{ .DBUser }}
      MARIADB_PASSWORD: {{ .DBPassword }}
    volumes:
      - ./db_data:/var/lib/mysql
    networks:
      - videxpulse_net
    healthcheck:
      test: ["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]
      interval: 5s
      timeout: 5s
      retries: 10

  redis:
    image: redis:alpine
    restart: unless-stopped
    # Ephemeral object cache configuration: 64MB cap + LRU eviction (no disk persistence)
    command: redis-server --maxmemory 64mb --maxmemory-policy allkeys-lru --save ""
    networks:
      - videxpulse_net
    healthcheck:
      test: ["CMD", "redis-cli", "ping"]
      interval: 5s
      timeout: 3s
      retries: 10

  wordpress:
    image: wordpress:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{ .HostPort }}:80"
    environment:
      # Use the unique stack container name so multiple WordPress stacks sharing
      # videxpulse_net never collide on the generic "db" DNS alias.
      WORDPRESS_DB_HOST: {{ .Name }}-db-1:3306
      WORDPRESS_DB_NAME: {{ .DBName }}
      WORDPRESS_DB_USER: {{ .DBUser }}
      WORDPRESS_DB_PASSWORD: {{ .DBPassword }}
      WORDPRESS_CONFIG_EXTRA: |
        if (isset($$_SERVER['HTTP_X_FORWARDED_PROTO']) && $$_SERVER['HTTP_X_FORWARDED_PROTO'] === 'https') {
            $$_SERVER['HTTPS'] = 'on';
        }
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
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

// wordPressSharedComposeTemplate runs only the WordPress container, reusing the shared
// vxpanel_mariadb and vxpanel_redis containers on videxpulse_net to minimize RAM usage.
const wordPressSharedComposeTemplate = `# Managed by VXPanel - WordPress (Shared MariaDB + Redis, Low RAM Mode)
services:
  wordpress:
    image: wordpress:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{ .HostPort }}:80"
    environment:
      WORDPRESS_DB_HOST: vxpanel_mariadb:3306
      WORDPRESS_DB_NAME: {{ .DBName }}
      WORDPRESS_DB_USER: {{ .DBUser }}
      WORDPRESS_DB_PASSWORD: {{ .DBPassword }}
      WORDPRESS_CONFIG_EXTRA: |
        if (isset($$_SERVER['HTTP_X_FORWARDED_PROTO']) && $$_SERVER['HTTP_X_FORWARDED_PROTO'] === 'https') {
            $$_SERVER['HTTPS'] = 'on';
        }
        define('WP_REDIS_HOST', 'vxpanel_redis');
        define('WP_REDIS_PORT', 6379);
        define('WP_CACHE_KEY_SALT', '{{ .Domain }}:');
        define('WP_REDIS_MAXTTL', 86400);
        define('DISALLOW_FILE_EDIT', true);
    volumes:
      - ./wp_content:/var/www/html/wp-content
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

func ensureSharedWPInfra(stacksRoot, dbName, dbUser, dbPass string) error {
	// 1. Ensure shared vxpanel_redis container is running
	if out, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", "vxpanel_redis").Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		_ = exec.Command("docker", "rm", "-f", "vxpanel_redis").Run()
		if out, err := exec.Command(
			"docker", "run", "-d",
			"--name", "vxpanel_redis",
			"--restart", "unless-stopped",
			"--network", "videxpulse_net",
			"redis:alpine",
			"redis-server", "--maxmemory", "128mb", "--maxmemory-policy", "allkeys-lru", "--save", "",
		).CombinedOutput(); err != nil {
			return fmt.Errorf("start shared vxpanel_redis: %w (%s)", err, strings.TrimSpace(string(out)))
		}
	}

	// 2. Ensure shared vxpanel_mariadb container is running
	if out, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", "vxpanel_mariadb").Output(); err != nil || strings.TrimSpace(string(out)) != "true" {
		dbDir := filepath.Join(stacksRoot, "mariadb")
		if err := os.MkdirAll(filepath.Join(dbDir, "db_data"), 0755); err != nil {
			return err
		}
		cp := filepath.Join(dbDir, "docker-compose.yml")
		if _, statErr := os.Stat(cp); os.IsNotExist(statErr) {
			tmpl, err := template.New("shared_mariadb").Parse(mariaDBComposeTemplate)
			if err != nil {
				return err
			}
			var buf bytes.Buffer
			if err := tmpl.Execute(&buf, map[string]any{"DBPassword": randomHex(16)}); err != nil {
				return err
			}
			if err := os.WriteFile(cp, buf.Bytes(), 0600); err != nil {
				return err
			}
		}
		if out, err := exec.Command("docker", "compose", "-f", cp, "up", "-d").CombinedOutput(); err != nil {
			return fmt.Errorf("start shared vxpanel_mariadb: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		// Wait briefly for MariaDB readiness
		for i := 0; i < 15; i++ {
			if exec.Command("docker", "exec", "vxpanel_mariadb", "healthcheck.sh", "--connect", "--innodb_initialized").Run() == nil {
				break
			}
			time.Sleep(1 * time.Second)
		}
	}

	// 3. Provision isolated database and user inside vxpanel_mariadb
	if err := validateDBIdent(dbName); err != nil {
		return fmt.Errorf("invalid dbName: %w", err)
	}
	if err := validateDBIdent(dbUser); err != nil {
		return fmt.Errorf("invalid dbUser: %w", err)
	}
	if strings.ContainsAny(dbPass, "\r\n\x00") {
		return fmt.Errorf("invalid dbPass")
	}
	escapedPass := strings.ReplaceAll(dbPass, "'", "''")
	sqlStmt := fmt.Sprintf(
		"SET sql_mode='NO_BACKSLASH_ESCAPES'; CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci; CREATE USER IF NOT EXISTS '%s'@'%%' IDENTIFIED BY '%s'; ALTER USER '%s'@'%%' IDENTIFIED BY '%s'; GRANT ALL PRIVILEGES ON `%s`.* TO '%s'@'%%'; FLUSH PRIVILEGES;",
		dbName, dbUser, escapedPass, dbUser, escapedPass, dbName, dbUser,
	)
	cmd := exec.Command("docker", "exec", "-i", "vxpanel_mariadb", "sh", "-c",
		`export MYSQL_PWD="${MARIADB_ROOT_PASSWORD:-$MYSQL_ROOT_PASSWORD}"; if command -v mariadb >/dev/null 2>&1; then exec mariadb -uroot; else exec mysql -uroot; fi`)
	cmd.Stdin = strings.NewReader(sqlStmt)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("create shared DB/user failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

const phpMyAdminComposeTemplate = `# Managed by VXPanel - phpMyAdmin Utility
services:
  phpmyadmin:
    image: phpmyadmin:latest
    container_name: vxpanel_phpmyadmin
    restart: unless-stopped
    ports:
      - "127.0.0.1:8088:80"
    environment:
      PMA_ARBITRARY: "1"
      UPLOAD_LIMIT: "6M"
      MEMORY_LIMIT: "512M"
      MAX_EXECUTION_TIME: "600"
    volumes:
      - ./uploads.ini:/usr/local/etc/php/conf.d/vxpanel-uploads.ini:ro
      - ./config.user.inc.php:/etc/phpmyadmin/config.user.inc.php:ro
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

const phpMyAdminUploadsINI = `; Managed by VXPanel - phpMyAdmin SQL/ZIP import limits (6MB upload)
upload_max_filesize = 6M
post_max_size = 16M
memory_limit = 512M
max_execution_time = 600
max_input_time = 600
max_input_vars = 10000
`

const phpMyAdminConfigPHP = `<?php
// Managed by VXPanel - single-domain SSO & import tuning
$cfg['ExecTimeLimit'] = 600;
$cfg['MemoryLimit'] = '512M';
$cfg['MaxTableList'] = 250;
$cfg['SendErrorReports'] = 'never';

// Build full PmaAbsoluteUri from forwarded proto + host so post-import redirects
// and AJAX requests never lose POST parameters or hit the wrong path.
$vxProto = (($_SERVER['HTTP_X_FORWARDED_PROTO'] ?? 'https') === 'http') ? 'http' : 'https';
$vxFwdHost = preg_replace('/[^a-zA-Z0-9.:-]/', '', $_SERVER['HTTP_X_FORWARDED_HOST'] ?? ($_SERVER['HTTP_HOST'] ?? ''));
if ($vxFwdHost !== '') {
    $cfg['PmaAbsoluteUri'] = $vxProto . '://' . $vxFwdHost . '/pma/';
} else {
    $cfg['PmaAbsoluteUri'] = '/pma/';
}

// Credentials are injected strictly on loopback by VXPanel after admin auth &
// one-time token verification; any client-supplied X-VX-PMA-* headers are stripped.
$vxHost = $_SERVER['HTTP_X_VX_PMA_HOST'] ?? '';
$vxUser = $_SERVER['HTTP_X_VX_PMA_USER'] ?? '';
$vxPass = $_SERVER['HTTP_X_VX_PMA_PASS'] ?? '';
$vxDB   = $_SERVER['HTTP_X_VX_PMA_DB'] ?? '';

if ($vxHost !== '' && $vxUser !== '') {
    $i = 1;
    $cfg['Servers'][$i]['auth_type'] = 'config';
    $cfg['Servers'][$i]['host'] = $vxHost;
    $cfg['Servers'][$i]['port'] = '3306';
    $cfg['Servers'][$i]['user'] = $vxUser;
    $cfg['Servers'][$i]['password'] = $vxPass;
    $cfg['Servers'][$i]['AllowNoPassword'] = false;
    $cfg['Servers'][$i]['compress'] = false;
    if ($vxDB !== '') {
        $cfg['Servers'][$i]['only_db'] = $vxDB;
    }
}
`

func writePhpMyAdminConfigs(stackDir string) error {
	if err := os.MkdirAll(stackDir, 0755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(stackDir, "uploads.ini"), []byte(phpMyAdminUploadsINI), 0644); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(stackDir, "config.user.inc.php"), []byte(phpMyAdminConfigPHP), 0644)
}

const mariaDBComposeTemplate = `# Managed by VXPanel - Standalone MariaDB Server (for Native Apps, PHP, Joomla, & Custom DBs)
services:
  mariadb:
    image: mariadb:lts
    container_name: vxpanel_mariadb
    restart: unless-stopped
    command: --character-set-server=utf8mb4 --collation-server=utf8mb4_unicode_ci --performance-schema=OFF --innodb-buffer-pool-size=64M --innodb-log-buffer-size=8M --max-connections=100
    ports:
      - "127.0.0.1:3306:3306"
    environment:
      MARIADB_ROOT_PASSWORD: {{ .DBPassword }}
    volumes:
      - ./db_data:/var/lib/mysql
    networks:
      - videxpulse_net
    healthcheck:
      test: ["CMD", "healthcheck.sh", "--connect", "--innodb_initialized"]
      interval: 5s
      timeout: 5s
      retries: 10

networks:
  videxpulse_net:
    external: true
`

const customImageComposeTemplate = `# Managed by VXPanel - Custom Docker Image Stack
services:
  app:
    image: {{ .Image }}
    restart: unless-stopped
    ports:
      - "127.0.0.1:{{ .HostPort }}:{{ .ContainerPort }}"
    volumes:
      - ./data:/app/data
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true
`

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

var (
	validStackNameRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	validStackDomainRe = regexp.MustCompile(`^[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(\.[a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)*$`)
	validDockerImageRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/@:-]{0,254}$`)
	validDBIdentRe     = regexp.MustCompile(`^[a-zA-Z0-9_]{1,64}$`)
	reservedDBIdents   = map[string]bool{
		"root": true, "mysql": true, "sys": true,
		"information_schema": true, "performance_schema": true, "mariadb.sys": true,
	}
	blockedComposeCaps = map[string]bool{
		"ALL": true, "SYS_ADMIN": true, "SYS_PTRACE": true, "SYS_MODULE": true,
		"DAC_OVERRIDE": true, "DAC_READ_SEARCH": true, "NET_ADMIN": true,
		"SYS_RAWIO": true, "BPF": true, "PERFMON": true,
	}
)

func validateDBIdent(s string) error {
	if !validDBIdentRe.MatchString(s) {
		return fmt.Errorf("must match ^[a-zA-Z0-9_]{1,64}$")
	}
	if reservedDBIdents[strings.ToLower(s)] {
		return fmt.Errorf("reserved identifier %q is not allowed", s)
	}
	return nil
}

func sanitizeName(name string) string {
	r := strings.NewReplacer(" ", "-", "/", "-", "..", "-")
	cleaned := strings.ToLower(strings.TrimSpace(r.Replace(name)))
	var b strings.Builder
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	return strings.TrimLeft(b.String(), "-_")
}

func validateGitURL(raw string) error {
	u := strings.TrimSpace(raw)
	if strings.HasPrefix(u, "-") || (!strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://")) {
		return fmt.Errorf("git_url must start with https:// or http://")
	}
	if strings.ContainsAny(u, " \t\r\n\x00") {
		return fmt.Errorf("git_url contains invalid whitespace or control characters")
	}
	return nil
}

func validateComposeSecurity(yamlText string) error {
	var doc struct {
		Include  any `yaml:"include"`
		Services map[string]struct {
			Extends     any      `yaml:"extends"`
			Privileged  any      `yaml:"privileged"`
			NetworkMode string   `yaml:"network_mode"`
			Pid         string   `yaml:"pid"`
			IPC         string   `yaml:"ipc"`
			UTS         string   `yaml:"uts"`
			UsernsMode  string   `yaml:"userns_mode"`
			Cgroup      string   `yaml:"cgroup"`
			Devices     []any    `yaml:"devices"`
			SecurityOpt []string `yaml:"security_opt"`
			CapAdd      []string `yaml:"cap_add"`
			Volumes     []any    `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal([]byte(yamlText), &doc); err != nil {
		return fmt.Errorf("invalid docker-compose YAML: %w", err)
	}
	if doc.Include != nil {
		return fmt.Errorf("docker-compose rejected: top-level 'include' directive is not permitted")
	}
	sensitivePrefixes := []string{
		"/etc", "/proc", "/sys", "/var/run", "/run", "/root", "/home",
		"/var/lib/vxpanel", "/var/lib/docker", "/dev", "/boot", "/usr", "/bin", "/sbin",
	}
	for name, svc := range doc.Services {
		if svc.Extends != nil {
			return fmt.Errorf("docker-compose rejected: service %q 'extends' directive is not permitted", name)
		}
		switch v := svc.Privileged.(type) {
		case bool:
			if v {
				return fmt.Errorf("docker-compose rejected: service %q privileged mode is not permitted", name)
			}
		case string:
			s := strings.ToLower(strings.TrimSpace(v))
			if s == "true" || s == "yes" || s == "1" {
				return fmt.Errorf("docker-compose rejected: service %q privileged mode is not permitted", name)
			}
		case int:
			if v != 0 {
				return fmt.Errorf("docker-compose rejected: service %q privileged mode is not permitted", name)
			}
		}
		if strings.EqualFold(strings.TrimSpace(svc.NetworkMode), "host") {
			return fmt.Errorf("docker-compose rejected: service %q host networking is not permitted", name)
		}
		if strings.EqualFold(strings.TrimSpace(svc.Pid), "host") {
			return fmt.Errorf("docker-compose rejected: service %q host PID namespace is not permitted", name)
		}
		if strings.EqualFold(strings.TrimSpace(svc.IPC), "host") ||
			strings.EqualFold(strings.TrimSpace(svc.UTS), "host") ||
			strings.EqualFold(strings.TrimSpace(svc.UsernsMode), "host") ||
			strings.EqualFold(strings.TrimSpace(svc.Cgroup), "host") {
			return fmt.Errorf("docker-compose rejected: service %q host namespace sharing is not permitted", name)
		}
		if len(svc.Devices) > 0 {
			return fmt.Errorf("docker-compose rejected: service %q host device passthrough is not permitted", name)
		}
		for _, opt := range svc.SecurityOpt {
			if strings.Contains(strings.ToLower(opt), "unconfined") {
				return fmt.Errorf("docker-compose rejected: service %q security_opt %q is not permitted", name, opt)
			}
		}
		for _, c := range svc.CapAdd {
			if blockedComposeCaps[strings.ToUpper(strings.TrimSpace(c))] {
				return fmt.Errorf("docker-compose rejected: service %q capability %q is not permitted", name, c)
			}
		}
		for _, vol := range svc.Volumes {
			src := ""
			switch tv := vol.(type) {
			case string:
				src = strings.SplitN(tv, ":", 2)[0]
			case map[string]any:
				if s, ok := tv["source"].(string); ok {
					src = s
				}
			}
			src = strings.TrimSpace(src)
			if src == "" {
				continue
			}
			cleanSrc := filepath.Clean(src)
			if cleanSrc == "/" || strings.HasSuffix(cleanSrc, "docker.sock") || strings.Contains(src, "..") {
				return fmt.Errorf("docker-compose rejected: service %q sensitive host mount %q is not permitted", name, src)
			}
			for _, pfx := range sensitivePrefixes {
				if cleanSrc == pfx || strings.HasPrefix(cleanSrc, pfx+"/") {
					return fmt.Errorf("docker-compose rejected: service %q sensitive host mount %q is not permitted", name, src)
				}
			}
		}
	}
	return nil
}
