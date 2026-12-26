package security

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var trivyInstallMu sync.Mutex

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

// InstallTrivy installs a pinned Aqua Security Trivy release into /usr/local/bin with SHA-256 verification.
func InstallTrivy() error {
	if IsTrivyInstalled() {
		return nil
	}
	const trivyVer = "0.69.3"
	trivyInstallMu.Lock()
	defer trivyInstallMu.Unlock()

	arch := "64bit"
	if runtime.GOARCH == "arm64" {
		arch = "ARM64"
	}
	tarName := fmt.Sprintf("trivy_%s_Linux-%s.tar.gz", trivyVer, arch)
	baseURL := fmt.Sprintf("https://github.com/aquasecurity/trivy/releases/download/v%s", trivyVer)
	client := &http.Client{
		Timeout: 120 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return fmt.Errorf("stopped after 5 redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("refusing non-HTTPS redirect to %s", req.URL.Scheme)
			}
			return nil
		},
	}

	csResp, err := client.Get(fmt.Sprintf("%s/trivy_%s_checksums.txt", baseURL, trivyVer))
	if err != nil {
		return fmt.Errorf("download trivy checksums: %w", err)
	}
	defer csResp.Body.Close()
	if csResp.StatusCode != http.StatusOK {
		return fmt.Errorf("trivy checksums returned HTTP %d", csResp.StatusCode)
	}
	csBody, err := io.ReadAll(io.LimitReader(csResp.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("read trivy checksums: %w", err)
	}
	expectedSHA := ""
	for _, line := range strings.Split(string(csBody), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Base(fields[1]) == tarName {
			expectedSHA = strings.ToLower(fields[0])
			break
		}
	}
	if len(expectedSHA) != 64 {
		return fmt.Errorf("expected SHA-256 for %s not found in checksums", tarName)
	}

	resp, err := client.Get(baseURL + "/" + tarName)
	if err != nil {
		return fmt.Errorf("download trivy archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("trivy archive returned HTTP %d", resp.StatusCode)
	}

	tmpTar, err := os.CreateTemp("", "trivy-*.tar.gz")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpTarPath := tmpTar.Name()
	defer os.Remove(tmpTarPath)

	const maxTrivyArchive = 256 << 20
	hasher := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmpTar, hasher), io.LimitReader(resp.Body, maxTrivyArchive+1))
	tmpTar.Close()
	if err != nil {
		return fmt.Errorf("write trivy archive: %w", err)
	}
	if n > maxTrivyArchive {
		return fmt.Errorf("trivy archive exceeds max allowed size")
	}

	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA) {
		return fmt.Errorf("trivy SHA-256 mismatch (expected %s, got %s)", expectedSHA, gotSHA)
	}

	f, err := os.Open(tmpTarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.Base(hdr.Name) == "trivy" && hdr.Typeflag == tar.TypeReg {
			out, err := os.CreateTemp("/usr/local/bin", "trivy.new-*")
			if err != nil {
				return err
			}
			tmpBin := out.Name()
			if _, err := io.Copy(out, io.LimitReader(tr, 256<<20)); err != nil {
				out.Close()
				_ = os.Remove(tmpBin)
				return err
			}
			_ = out.Chmod(0755)
			_ = out.Sync()
			if err := out.Close(); err != nil {
				_ = os.Remove(tmpBin)
				return err
			}
			return os.Rename(tmpBin, "/usr/local/bin/trivy")
		}
	}
	return fmt.Errorf("trivy binary not found in archive")
}
