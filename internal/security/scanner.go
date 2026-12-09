package security

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

type ScanFinding struct {
	Category string `json:"category"` // "os-updates", "docker", "ssh", "firewall", "ssl"
	Severity string `json:"severity"` // "critical", "warning", "info"
	Title    string `json:"title"`
	Details  string `json:"details"`
	FixHint  string `json:"fix_hint,omitempty"`
}

type ScanReport struct {
	ScannedAt          string        `json:"scanned_at"`
	UpgradablePackages []string      `json:"upgradable_packages"`
	DockerImages       []string      `json:"docker_images"`
	TrivyAvailable     bool          `json:"trivy_available"`
	Findings           []ScanFinding `json:"findings"`
}

func findTrivy() (string, bool) {
	if p, err := exec.LookPath("trivy"); err == nil && p != "" {
		return p, true
	}
	for _, candidate := range []string{"/usr/local/bin/trivy", "/usr/bin/trivy"} {
		if st, err := os.Stat(candidate); err == nil && !st.IsDir() {
			return candidate, true
		}
	}
	return "", false
}

// IsTrivyInstalled reports whether the trivy binary is available on the host.
func IsTrivyInstalled() bool {
	_, ok := findTrivy()
	return ok
}

// RunVulnerabilityScan inspects OS package updates, SSH/firewall posture, and Docker images (using trivy if installed).
func RunVulnerabilityScan(db *sql.DB, osFamily string) ScanReport {
	report := ScanReport{
		ScannedAt: time.Now().UTC().Format(time.RFC3339),
	}

	// 1. OS Pending Updates
	osCtx, osCancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer osCancel()
	if osFamily == "rhel" {
		out, _ := exec.CommandContext(osCtx, "dnf", "check-update", "-q").CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if t != "" && !strings.HasPrefix(t, "Last metadata") {
				report.UpgradablePackages = append(report.UpgradablePackages, t)
			}
		}
	} else {
		out, _ := exec.CommandContext(osCtx, "apt", "list", "--upgradable").CombinedOutput()
		for _, line := range strings.Split(string(out), "\n") {
			t := strings.TrimSpace(line)
			if t != "" && !strings.HasPrefix(t, "Listing...") && strings.Contains(t, "/") {
				report.UpgradablePackages = append(report.UpgradablePackages, t)
			}
		}
	}
	if len(report.UpgradablePackages) > 0 {
		report.Findings = append(report.Findings, ScanFinding{
			Category: "os-updates",
			Severity: "warning",
			Title:    fmt.Sprintf("%d OS packages have pending updates", len(report.UpgradablePackages)),
			Details:  "Keeping system packages up to date patches known kernel & OpenSSL CVEs.",
			FixHint:  "sudo apt update && sudo apt upgrade -y (or sudo dnf upgrade -y)",
		})
	} else {
		report.Findings = append(report.Findings, ScanFinding{
			Category: "os-updates",
			Severity: "info",
			Title:    "OS packages are up to date",
			Details:  "No pending package updates detected.",
		})
	}

	// 2. SSH Hardening Check
	if sshSt, err := GetSSHStatus(); err == nil && sshSt.PasswordAuth {
		report.Findings = append(report.Findings, ScanFinding{
			Category: "ssh",
			Severity: "warning",
			Title:    "SSH PasswordAuthentication is enabled",
			Details:  "Password-based SSH logins are more vulnerable to brute-force attacks than SSH keys.",
			FixHint:  "Disable PasswordAuthentication in sshd_config after adding your SSH key.",
		})
	}

	// 3. CrowdSec Check
	if _, err := exec.LookPath("cscli"); err != nil {
		report.Findings = append(report.Findings, ScanFinding{
			Category: "firewall",
			Severity: "critical",
			Title:    "CrowdSec IPS not detected",
			Details:  "CrowdSec provides collaborative IP threat intelligence and automated banning.",
			FixHint:  "Install CrowdSec via scripts/install.sh",
		})
	}

	// 4. Docker Images & Optional Trivy Scan
	imgOut, err := exec.Command("docker", "ps", "--format", "{{.Image}}").CombinedOutput()
	if err == nil {
		seen := make(map[string]bool)
		for _, img := range strings.Split(string(imgOut), "\n") {
			img = strings.TrimSpace(img)
			if img != "" && !seen[img] {
				seen[img] = true
				report.DockerImages = append(report.DockerImages, img)
			}
		}
	}

	if trivyBin, ok := findTrivy(); ok {
		report.TrivyAvailable = true
		for _, img := range report.DockerImages {
			tCtx, tCancel := context.WithTimeout(context.Background(), 90*time.Second)
			out, err := exec.CommandContext(tCtx, trivyBin, "image", "--severity", "HIGH,CRITICAL", "--quiet", "--format", "table", img).CombinedOutput()
			tCancel()
			text := strings.TrimSpace(string(out))
			if tCtx.Err() == context.DeadlineExceeded {
				report.Findings = append(report.Findings, ScanFinding{
					Category: "docker",
					Severity: "warning",
					Title:    fmt.Sprintf("Trivy scan timed out for %s", img),
					Details:  "Trivy took longer than 90s (usually while downloading the initial vulnerability DB). Try running the scan again.",
					FixHint:  "trivy image --download-db-only",
				})
				continue
			}
			if err != nil {
				report.Findings = append(report.Findings, ScanFinding{
					Category: "docker",
					Severity: "warning",
					Title:    fmt.Sprintf("Trivy scan failed for %s", img),
					Details:  truncate(text, 400),
				})
				continue
			}
			if text != "" && strings.Contains(text, "Total:") {
				sev := "info"
				if !strings.Contains(text, "Total: 0") {
					sev = "critical"
				}
				report.Findings = append(report.Findings, ScanFinding{
					Category: "docker",
					Severity: sev,
					Title:    fmt.Sprintf("Trivy CVE scan for %s", img),
					Details:  truncate(text, 3000),
					FixHint:  "Pull the latest image tag and restart the stack (or run: trivy image --ignore-unfixed " + img + " to check fixable CVEs).",
				})
			}
		}
	} else if len(report.DockerImages) > 0 {
		report.Findings = append(report.Findings, ScanFinding{
			Category: "docker",
			Severity: "info",
			Title:    fmt.Sprintf("%d running container images (Trivy not installed)", len(report.DockerImages)),
			Details:  "Install 'trivy' on the host for deep container CVE scanning, or pull latest tags periodically.",
			FixHint:  "sudo snap install trivy  # or install via apt/dnf",
		})
	}

	return report
}

func truncate(s string, maxRunes int) string {
	runes := []rune(s)
	if len(runes) <= maxRunes {
		return s
	}
	return string(runes[:maxRunes]) + "..."
}

// InstallTrivy installs the official Aqua Security Trivy binary into /usr/local/bin.
func InstallTrivy() error {
	if IsTrivyInstalled() {
		return nil
	}
	cmd := exec.Command("sh", "-c", "curl -sfL https://raw.githubusercontent.com/aquasecurity/trivy/main/contrib/install.sh | sh -s -- -b /usr/local/bin")
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("install trivy failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}
