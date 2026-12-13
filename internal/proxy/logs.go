package proxy

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ReadSiteLogs returns the last N lines of access or error logs for a site.
func ReadSiteLogs(domain, engine, logType string, lines int) (string, error) {
	if lines <= 0 || lines > 500 {
		lines = 100
	}
	if logType != "error" {
		logType = "access"
	}

	if engine == string(EngineNginx) {
		safeName := sanitizeDomainFilename(domain)
		logPath := filepath.Join("/var/log/nginx", fmt.Sprintf("%s.%s.log", safeName, logType))
		out, err := exec.Command("tail", "-n", fmt.Sprintf("%d", lines), logPath).CombinedOutput()
		if err != nil {
			if os.IsNotExist(err) || strings.Contains(string(out), "No such file") {
				return fmt.Sprintf("No %s log entries yet for %s (%s)", logType, domain, logPath), nil
			}
			return "", fmt.Errorf("tail %s: %w (%s)", logPath, err, strings.TrimSpace(string(out)))
		}
		return string(out), nil
	}

	// Caddy logs via systemd journald, filtered by domain when present
	out, err := exec.Command("journalctl", "-u", "caddy", "-n", fmt.Sprintf("%d", lines*2), "--no-pager").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("journalctl caddy: %w", err)
	}
	var filtered []string
	for _, line := range strings.Split(string(out), "\n") {
		if domain == "" || strings.Contains(line, domain) {
			if logType == "error" && !strings.Contains(strings.ToLower(line), "error") && !strings.Contains(line, "502") && !strings.Contains(line, "500") {
				continue
			}
			filtered = append(filtered, line)
		}
	}
	if len(filtered) == 0 {
		return fmt.Sprintf("No matching Caddy %s log lines for %s in recent journal.", logType, domain), nil
	}
	if len(filtered) > lines {
		filtered = filtered[len(filtered)-lines:]
	}
	return strings.Join(filtered, "\n"), nil
}

// ClearSiteLogs permanently truncates Nginx site log files or vacuums Caddy journal logs.
func ClearSiteLogs(domain, engine, logType string) error {
	if logType != "error" {
		logType = "access"
	}
	if engine == string(EngineNginx) {
		safeName := sanitizeDomainFilename(domain)
		logPath := filepath.Join("/var/log/nginx", fmt.Sprintf("%s.%s.log", safeName, logType))
		if _, err := os.Stat(logPath); os.IsNotExist(err) {
			return nil
		}
		return os.Truncate(logPath, 0)
	}
	_ = exec.Command("journalctl", "--rotate").Run()
	_ = exec.Command("journalctl", "--vacuum-time=1s", "-u", "caddy").Run()
	return nil
}
