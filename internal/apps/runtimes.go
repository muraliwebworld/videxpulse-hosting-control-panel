package apps

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

type RuntimeInfo struct {
	Language         string `json:"language"`                    // "php" or "nodejs"
	Version          string `json:"version"`                     // e.g. "8.3", "8.6", "22", "26"
	LatestPatch      string `json:"latest_patch"`                // e.g. "8.5.14", "26.14.0"
	InstalledVersion string `json:"installed_version,omitempty"` // e.g. "8.5.13", "26.13.0"
	UpgradeAvailable bool   `json:"upgrade_available"`
	Installed        bool   `json:"installed"`
	Active           bool   `json:"active"`
	Path             string `json:"path,omitempty"`
}

// isOlderVersion returns true if installed semver is strictly less than latest semver.
func isOlderVersion(installed, latest string) bool {
	if installed == "" || latest == "" || installed == latest {
		return false
	}
	parse := func(v string) []int {
		v = strings.SplitN(strings.TrimPrefix(strings.TrimSpace(v), "v"), "-", 2)[0]
		parts := strings.Split(v, ".")
		nums := make([]int, len(parts))
		for i, p := range parts {
			nums[i], _ = strconv.Atoi(p)
		}
		return nums
	}
	a, b := parse(installed), parse(latest)
	maxLen := len(a)
	if len(b) > maxLen {
		maxLen = len(b)
	}
	for i := 0; i < maxLen; i++ {
		var ai, bi int
		if i < len(a) {
			ai = a[i]
		}
		if i < len(b) {
			bi = b[i]
		}
		if ai < bi {
			return true
		}
		if ai > bi {
			return false
		}
	}
	return false
}

const (
	nodeInstallBase = "/usr/local/vxpanel/node"
	phpInstallBase  = "/usr/local/vxpanel/php"
)

// resolvePHPBinary returns the isolated Plesk-style PHP CLI binary path if installed,
// falling back to /usr/bin/php<version> if present on the host.
func resolvePHPBinary(version string) string {
	if version == "" {
		return ""
	}
	isolated := filepath.Join(phpInstallBase, version, "bin", "php")
	if _, err := os.Stat(isolated); err == nil {
		return isolated
	}
	sysBin := "/usr/bin/php" + version
	if _, err := os.Stat(sysBin); err == nil {
		return sysBin
	}
	return ""
}

func ListRuntimes() []RuntimeInfo {
	var out []RuntimeInfo
	out = append(out, listPHPVersions()...)
	out = append(out, listNodeVersions()...)
	return out
}

func fetchLatestPHPReleases() map[string]string {
	// Supported non-EOL PHP branches (8.2 removed as EOL)
	latest := map[string]string{
		"8.3": "8.3.38",
		"8.4": "8.4.29",
		"8.5": "8.5.14",
		"8.6": "8.6.1",
	}
	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get("https://endoflife.date/api/php.json")
	if err != nil {
		return latest
	}
	defer resp.Body.Close()

	var entries []struct {
		Cycle  string `json:"cycle"`
		Latest string `json:"latest"`
		EOL    any    `json:"eol"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return latest
	}
	today := time.Now().UTC().Format("2006-01-02")
	for _, e := range entries {
		cycle := strings.TrimSpace(e.Cycle)
		parts := strings.Split(cycle, ".")
		if len(parts) != 2 {
			continue
		}
		maj, err1 := strconv.Atoi(parts[0])
		min, err2 := strconv.Atoi(parts[1])
		if err1 != nil || err2 != nil || maj < 8 || (maj == 8 && min < 3) {
			continue
		}
		// Skip cycles that are already EOL
		if b, ok := e.EOL.(bool); ok && b {
			continue
		}
		if s, ok := e.EOL.(string); ok && s != "" && s <= today {
			continue
		}
		if strings.TrimSpace(e.Latest) != "" {
			latest[cycle] = strings.TrimSpace(e.Latest)
		}
	}
	return latest
}

func listPHPVersions() []RuntimeInfo {
	latestMap := fetchLatestPHPReleases()
	verSet := map[string]bool{}
	for k := range latestMap {
		verSet[k] = true
	}
	re := regexp.MustCompile(`php([89]\.\d+)-fpm`)

	if raw, err := exec.Command("apt-cache", "search", "^php[89]\\.[0-9]+-fpm$").Output(); err == nil {
		for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
			if len(m) > 1 {
				verSet[m[1]] = true
			}
		}
	}
	for _, pattern := range []string{"/usr/bin/php8.*", "/usr/bin/php9.*"} {
		if bins, err := filepath.Glob(pattern); err == nil {
			for _, b := range bins {
				base := filepath.Base(b)
				ver := strings.TrimPrefix(base, "php")
				if strings.HasPrefix(ver, "8.") || strings.HasPrefix(ver, "9.") {
					verSet[ver] = true
				}
			}
		}
	}

	var versions []string
	for v := range verSet {
		// Filter out EOL < 8.3
		parts := strings.Split(v, ".")
		if len(parts) == 2 {
			maj, _ := strconv.Atoi(parts[0])
			minor, _ := strconv.Atoi(parts[1])
			if maj > 8 || (maj == 8 && minor >= 3) {
				versions = append(versions, v)
			}
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		pi := strings.Split(versions[i], ".")
		pj := strings.Split(versions[j], ".")
		mai, _ := strconv.Atoi(pi[0])
		maj, _ := strconv.Atoi(pj[0])
		if mai != maj {
			return mai < maj
		}
		mi, _ := strconv.Atoi(pi[1])
		mj, _ := strconv.Atoi(pj[1])
		return mi < mj
	})

	defaultVer := ""
	if vOut, err := exec.Command("php", "-r", "echo PHP_MAJOR_VERSION.'.'.PHP_MINOR_VERSION;").Output(); err == nil {
		defaultVer = strings.TrimSpace(string(vOut))
	}

	var list []RuntimeInfo
	for _, v := range versions {
		bin := resolvePHPBinary(v)
		installed := bin != ""
		if bin == "" {
			bin = filepath.Join(phpInstallBase, v, "bin", "php")
		}
		patch := latestMap[v]
		if patch == "" {
			patch = v
		}
		installedVer := ""
		if installed {
			if pOut, pErr := exec.Command(bin, "-r", "echo PHP_VERSION;").Output(); pErr == nil {
				installedVer = strings.TrimSpace(string(pOut))
			}
		}
		list = append(list, RuntimeInfo{
			Language:         "php",
			Version:          v,
			LatestPatch:      patch,
			InstalledVersion: installedVer,
			UpgradeAvailable: installed && isOlderVersion(installedVer, patch),
			Installed:        installed,
			Active:           installed && defaultVer == v,
			Path:             bin,
		})
	}
	return list
}

func fetchLatestNodeReleases() map[int]string {
	// Fallback modern Node.js major lines up to 26.14.0
	latest := map[int]string{
		20: "20.19.0",
		22: "22.14.0",
		24: "24.0.0",
		26: "26.14.0",
	}

	client := &http.Client{Timeout: 4 * time.Second}
	resp, err := client.Get("https://nodejs.org/dist/index.json")
	if err != nil {
		return latest
	}
	defer resp.Body.Close()

	var entries []struct {
		Version string `json:"version"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&entries); err != nil {
		return latest
	}

	seen := map[int]bool{}
	for _, e := range entries {
		clean := strings.TrimPrefix(e.Version, "v")
		parts := strings.Split(clean, ".")
		if len(parts) < 3 {
			continue
		}
		major, err := strconv.Atoi(parts[0])
		if err != nil || major < 20 || major%2 != 0 {
			continue
		}
		if !seen[major] {
			latest[major] = clean
			seen[major] = true
		}
	}
	return latest
}

func listNodeVersions() []RuntimeInfo {
	latestMap := fetchLatestNodeReleases()
	var majors []int
	for m := range latestMap {
		majors = append(majors, m)
	}
	sort.Ints(majors)

	activeVer := ""
	if out, err := exec.Command("node", "-v").Output(); err == nil {
		activeVer = strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
	}

	var list []RuntimeInfo
	for _, m := range majors {
		mStr := strconv.Itoa(m)
		binPath := filepath.Join(nodeInstallBase, "v"+mStr, "bin", "node")
		_, err := os.Stat(binPath)
		installed := err == nil
		installedVer := ""
		isActive := false
		if installed {
			if out, nErr := exec.Command(binPath, "-v").Output(); nErr == nil {
				installedVer = strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
				if installedVer == activeVer {
					isActive = true
				}
			}
		} else if strings.HasPrefix(activeVer, mStr+".") {
			installed = true
			isActive = true
			installedVer = activeVer
			binPath, _ = exec.LookPath("node")
		}
		list = append(list, RuntimeInfo{
			Language:         "nodejs",
			Version:          mStr,
			LatestPatch:      latestMap[m],
			InstalledVersion: installedVer,
			UpgradeAvailable: installed && isOlderVersion(installedVer, latestMap[m]),
			Installed:        installed,
			Active:           isActive,
			Path:             binPath,
		})
	}
	return list
}

func InstallRuntime(lang, version string) (string, error) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	version = strings.TrimSpace(version)

	switch lang {
	case "php":
		if !regexp.MustCompile(`^[89]\.\d+$`).MatchString(version) {
			return "", fmt.Errorf("invalid PHP version: %s", version)
		}
		parts := strings.Split(version, ".")
		maj, _ := strconv.Atoi(parts[0])
		minor, _ := strconv.Atoi(parts[1])
		if maj < 8 || (maj == 8 && minor < 3) {
			return "", fmt.Errorf("PHP %s is end-of-life (EOL); please install PHP 8.3 or newer", version)
		}

		// Plesk-style isolated prefix installation under /usr/local/vxpanel/php/<version>/bin
		// so every PHP version (8.3.x, 8.4.x, 8.5.x, 8.6.x, ...) runs side-by-side regardless
		// of whether the OS distro repo (apt/ppa:ondrej/php/dnf) has published packages yet.
		latestMap := fetchLatestPHPReleases()
		exact := latestMap[version]
		if exact == "" {
			exact = version + ".0"
		}
		arch := "x86_64"
		if runtime.GOARCH == "arm64" {
			arch = "aarch64"
		}
		targetDir := filepath.Join(phpInstallBase, version)
		binDir := filepath.Join(targetDir, "bin")
		if err := os.MkdirAll(binDir, 0755); err != nil {
			return "", fmt.Errorf("create PHP target dir: %w", err)
		}

		cliURL := fmt.Sprintf("https://dl.static-php.dev/static-php-cli/common/php-%s-cli-linux-%s.tar.gz", exact, arch)
		fpmURL := fmt.Sprintf("https://dl.static-php.dev/static-php-cli/common/php-%s-fpm-linux-%s.tar.gz", exact, arch)

		downloadExtract := func(dlURL, destDir string) error {
			tmpTar, tErr := os.CreateTemp("", "vxpanel-php-*.tar.gz")
			if tErr != nil {
				return tErr
			}
			tmpPath := tmpTar.Name()
			tmpTar.Close()
			defer os.Remove(tmpPath)
			if out, cErr := exec.Command("curl", "-fsSL", dlURL, "-o", tmpPath).CombinedOutput(); cErr != nil {
				return fmt.Errorf("%w (%s)", cErr, strings.TrimSpace(string(out)))
			}
			if out, xErr := exec.Command("tar", "-xzf", tmpPath, "-C", destDir).CombinedOutput(); xErr != nil {
				return fmt.Errorf("%w (%s)", xErr, strings.TrimSpace(string(out)))
			}
			return nil
		}

		if err := downloadExtract(cliURL, binDir); err == nil {
			_ = os.Chmod(filepath.Join(binDir, "php"), 0755)
			if fpmErr := downloadExtract(fpmURL, binDir); fpmErr == nil {
				_ = os.Chmod(filepath.Join(binDir, "php-fpm"), 0755)
			}
			// Expose /usr/bin/php<version> if not already a real OS binary, and update /usr/local/bin/php
			sysLink := "/usr/bin/php" + version
			if info, sErr := os.Lstat(sysLink); os.IsNotExist(sErr) || (sErr == nil && info.Mode()&os.ModeSymlink != 0) {
				_ = os.Remove(sysLink)
				_ = os.Symlink(filepath.Join(binDir, "php"), sysLink)
			}
			for _, binName := range []string{"php", "php-fpm"} {
				src := filepath.Join(binDir, binName)
				if _, sErr := os.Stat(src); sErr == nil {
					linkPath := filepath.Join("/usr/local/bin", binName)
					_ = os.Remove(linkPath)
					_ = os.Symlink(src, linkPath)
				}
			}
			return fmt.Sprintf("PHP %s installed in isolated prefix %s", exact, targetDir), nil
		}

		// Fallback to OS package manager (apt / dnf) if static-php.dev archive is unavailable
		if _, err := exec.LookPath("apt-get"); err == nil {
			script := fmt.Sprintf(`set -e
export DEBIAN_FRONTEND=noninteractive
if ! ls /etc/apt/sources.list.d/*sury* >/dev/null 2>&1 && ! dpkg -s debsuryorg-repository-php >/dev/null 2>&1; then
  apt-get update -y
  apt-get install -y software-properties-common ca-certificates lsb-release curl
  apt-get install -y debsuryorg-repository-php || {
    curl -sSLo /tmp/debsuryorg-archive-keyring.deb https://packages.sury.org/debsuryorg-archive-keyring.deb
    dpkg -i /tmp/debsuryorg-archive-keyring.deb
    rm -f /tmp/debsuryorg-archive-keyring.deb
    echo "deb [signed-by=/usr/share/keyrings/debsuryorg-archive-keyring.gpg] https://packages.sury.org/php/ $(lsb_release -sc) main" > /etc/apt/sources.list.d/php.list
  }
  add-apt-repository -y --remove ppa:ondrej/php >/dev/null 2>&1 || true
fi
apt-get update -y
if ! apt-cache show php%[1]s-fpm >/dev/null 2>&1; then
  echo "PHP %[1]s (%[2]s) could not be downloaded from static-php.dev and php%[1]s-fpm is not yet published in packages.sury.org/php for this Ubuntu/Debian release." >&2
  exit 1
fi
apt-get install -y php%[1]s-fpm php%[1]s-cli php%[1]s-mysql php%[1]s-xml php%[1]s-curl php%[1]s-mbstring php%[1]s-zip php%[1]s-gd php%[1]s-intl
systemctl enable --now php%[1]s-fpm
`, version, exact)
			if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
				return "", fmt.Errorf("PHP %s install failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
			}
			return fmt.Sprintf("PHP %s (FPM + extensions) installed and running", version), nil
		}
		// AlmaLinux / RHEL fallback via dnf
		nodot := strings.ReplaceAll(version, ".", "")
		script := fmt.Sprintf(`set -e
dnf install -y php%s-php-fpm php%s-php-cli php%s-php-mysqlnd php%s-php-xml php%s-php-mbstring || dnf install -y php php-fpm php-cli php-mysqlnd
systemctl enable --now php%s-php-fpm || systemctl enable --now php-fpm
`, nodot, nodot, nodot, nodot, nodot, nodot)
		if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
			return "", fmt.Errorf("PHP %s install failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
		}
		return fmt.Sprintf("PHP %s installed", version), nil

	case "nodejs":
		if !regexp.MustCompile(`^\d+(\.\d+){0,2}$`).MatchString(version) {
			return "", fmt.Errorf("invalid Node.js version: %s", version)
		}
		major, err := strconv.Atoi(strings.Split(version, ".")[0])
		if err != nil || major < 18 {
			return "", fmt.Errorf("invalid Node.js version: %s", version)
		}
		latestMap := fetchLatestNodeReleases()
		exact := latestMap[major]
		if exact == "" {
			exact = version
			if !strings.Contains(exact, ".") {
				exact = version + ".0.0"
			}
		}
		arch := "x64"
		if runtime.GOARCH == "arm64" {
			arch = "arm64"
		}
		targetDir := filepath.Join(nodeInstallBase, fmt.Sprintf("v%d", major))
		url := fmt.Sprintf("https://nodejs.org/dist/v%s/node-v%s-linux-%s.tar.xz", exact, exact, arch)
		if err := os.MkdirAll(targetDir, 0755); err != nil {
			return "", fmt.Errorf("create target dir: %w", err)
		}
		tmpTar, err := os.CreateTemp("", "vxpanel-node-*.tar.xz")
		if err != nil {
			return "", fmt.Errorf("create temp archive: %w", err)
		}
		tmpTarPath := tmpTar.Name()
		tmpTar.Close()
		defer os.Remove(tmpTarPath)

		if out, err := exec.Command("curl", "-fsSL", url, "-o", tmpTarPath).CombinedOutput(); err != nil {
			return "", fmt.Errorf("Node.js v%s download failed: %w (%s)", exact, err, strings.TrimSpace(string(out)))
		}
		if out, err := exec.Command("tar", "-xJf", tmpTarPath, "-C", targetDir, "--strip-components=1").CombinedOutput(); err != nil {
			return "", fmt.Errorf("Node.js v%s extract failed: %w (%s)", exact, err, strings.TrimSpace(string(out)))
		}
		for _, binName := range []string{"node", "npm", "npx"} {
			linkPath := filepath.Join("/usr/local/bin", binName)
			_ = os.Remove(linkPath)
			if err := os.Symlink(filepath.Join(targetDir, "bin", binName), linkPath); err != nil {
				return "", fmt.Errorf("symlink %s failed: %w", binName, err)
			}
		}
		return fmt.Sprintf("Node.js v%s installed at %s", exact, targetDir), nil

	default:
		return "", fmt.Errorf("unsupported runtime language: %s", lang)
	}
}

func UninstallRuntime(lang, version string) (string, error) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	version = strings.TrimSpace(version)

	switch lang {
	case "php":
		if !regexp.MustCompile(`^[89]\.\d+$`).MatchString(version) {
			return "", fmt.Errorf("invalid PHP version: %s", version)
		}
		targetDir := filepath.Join(phpInstallBase, version)
		removedIsolated := false
		if _, err := os.Stat(targetDir); err == nil {
			for _, linkPath := range []string{"/usr/bin/php" + version, "/usr/local/bin/php", "/usr/local/bin/php-fpm"} {
				if dest, lErr := os.Readlink(linkPath); lErr == nil && strings.HasPrefix(dest, targetDir) {
					_ = os.Remove(linkPath)
				}
			}
			if err := os.RemoveAll(targetDir); err != nil {
				return "", fmt.Errorf("PHP %s uninstall failed: %w", version, err)
			}
			removedIsolated = true
		}
		if _, err := exec.LookPath("apt-get"); err == nil {
			script := fmt.Sprintf(`set -e
export DEBIAN_FRONTEND=noninteractive
systemctl stop php%[1]s-fpm || true
systemctl disable php%[1]s-fpm || true
apt-get remove -y "php%[1]s-*" || true
apt-get autoremove -y || true
`, version)
			if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil && !removedIsolated {
				return "", fmt.Errorf("PHP %s uninstall failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
			}
			return fmt.Sprintf("PHP %s uninstalled", version), nil
		}
		nodot := strings.ReplaceAll(version, ".", "")
		script := fmt.Sprintf(`set -e
systemctl stop php%s-php-fpm || true
dnf remove -y "php%s-*" || true
`, nodot, nodot)
		if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil && !removedIsolated {
			return "", fmt.Errorf("PHP %s uninstall failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
		}
		return fmt.Sprintf("PHP %s uninstalled", version), nil

	case "nodejs":
		major, err := strconv.Atoi(strings.Split(version, ".")[0])
		if err != nil || major < 18 {
			return "", fmt.Errorf("invalid Node.js version: %s", version)
		}
		targetDir := filepath.Join(nodeInstallBase, fmt.Sprintf("v%d", major))
		if _, err := os.Stat(targetDir); os.IsNotExist(err) {
			return "", fmt.Errorf("Node.js v%d is not installed in %s (system package cannot be removed here)", major, nodeInstallBase)
		}
		for _, bin := range []string{"node", "npm", "npx"} {
			linkPath := filepath.Join("/usr/local/bin", bin)
			if dest, lErr := os.Readlink(linkPath); lErr == nil && strings.HasPrefix(dest, targetDir) {
				_ = os.Remove(linkPath)
			}
		}
		if err := os.RemoveAll(targetDir); err != nil {
			return "", fmt.Errorf("Node.js v%d uninstall failed: %w", major, err)
		}
		return fmt.Sprintf("Node.js v%d uninstalled from %s", major, targetDir), nil

	default:
		return "", fmt.Errorf("unsupported runtime language: %s", lang)
	}
}
