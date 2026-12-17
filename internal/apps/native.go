package apps

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/muraliwebworld/vxpanel-web-panel/internal/osdriver"
)

type NativeAppRequest struct {
	Name           string `json:"name"`
	Runtime        string `json:"runtime"`         // "nodejs", "php", "joomla", "static"
	RuntimeVersion string `json:"runtime_version"` // e.g. "8.3", "26"
	Port           int    `json:"port"`            // Localhost port (e.g. 3100, 8100)
	RepoURL        string `json:"repo_url"`        // Optional git repo URL
	StartCmd       string `json:"start_cmd"`       // Optional override (e.g. "npm start")
	InstallDeps    bool   `json:"install_deps"`    // Auto-install nodejs/php/unzip if missing
}

type NativeAppRecord struct {
	ID             int    `json:"id"`
	Name           string `json:"name"`
	Runtime        string `json:"runtime"`
	RuntimeVersion string `json:"runtime_version"`
	RootDir        string `json:"root_dir"`
	Port           int    `json:"port"`
	StartCmd       string `json:"start_cmd"`
	Status         string `json:"status"`
	CreatedAt      string `json:"created_at"`
}

// DeployNativeApp provisions a non-Docker web app (Node.js, PHP/Joomla, or Static) under /var/www/<name>
// and manages it via a dedicated systemd unit bound to 127.0.0.1:<port>.
func DeployNativeApp(db *sql.DB, driver osdriver.OSDriver, req NativeAppRequest) (NativeAppRecord, error) {
	safeName := sanitizeAppName(req.Name)
	if safeName == "" {
		return NativeAppRecord{}, fmt.Errorf("valid app name is required")
	}
	if req.Port <= 0 {
		req.Port = 3100
	}

	rootDir := filepath.Join("/var/www", safeName)
	if err := os.MkdirAll(rootDir, 0755); err != nil {
		return NativeAppRecord{}, fmt.Errorf("create app dir: %w", err)
	}

	// Optional Git clone
	if strings.TrimSpace(req.RepoURL) != "" {
		if _, err := os.Stat(filepath.Join(rootDir, ".git")); os.IsNotExist(err) {
			if out, err := exec.Command("git", "clone", strings.TrimSpace(req.RepoURL), rootDir).CombinedOutput(); err != nil {
				return NativeAppRecord{}, fmt.Errorf("git clone failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}

	startCmd := strings.TrimSpace(req.StartCmd)
	rtVer := strings.TrimSpace(req.RuntimeVersion)
	extraPath := "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	phpBin := "php"
	if (req.Runtime == "php" || req.Runtime == "joomla") && rtVer != "" {
		if _, err := os.Stat("/usr/bin/php" + rtVer); err == nil {
			phpBin = "/usr/bin/php" + rtVer
		}
	}
	if req.Runtime == "nodejs" && rtVer != "" {
		nodeBinDir := filepath.Join(nodeInstallBase, "v"+strings.Split(rtVer, ".")[0], "bin")
		if _, err := os.Stat(nodeBinDir); err == nil {
			extraPath = nodeBinDir + ":" + extraPath
		}
	}

	switch req.Runtime {
	case "nodejs":
		if _, err := exec.LookPath("node"); err != nil && req.InstallDeps {
			_ = driver.InstallPackages("nodejs", "npm")
		}
		if _, err := os.Stat(filepath.Join(rootDir, "package.json")); err == nil {
			_ = exec.Command("sh", "-c", fmt.Sprintf("PATH=%q cd %q && npm install --omit=dev", extraPath, rootDir)).Run()
		} else {
			// Create a starter Node.js HTTP server if directory is empty
			starter := fmt.Sprintf("const http = require('http');\nconst port = process.env.PORT || %d;\nhttp.createServer((req, res) => { res.end('VidexPulse Node.js App (%s) running!'); }).listen(port, '127.0.0.1');\n", req.Port, safeName)
			_ = os.WriteFile(filepath.Join(rootDir, "server.js"), []byte(starter), 0644)
			if startCmd == "" {
				startCmd = "node server.js"
			}
		}
		if startCmd == "" {
			startCmd = "npm start"
		}

	case "joomla":
		if _, err := exec.LookPath("php"); err != nil && req.InstallDeps {
			_ = driver.InstallPackages("php-cli", "php-mysql", "php-xml", "php-mbstring", "php-curl", "php-zip", "unzip")
		}
		indexFile := filepath.Join(rootDir, "index.php")
		if _, err := os.Stat(indexFile); os.IsNotExist(err) {
			zipPath := filepath.Join(rootDir, "joomla.zip")
			dlCmd := exec.Command("sh", "-c", fmt.Sprintf("curl -fsSL -L 'https://downloads.joomla.org/cms/joomla5/5-2-2/Joomla_5-2-2-Stable-Full_Package.zip?format=zip' -o %q && unzip -oq %q -d %q && rm -f %q", zipPath, zipPath, rootDir, zipPath))
			if out, err := dlCmd.CombinedOutput(); err != nil {
				return NativeAppRecord{}, fmt.Errorf("joomla download/extract failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
		if startCmd == "" {
			startCmd = fmt.Sprintf("%s -S 127.0.0.1:%d -t %s", phpBin, req.Port, rootDir)
		}

	case "php":
		if _, err := exec.LookPath("php"); err != nil && req.InstallDeps {
			_ = driver.InstallPackages("php-cli", "php-mysql", "php-xml", "php-mbstring", "php-curl")
		}
		indexFile := filepath.Join(rootDir, "index.php")
		if _, err := os.Stat(indexFile); os.IsNotExist(err) {
			_ = os.WriteFile(indexFile, []byte("<?php echo 'VidexPulse PHP App ("+safeName+") running on PHP ' . phpversion(); ?>\n"), 0644)
		}
		if startCmd == "" {
			startCmd = fmt.Sprintf("%s -S 127.0.0.1:%d -t %s", phpBin, req.Port, rootDir)
		}

	case "static":
		indexFile := filepath.Join(rootDir, "index.html")
		if _, err := os.Stat(indexFile); os.IsNotExist(err) {
			_ = os.WriteFile(indexFile, []byte("<!doctype html><html><body><h1>VidexPulse Static Site: "+safeName+"</h1></body></html>\n"), 0644)
		}
		if startCmd == "" {
			startCmd = fmt.Sprintf("python3 -m http.server %d --bind 127.0.0.1 --directory %s", req.Port, rootDir)
		}

	default:
		return NativeAppRecord{}, fmt.Errorf("unsupported runtime: %s", req.Runtime)
	}

	unitName := "videxpulse-app-" + safeName + ".service"
	unitContent := fmt.Sprintf(`[Unit]
Description=VidexPulse Native App (%s)
After=network.target

[Service]
Type=simple
WorkingDirectory=%s
Environment=PATH=%s
Environment=PORT=%d
Environment=NODE_ENV=production
ExecStart=/bin/sh -c %q
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, safeName, rootDir, extraPath, req.Port, startCmd)

	if err := os.WriteFile(filepath.Join("/etc/systemd/system", unitName), []byte(unitContent), 0644); err != nil {
		return NativeAppRecord{}, fmt.Errorf("write systemd unit: %w", err)
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	if out, err := exec.Command("systemctl", "enable", "--now", unitName).CombinedOutput(); err != nil {
		return NativeAppRecord{}, fmt.Errorf("start %s failed: %w (%s)", unitName, err, strings.TrimSpace(string(out)))
	}

	_, err := db.Exec(`
		INSERT INTO native_apps (name, runtime, runtime_version, root_dir, port, start_cmd, status)
		VALUES (?, ?, ?, ?, ?, ?, 'running')
		ON CONFLICT(name) DO UPDATE SET
			runtime = excluded.runtime,
			runtime_version = excluded.runtime_version,
			root_dir = excluded.root_dir,
			port = excluded.port,
			start_cmd = excluded.start_cmd,
			status = 'running'
	`, safeName, req.Runtime, rtVer, rootDir, req.Port, startCmd)
	if err != nil {
		return NativeAppRecord{}, err
	}

	return NativeAppRecord{
		Name:           safeName,
		Runtime:        req.Runtime,
		RuntimeVersion: rtVer,
		RootDir:        rootDir,
		Port:           req.Port,
		StartCmd:       startCmd,
		Status:         "running",
	}, nil
}

func ListNativeApps(db *sql.DB) ([]NativeAppRecord, error) {
	rows, err := db.Query(`SELECT id, name, runtime, runtime_version, root_dir, port, start_cmd, status, created_at FROM native_apps ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make([]NativeAppRecord, 0)
	for rows.Next() {
		var a NativeAppRecord
		if err := rows.Scan(&a.ID, &a.Name, &a.Runtime, &a.RuntimeVersion, &a.RootDir, &a.Port, &a.StartCmd, &a.Status, &a.CreatedAt); err == nil {
			res = append(res, a)
		}
	}
	return res, nil
}

func ControlNativeApp(db *sql.DB, name, action string) error {
	unitName := "videxpulse-app-" + sanitizeAppName(name) + ".service"
	switch action {
	case "start", "stop", "restart":
		if out, err := exec.Command("systemctl", action, unitName).CombinedOutput(); err != nil {
			return fmt.Errorf("systemctl %s %s failed: %w (%s)", action, unitName, err, strings.TrimSpace(string(out)))
		}
		newStatus := "running"
		if action == "stop" {
			newStatus = "stopped"
		}
		_, _ = db.Exec(`UPDATE native_apps SET status = ? WHERE name = ?`, newStatus, sanitizeAppName(name))
		return nil
	default:
		return fmt.Errorf("unsupported action: %s", action)
	}
}

// DeleteNativeApp stops/removes the systemd service, vacuums journald logs, deletes the app root inside /var/www/, and removes the DB record.
func DeleteNativeApp(db *sql.DB, name string) error {
	safeName := sanitizeAppName(name)
	if safeName == "" || strings.Contains(safeName, "..") {
		return fmt.Errorf("invalid native app name")
	}
	var rootDir string
	_ = db.QueryRow(`SELECT root_dir FROM native_apps WHERE name = ?`, safeName).Scan(&rootDir)
	if rootDir == "" {
		rootDir = filepath.Join("/var/www", safeName)
	}

	unitName := "videxpulse-app-" + safeName + ".service"
	_ = exec.Command("systemctl", "disable", "--now", unitName).Run()
	_ = os.Remove(filepath.Join("/etc/systemd/system", unitName))
	_ = exec.Command("systemctl", "daemon-reload").Run()
	_ = exec.Command("journalctl", "--rotate").Run()
	_ = exec.Command("journalctl", "--vacuum-time=1s", "-u", unitName).Run()

	cleanRoot := filepath.Clean(rootDir)
	if strings.HasPrefix(cleanRoot, "/var/www/") && cleanRoot != "/var/www" {
		_ = os.RemoveAll(cleanRoot)
	}

	_, err := db.Exec(`DELETE FROM native_apps WHERE name = ?`, safeName)
	return err
}

func NativeAppLogs(name string, lines int) (string, error) {
	if lines <= 0 || lines > 500 {
		lines = 100
	}
	unitName := "videxpulse-app-" + sanitizeAppName(name) + ".service"
	out, err := exec.Command("journalctl", "-u", unitName, "-n", fmt.Sprintf("%d", lines), "--no-pager").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("journalctl failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return string(out), nil
}

func ClearNativeAppLogs(name string) error {
	unitName := "videxpulse-app-" + sanitizeAppName(name) + ".service"
	_ = exec.Command("journalctl", "--rotate").Run()
	_ = exec.Command("journalctl", "--vacuum-time=1s", "-u", unitName).Run()
	return nil
}

func sanitizeAppName(name string) string {
	r := strings.NewReplacer(" ", "-", "/", "-", "..", "-", "_", "-")
	return strings.ToLower(strings.TrimSpace(r.Replace(name)))
}
