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
	Language    string `json:"language"`     // "php" or "nodejs"
	Version     string `json:"version"`      // e.g. "8.3", "8.6", "22", "26"
	LatestPatch string `json:"latest_patch"` // e.g. "8.3.14", "26.14.0"
	Installed   bool   `json:"installed"`
	Active      bool   `json:"active"`
	Path        string `json:"path,omitempty"`
}

const nodeInstallBase = "/usr/local/vxpanel/node"

func ListRuntimes() []RuntimeInfo {
	var out []RuntimeInfo
	out = append(out, listPHPVersions()...)
	out = append(out, listNodeVersions()...)
	return out
}

func listPHPVersions() []RuntimeInfo {
	// Baseline versions 8.2 through 8.6, plus any newer 8.x discovered from apt-cache / installed binaries
	verSet := map[string]bool{"8.2": true, "8.3": true, "8.4": true, "8.5": true, "8.6": true}
	re := regexp.MustCompile(`php(8\.\d+)-fpm`)

	if raw, err := exec.Command("apt-cache", "search", "^php8\\.[0-9]+-fpm$").Output(); err == nil {
		for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
			if len(m) > 1 {
				verSet[m[1]] = true
			}
		}
	}
	if bins, err := filepath.Glob("/usr/bin/php8.*"); err == nil {
		for _, b := range bins {
			base := filepath.Base(b)
			ver := strings.TrimPrefix(base, "php")
			if strings.HasPrefix(ver, "8.") {
				verSet[ver] = true
			}
		}
	}

	var versions []string
	for v := range verSet {
		// Filter out < 8.2
		parts := strings.Split(v, ".")
		if len(parts) == 2 {
			minor, _ := strconv.Atoi(parts[1])
			if minor >= 2 {
				versions = append(versions, v)
			}
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		pi := strings.Split(versions[i], ".")
		pj := strings.Split(versions[j], ".")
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
		bin := "/usr/bin/php" + v
		_, err := os.Stat(bin)
		installed := err == nil
		patch := v
		if installed {
			if pOut, pErr := exec.Command(bin, "-r", "echo PHP_VERSION;").Output(); pErr == nil {
				patch = strings.TrimSpace(string(pOut))
			}
		}
		list = append(list, RuntimeInfo{
			Language:    "php",
			Version:     v,
			LatestPatch: patch,
			Installed:   installed,
			Active:      installed && defaultVer == v,
			Path:        bin,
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
		isActive := false
		if installed {
			if out, nErr := exec.Command(binPath, "-v").Output(); nErr == nil {
				verStr := strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
				if verStr == activeVer {
					isActive = true
				}
			}
		} else if strings.HasPrefix(activeVer, mStr+".") {
			installed = true
			isActive = true
			binPath, _ = exec.LookPath("node")
		}
		list = append(list, RuntimeInfo{
			Language:    "nodejs",
			Version:     mStr,
			LatestPatch: latestMap[m],
			Installed:   installed,
			Active:      isActive,
			Path:        binPath,
		})
	}
	return list
}

func InstallRuntime(lang, version string) (string, error) {
	lang = strings.ToLower(strings.TrimSpace(lang))
	version = strings.TrimSpace(version)

	switch lang {
	case "php":
		if !regexp.MustCompile(`^8\.\d+$`).MatchString(version) {
			return "", fmt.Errorf("invalid PHP version: %s", version)
		}
		if _, err := exec.LookPath("apt-get"); err == nil {
			script := fmt.Sprintf(`set -e
export DEBIAN_FRONTEND=noninteractive
if ! apt-cache show php%[1]s-fpm >/dev/null 2>&1; then
  apt-get update -y
  apt-get install -y software-properties-common ca-certificates lsb-release
  add-apt-repository -y ppa:ondrej/php || true
fi
apt-get update -y
apt-get install -y php%[1]s-fpm php%[1]s-cli php%[1]s-mysql php%[1]s-xml php%[1]s-curl php%[1]s-mbstring php%[1]s-zip php%[1]s-gd php%[1]s-intl
systemctl enable --now php%[1]s-fpm
`, version)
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
		if !regexp.MustCompile(`^8\.\d+$`).MatchString(version) {
			return "", fmt.Errorf("invalid PHP version: %s", version)
		}
		if _, err := exec.LookPath("apt-get"); err == nil {
			script := fmt.Sprintf(`set -e
export DEBIAN_FRONTEND=noninteractive
systemctl stop php%[1]s-fpm || true
systemctl disable php%[1]s-fpm || true
apt-get remove -y "php%[1]s-*" || true
apt-get autoremove -y || true
`, version)
			if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
				return "", fmt.Errorf("PHP %s uninstall failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
			}
			return fmt.Sprintf("PHP %s uninstalled", version), nil
		}
		nodot := strings.ReplaceAll(version, ".", "")
		script := fmt.Sprintf(`set -e
systemctl stop php%s-php-fpm || true
dnf remove -y "php%s-*" || true
`, nodot, nodot)
		if out, err := exec.Command("bash", "-c", script).CombinedOutput(); err != nil {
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
