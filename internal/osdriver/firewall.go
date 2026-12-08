package osdriver

import "os/exec"

// FirewallStatus returns the raw active firewall rules output for UFW or Firewalld.
func FirewallStatus(family string) (string, error) {
	if family == "rhel" {
		out, err := exec.Command("firewall-cmd", "--list-all").CombinedOutput()
		return string(out), err
	}
	out, err := exec.Command("ufw", "status", "numbered").CombinedOutput()
	return string(out), err
}
