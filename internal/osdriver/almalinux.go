package osdriver

import (
	"fmt"
	"os/exec"
)

type AlmaLinuxDriver struct {
	info DistroInfo
}

func (a *AlmaLinuxDriver) Info() DistroInfo {
	return a.info
}

func (a *AlmaLinuxDriver) InstallPackages(pkgs ...string) error {
	if len(pkgs) == 0 {
		return nil
	}
	args := append([]string{"install", "-y", "-q"}, pkgs...)
	_, err := runCmd("dnf", args...)
	return err
}

func (a *AlmaLinuxDriver) AllowPort(port int, proto string) error {
	rule := fmt.Sprintf("%d/%s", port, proto)
	if _, err := runCmd("firewall-cmd", "--permanent", "--add-port="+rule); err != nil {
		return err
	}
	_, err := runCmd("firewall-cmd", "--reload")
	return err
}

func (a *AlmaLinuxDriver) DenyPort(port int, proto string) error {
	rule := fmt.Sprintf("%d/%s", port, proto)
	if _, err := runCmd("firewall-cmd", "--permanent", "--remove-port="+rule); err != nil {
		return err
	}
	_, err := runCmd("firewall-cmd", "--reload")
	return err
}

func (a *AlmaLinuxDriver) BlockIP(ip string, reason string) error {
	if _, err := exec.LookPath("cscli"); err == nil {
		_, err := runCmd("cscli", "decisions", "add", "--ip", ip, "--reason", reason, "--duration", "24h")
		return err
	}
	richRule := fmt.Sprintf(`rule family="ipv4" source address="%s" reject`, ip)
	if _, err := runCmd("firewall-cmd", "--permanent", "--add-rich-rule="+richRule); err != nil {
		return err
	}
	_, err := runCmd("firewall-cmd", "--reload")
	return err
}

func (a *AlmaLinuxDriver) ManageService(name string, action string) error {
	switch action {
	case "start", "stop", "restart", "reload", "enable", "disable":
		if (name == "caddy" || name == "nginx") && (action == "start" || action == "restart") {
			_ = a.EnsureProxySELinux()
		}
		_, err := runCmd("systemctl", action, name)
		return err
	default:
		return fmt.Errorf("invalid systemd action: %s", action)
	}
}

func (a *AlmaLinuxDriver) ServiceStatus(name string) (string, error) {
	out, err := runCmd("systemctl", "is-active", name)
	if err != nil {
		return "inactive", nil
	}
	return out, nil
}

// EnsureProxySELinux guarantees reverse proxies can forward traffic to local containers/ports.
func (a *AlmaLinuxDriver) EnsureProxySELinux() error {
	if _, err := exec.LookPath("setsebool"); err != nil {
		return nil
	}
	_, err := runCmd("setsebool", "-P", "httpd_can_network_connect", "1")
	return err
}
