package osdriver

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

type DistroInfo struct {
	ID         string `json:"id"`          // "ubuntu" or "almalinux"
	Family     string `json:"family"`      // "debian" or "rhel"
	PrettyName string `json:"pretty_name"`
	Version    string `json:"version"`
}

type OSDriver interface {
	Info() DistroInfo
	InstallPackages(pkgs ...string) error
	AllowPort(port int, proto string) error
	DenyPort(port int, proto string) error
	BlockIP(ip string, reason string) error
	ManageService(name string, action string) error // start, stop, restart, reload, enable, disable
	ServiceStatus(name string) (string, error)
}

// NewDriver auto-detects the Linux distribution from /etc/os-release and returns the matching OSDriver.
func NewDriver() (OSDriver, error) {
	info, err := detectOSRelease()
	if err != nil {
		return nil, err
	}

	switch info.ID {
	case "ubuntu", "debian":
		info.Family = "debian"
		return &UbuntuDriver{info: info}, nil
	case "almalinux", "rocky", "rhel":
		info.Family = "rhel"
		return &AlmaLinuxDriver{info: info}, nil
	default:
		return nil, fmt.Errorf("unsupported OS distribution: %s", info.ID)
	}
}

func detectOSRelease() (DistroInfo, error) {
	f, err := os.Open("/etc/os-release")
	if err != nil {
		return DistroInfo{}, fmt.Errorf("open /etc/os-release: %w", err)
	}
	defer f.Close()

	var info DistroInfo
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "ID=") {
			info.ID = strings.Trim(strings.TrimPrefix(line, "ID="), `"`)
		} else if strings.HasPrefix(line, "PRETTY_NAME=") {
			info.PrettyName = strings.Trim(strings.TrimPrefix(line, "PRETTY_NAME="), `"`)
		} else if strings.HasPrefix(line, "VERSION_ID=") {
			info.Version = strings.Trim(strings.TrimPrefix(line, "VERSION_ID="), `"`)
		}
	}
	return info, scanner.Err()
}

// runCmd executes a system command safely without shell interpolation.
func runCmd(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("%s %v failed: %w (stderr: %s)", name, args, err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(out.String()), nil
}
