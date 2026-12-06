package security

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

type SSHConfigStatus struct {
	PasswordAuth bool `json:"password_auth"`
	Port         int  `json:"port"`
}

const sshdConfigPath = "/etc/ssh/sshd_config"

// GetSSHStatus reads current SSH daemon settings from /etc/ssh/sshd_config.
func GetSSHStatus() (SSHConfigStatus, error) {
	status := SSHConfigStatus{PasswordAuth: true, Port: 22}
	raw, err := os.ReadFile(sshdConfigPath)
	if err != nil {
		return status, err
	}
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 {
			continue
		}
		switch strings.ToLower(fields[0]) {
		case "port":
			if p, err := strconv.Atoi(fields[1]); err == nil && p > 0 {
				status.Port = p
			}
		case "passwordauthentication":
			status.PasswordAuth = strings.EqualFold(fields[1], "yes")
		}
	}
	return status, nil
}

// HardenSSH updates PasswordAuthentication and/or Port in sshd_config, validates with sshd -t, and reloads sshd.
func HardenSSH(disablePasswordAuth bool, port int) error {
	raw, err := os.ReadFile(sshdConfigPath)
	if err != nil {
		return fmt.Errorf("read sshd_config: %w", err)
	}
	backupPath := sshdConfigPath + ".vxbak"
	if err := os.WriteFile(backupPath, raw, 0600); err != nil {
		return fmt.Errorf("backup sshd_config: %w", err)
	}

	content := string(raw)
	pwVal := "yes"
	if disablePasswordAuth {
		pwVal = "no"
	}
	content = upsertSSHDirective(content, "PasswordAuthentication", pwVal)
	if port > 0 && port <= 65535 {
		content = upsertSSHDirective(content, "Port", strconv.Itoa(port))
	}

	if err := os.WriteFile(sshdConfigPath, []byte(content), 0600); err != nil {
		return fmt.Errorf("write sshd_config: %w", err)
	}

	if out, err := exec.Command("sshd", "-t").CombinedOutput(); err != nil {
		_ = os.WriteFile(sshdConfigPath, raw, 0600)
		return fmt.Errorf("sshd -t validation failed (rolled back): %w (%s)", err, strings.TrimSpace(string(out)))
	}

	_ = os.Remove(backupPath)
	_ = exec.Command("systemctl", "reload", "sshd").Run()
	_ = exec.Command("systemctl", "reload", "ssh").Run()
	return nil
}

func upsertSSHDirective(content, key, val string) string {
	re := regexp.MustCompile(`(?im)^#?\s*` + regexp.QuoteMeta(key) + `\s+.*$`)
	line := key + " " + val
	if re.MatchString(content) {
		return re.ReplaceAllString(content, line)
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	return content + line + "\n"
}
