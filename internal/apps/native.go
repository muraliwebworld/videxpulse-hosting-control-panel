package apps

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

	// Optional Git clone (strict URL validation + '--' prevents git flag/argument injection)
	if repoURL := strings.TrimSpace(req.RepoURL); repoURL != "" {
		if strings.HasPrefix(repoURL, "-") || (!strings.HasPrefix(repoURL, "https://") && !strings.HasPrefix(repoURL, "http://")) || strings.ContainsAny(repoURL, " \t\r\n\x00") {
			return NativeAppRecord{}, fmt.Errorf("invalid repo_url: must start with https:// or http:// and contain no whitespace")
		}
		if _, err := os.Stat(filepath.Join(rootDir, ".git")); os.IsNotExist(err) {
			cloneCmd := exec.Command("git", "clone", "--depth", "1", "--", repoURL, rootDir)
			cloneCmd.Env = append(os.Environ(), "GIT_ALLOW_PROTOCOL=https:http", "GIT_TERMINAL_PROMPT=0")
			if out, err := cloneCmd.CombinedOutput(); err != nil {
				return NativeAppRecord{}, fmt.Errorf("git clone failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}

	startCmd := strings.TrimSpace(req.StartCmd)
	if startCmd != "" {
		if _, err := validateStartCmd(startCmd); err != nil {
			return NativeAppRecord{}, err
		}
	}
	rtVer := strings.TrimSpace(req.RuntimeVersion)
	if rtVer != "" && !validNativeRuntimeVerRe.MatchString(rtVer) {
		return NativeAppRecord{}, fmt.Errorf("invalid runtime_version %q", rtVer)
	}
	extraPath := "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	phpBin := "php"
	if (req.Runtime == "php" || req.Runtime == "joomla") && rtVer != "" {
		if resolved := resolvePHPBinary(rtVer); resolved != "" {
			phpBin = resolved
			extraPath = filepath.Dir(resolved) + ":" + extraPath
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
			npmCmd := exec.Command("npm", "install", "--omit=dev", "--ignore-scripts")
			npmCmd.Dir = rootDir
			npmCmd.Env = append(os.Environ(), "PATH="+extraPath)
			_ = npmCmd.Run()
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
		if phpBin == "php" {
			if _, err := exec.LookPath("php"); err != nil && req.InstallDeps {
				_ = driver.InstallPackages("php-cli", "php-mysql", "php-xml", "php-mbstring", "php-curl", "php-zip", "unzip")
			}
		}
		indexFile := filepath.Join(rootDir, "index.php")
		if _, err := os.Stat(indexFile); os.IsNotExist(err) {
			zipPath := filepath.Join(rootDir, "joomla.zip")
			const joomlaURL = "https://downloads.joomla.org/cms/joomla5/5-2-2/Joomla_5-2-2-Stable-Full_Package.zip?format=zip"
			if out, err := exec.Command("curl", "-fsSL", "-L", joomlaURL, "-o", zipPath).CombinedOutput(); err != nil {
				return NativeAppRecord{}, fmt.Errorf("joomla download failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			if out, err := exec.Command("unzip", "-oq", zipPath, "-d", rootDir).CombinedOutput(); err != nil {
				_ = os.Remove(zipPath)
				return NativeAppRecord{}, fmt.Errorf("joomla extract failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			_ = os.Remove(zipPath)
		}
		if startCmd == "" {
			startCmd = fmt.Sprintf("%s -S 127.0.0.1:%d -t %s", phpBin, req.Port, rootDir)
		}

	case "php":
		if phpBin == "php" {
			if _, err := exec.LookPath("php"); err != nil && req.InstallDeps {
				_ = driver.InstallPackages("php-cli", "php-mysql", "php-xml", "php-mbstring", "php-curl")
			}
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

	ensureNativeAppUser(rootDir)
	if err := writeNativeAppUnit(safeName, rootDir, extraPath, req.Port, startCmd, false); err != nil {
		return NativeAppRecord{}, err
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
	if safeName == "" || strings.Contains(safeName, "..") || strings.ContainsAny(safeName, "/\\") {
		return fmt.Errorf("invalid native app name")
	}

	unitName := "videxpulse-app-" + safeName + ".service"
	_ = exec.Command("systemctl", "disable", "--now", unitName).Run()
	_ = os.Remove(filepath.Join("/etc/systemd/system", unitName))
	_ = exec.Command("systemctl", "daemon-reload").Run()
	_ = exec.Command("journalctl", "--rotate").Run()
	_ = exec.Command("journalctl", "--vacuum-time=1s", "-u", unitName).Run()

	// Recompute rootDir directly from sanitized safeName rather than trusting the DB column
	cleanRoot := filepath.Clean(filepath.Join("/var/www", safeName))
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

var validNativeRuntimeVerRe = regexp.MustCompile(`^[0-9]{1,3}(\.[0-9]{1,3}){0,2}$`)

func sanitizeAppName(name string) string {
	r := strings.NewReplacer(" ", "-", "/", "-", "..", "-", "_", "-")
	cleaned := strings.ToLower(strings.TrimSpace(r.Replace(name)))
	var b strings.Builder
	for i := 0; i < len(cleaned); i++ {
		c := cleaned[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			b.WriteByte(c)
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = out[:63]
	}
	return out
}

// validateStartCmd checks that start_cmd uses an allow-listed executable prefix
// and contains no shell metacharacters or control characters (V9-15).
func validateStartCmd(startCmd string) ([]string, error) {
	trimmed := strings.TrimSpace(startCmd)
	if trimmed == "" {
		return nil, fmt.Errorf("start command cannot be empty")
	}
	for _, bad := range []string{";", "|", "&", "`", "$(", "${", "<", ">", "\n", "\r", "\x00"} {
		if strings.Contains(trimmed, bad) {
			return nil, fmt.Errorf("start command contains disallowed shell operator %q", bad)
		}
	}
	fields := strings.Fields(trimmed)
	if len(fields) == 0 {
		return nil, fmt.Errorf("start command cannot be empty")
	}
	bin := fields[0]
	base := filepath.Base(bin)
	allowedBase := base == "node" || base == "npm" || base == "npx" || base == "python3" ||
		base == "php" || regexp.MustCompile(`^php[89]\.\d+$`).MatchString(base)
	if !allowedBase {
		return nil, fmt.Errorf("executable %q is not in native app allow-list (node, npm, npx, php, python3)", bin)
	}
	if filepath.IsAbs(bin) {
		clean := filepath.Clean(bin)
		allowedDir := strings.HasPrefix(clean, phpInstallBase+"/") ||
			strings.HasPrefix(clean, nodeInstallBase+"/") ||
			strings.HasPrefix(clean, "/usr/bin/") ||
			strings.HasPrefix(clean, "/usr/local/bin/")
		if !allowedDir {
			return nil, fmt.Errorf("executable path %q is outside allowed runtime directories", bin)
		}
	}
	return fields, nil
}

func resolveExecStart(startCmd, extraPath string) (string, error) {
	fields, err := validateStartCmd(startCmd)
	if err != nil {
		return "", err
	}
	bin := fields[0]
	if !filepath.IsAbs(bin) {
		for _, dir := range strings.Split(extraPath, ":") {
			if dir == "" {
				continue
			}
			cand := filepath.Join(dir, bin)
			if info, sErr := os.Stat(cand); sErr == nil && !info.IsDir() {
				bin = cand
				break
			}
		}
		if !filepath.IsAbs(bin) {
			if lp, lErr := exec.LookPath(bin); lErr == nil {
				bin = lp
			} else {
				// Fallback standard system path for systemd ExecStart absolute path requirement
				bin = filepath.Join("/usr/bin", bin)
			}
		}
	}
	fields[0] = bin
	return strings.Join(fields, " "), nil
}

func isSafeNativeAppRoot(rootDir string) (string, bool) {
	clean := filepath.Clean(rootDir)
	if !strings.HasPrefix(clean, "/var/www/") || clean == "/var/www" {
		return "", false
	}
	return clean, true
}

func ensureNativeAppUser(rootDir string) {
	clean, ok := isSafeNativeAppRoot(rootDir)
	if !ok {
		return
	}
	if err := exec.Command("id", "vxpanel-app").Run(); err != nil {
		_ = exec.Command("useradd", "--system", "--no-create-home", "--shell", "/usr/sbin/nologin", "vxpanel-app").Run()
	}
	_ = exec.Command("chown", "-R", "vxpanel-app:vxpanel-app", clean).Run()
}

func writeNativeAppUnit(safeName, rootDir, extraPath string, port int, startCmd string, restart bool) error {
	execStart, err := resolveExecStart(startCmd, extraPath)
	if err != nil {
		return err
	}
	unitName := "videxpulse-app-" + safeName + ".service"
	unitContent := fmt.Sprintf(`[Unit]
Description=VidexPulse Native App (%s)
After=network.target

[Service]
Type=simple
User=vxpanel-app
Group=vxpanel-app
WorkingDirectory=%s
Environment=PATH=%s
Environment=PORT=%d
Environment=NODE_ENV=production
ExecStart=%s
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ReadWritePaths=%s
Restart=always
RestartSec=3

[Install]
WantedBy=multi-user.target
`, safeName, rootDir, extraPath, port, execStart, rootDir)

	if err := os.WriteFile(filepath.Join("/etc/systemd/system", unitName), []byte(unitContent), 0644); err != nil {
		return fmt.Errorf("write systemd unit: %w", err)
	}
	_ = exec.Command("systemctl", "daemon-reload").Run()
	action := "enable"
	args := []string{"enable", "--now", unitName}
	if restart {
		action = "restart"
		args = []string{"restart", unitName}
	}
	if out, err := exec.Command("systemctl", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s %s failed: %w (%s)", action, unitName, err, strings.TrimSpace(string(out)))
	}
	return nil
}

// UpdateNativeAppRuntime switches the compatible PHP or Node.js version for an existing
// native app (website) and restarts its systemd service with the selected runtime binary.
func UpdateNativeAppRuntime(db *sql.DB, name, runtimeVersion string) (NativeAppRecord, error) {
	safeName := sanitizeAppName(name)
	if safeName == "" {
		return NativeAppRecord{}, fmt.Errorf("valid app name is required")
	}
	rtVer := strings.TrimSpace(runtimeVersion)

	var rec NativeAppRecord
	err := db.QueryRow(
		`SELECT id, name, runtime, runtime_version, root_dir, port, start_cmd, status, created_at FROM native_apps WHERE name = ?`,
		safeName,
	).Scan(&rec.ID, &rec.Name, &rec.Runtime, &rec.RuntimeVersion, &rec.RootDir, &rec.Port, &rec.StartCmd, &rec.Status, &rec.CreatedAt)
	if err != nil {
		return NativeAppRecord{}, fmt.Errorf("native app %q not found: %w", safeName, err)
	}
	if rec.Runtime == "static" {
		return NativeAppRecord{}, fmt.Errorf("static apps do not use a PHP or Node.js runtime version")
	}
	if _, err := validateStartCmd(rec.StartCmd); err != nil {
		return NativeAppRecord{}, fmt.Errorf("stored start_cmd for %q is no longer valid: %w", safeName, err)
	}
	appRoot := filepath.Join("/var/www", safeName)

	extraPath := "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"
	newStartCmd := rec.StartCmd

	switch rec.Runtime {
	case "php", "joomla":
		phpBin := "php"
		if rtVer != "" {
			if !regexp.MustCompile(`^[89]\.\d+$`).MatchString(rtVer) {
				return NativeAppRecord{}, fmt.Errorf("invalid PHP version: %s", rtVer)
			}
			resolved := resolvePHPBinary(rtVer)
			if resolved == "" {
				return NativeAppRecord{}, fmt.Errorf("PHP %s is not installed yet; install it from Runtime Versions first", rtVer)
			}
			phpBin = resolved
			extraPath = filepath.Dir(resolved) + ":" + extraPath
		}
		// If start_cmd uses PHP's built-in server (-S 127.0.0.1:<port> -t <rootDir>), update binary path
		if strings.Contains(newStartCmd, fmt.Sprintf("-S 127.0.0.1:%d", rec.Port)) {
			newStartCmd = fmt.Sprintf("%s -S 127.0.0.1:%d -t %s", phpBin, rec.Port, appRoot)
		}
	case "nodejs":
		if rtVer != "" {
			if !regexp.MustCompile(`^\d+(\.\d+){0,2}$`).MatchString(rtVer) {
				return NativeAppRecord{}, fmt.Errorf("invalid Node.js version: %s", rtVer)
			}
			nodeBinDir := filepath.Join(nodeInstallBase, "v"+strings.Split(rtVer, ".")[0], "bin")
			if _, sErr := os.Stat(nodeBinDir); sErr != nil {
				return NativeAppRecord{}, fmt.Errorf("Node.js v%s is not installed yet; install it from Runtime Versions first", rtVer)
			}
			extraPath = nodeBinDir + ":" + extraPath
		}
	default:
		return NativeAppRecord{}, fmt.Errorf("unsupported runtime: %s", rec.Runtime)
	}

	ensureNativeAppUser(appRoot)
	if err := writeNativeAppUnit(safeName, appRoot, extraPath, rec.Port, newStartCmd, true); err != nil {
		return NativeAppRecord{}, err
	}

	if _, err := db.Exec(
		`UPDATE native_apps SET runtime_version = ?, start_cmd = ?, status = 'running' WHERE name = ?`,
		rtVer, newStartCmd, safeName,
	); err != nil {
		return NativeAppRecord{}, fmt.Errorf("update native_apps: %w", err)
	}
	rec.RuntimeVersion = rtVer
	rec.StartCmd = newStartCmd
	rec.Status = "running"
	return rec, nil
}
