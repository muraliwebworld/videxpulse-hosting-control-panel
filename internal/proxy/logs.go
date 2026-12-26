package proxy

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// ReadSiteLogs returns the last N lines of access or error logs for a site.
// Opens Nginx log files directly with O_NOFOLLOW + IsRegular() to prevent symlink attacks.
func ReadSiteLogs(domain, engine, logType string, lines int) (string, error) {
	if lines <= 0 || lines > 500 {
		lines = 100
	}
	if logType != "error" {
		logType = "access"
	}

	if engine == string(EngineNginx) {
		safeName := SanitizeDomainFilename(domain)
		logPath := filepath.Join("/var/log/nginx", fmt.Sprintf("%s.%s.log", safeName, logType))
		return readTailNoFollow(logPath, lines, domain, logType)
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

func readTailNoFollow(logPath string, lines int, domain, logType string) (string, error) {
	f, err := os.OpenFile(logPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Sprintf("No %s log entries yet for %s (%s)", logType, domain, logPath), nil
		}
		return "", fmt.Errorf("open %s: %w", logPath, err)
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", fmt.Errorf("refusing to read non-regular log file %s", logPath)
	}
	// Read at most the last 512 KB to avoid loading huge logs into memory.
	const maxRead = 512 * 1024
	if fi.Size() > maxRead {
		if _, err := f.Seek(fi.Size()-maxRead, io.SeekStart); err != nil {
			return "", err
		}
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxRead))
	if err != nil {
		return "", err
	}
	all := strings.Split(strings.TrimRight(string(raw), "\n"), "\n")
	if len(all) > lines {
		all = all[len(all)-lines:]
	}
	return strings.Join(all, "\n"), nil
}

// ClearSiteLogs permanently truncates Nginx site log files safely (O_NOFOLLOW).
// Journald-backed Caddy logs cannot be cleared per-site without vacuuming host-wide security journals.
func ClearSiteLogs(domain, engine, logType string) error {
	if logType != "error" {
		logType = "access"
	}
	if engine == string(EngineNginx) {
		safeName := SanitizeDomainFilename(domain)
		logPath := filepath.Join("/var/log/nginx", fmt.Sprintf("%s.%s.log", safeName, logType))
		f, err := os.OpenFile(logPath, os.O_WRONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return fmt.Errorf("open %s for truncate: %w", logPath, err)
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil {
			return err
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("refusing to truncate non-regular log file %s", logPath)
		}
		return f.Truncate(0)
	}
	return fmt.Errorf("Caddy logs are stored in systemd journald and cannot be cleared per-site without affecting system journals")
}
