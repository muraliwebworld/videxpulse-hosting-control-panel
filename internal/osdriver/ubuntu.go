package osdriver

import (
	"fmt"
	"os/exec"
	"strconv"
)

type UbuntuDriver struct {
	info DistroInfo
}

func (u *UbuntuDriver) Info() DistroInfo {
	return u.info
}

func (u *UbuntuDriver) InstallPackages(pkgs ...string) error {
	if len(pkgs) == 0 {
		return nil
	}
	if _, err := runCmd("apt-get", "update", "-qq"); err != nil {
		return err
	}
	args := append([]string{"install", "-y", "-qq"}, pkgs...)
	cmd := exec.Command("apt-get", args...)
	cmd.Env = append(cmd.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("apt-get install failed: %w (%s)", err, string(out))
	}
	return nil
}

func (u *UbuntuDriver) AllowPort(port int, proto string) error {
	rule := fmt.Sprintf("%d/%s", port, proto)
	_, err := runCmd("ufw", "allow", rule)
	return err
}

func (u *UbuntuDriver) DenyPort(port int, proto string) error {
	rule := fmt.Sprintf("%d/%s", port, proto)
	_, err := runCmd("ufw", "delete", "allow", rule)
	return err
}

func (u *UbuntuDriver) BlockIP(ip string, reason string) error {
	// Prefer CrowdSec decision engine if installed; fallback to UFW prepend deny
	if _, err := exec.LookPath("cscli"); err == nil {
		_, err := runCmd("cscli", "decisions", "add", "--ip", ip, "--reason", reason, "--duration", "24h")
		return err
	}
	_, err := runCmd("ufw", "insert", "1", "deny", "from", ip, "to", "any")
	return err
}

func (u *UbuntuDriver) ManageService(name string, action string) error {
	switch action {
	case "start", "stop", "restart", "reload", "enable", "disable":
		_, err := runCmd("systemctl", action, name)
		return err
	default:
		return fmt.Errorf("invalid systemd action: %s", action)
	}
}

func (u *UbuntuDriver) ServiceStatus(name string) (string, error) {
	out, err := runCmd("systemctl", "is-active", name)
	if err != nil {
		return "inactive", nil
	}
	return out, nil
}

var _ = strconv.Itoa // keep import clean if extended
