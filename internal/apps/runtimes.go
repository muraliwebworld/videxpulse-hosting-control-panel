package apps

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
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

var semverPatchRe = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

func validatePatchVersion(exact, fallback string) string {
	clean := strings.TrimSpace(strings.TrimPrefix(exact, "v"))
	if semverPatchRe.MatchString(clean) {
		return clean
	}
	return fallback
}

func fetchSingleSHA256(checksumURL string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(checksumURL)
	if err != nil {
		return "", fmt.Errorf("fetch checksum: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if err != nil {
		return "", fmt.Errorf("read checksum: %w", err)
	}
	fields := strings.Fields(string(body))
	if len(fields) == 0 || !regexp.MustCompile(`^[0-9a-fA-F]{64}$`).MatchString(fields[0]) {
		return "", fmt.Errorf("invalid SHA-256 format in %s", checksumURL)
	}
	return strings.ToLower(fields[0]), nil
}

func fetchManifestSHA256(manifestURL, filename string) (string, error) {
	client := &http.Client{Timeout: 20 * time.Second}
	resp, err := client.Get(manifestURL)
	if err != nil {
		return "", fmt.Errorf("fetch checksum manifest: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksum manifest HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", fmt.Errorf("read checksum manifest: %w", err)
	}
	for _, line := range strings.Split(string(body), "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 2 && filepath.Base(fields[1]) == filename && regexp.MustCompile(`^[0-9a-fA-F]{64}$`).MatchString(fields[0]) {
			return strings.ToLower(fields[0]), nil
		}
	}
	return "", fmt.Errorf("SHA-256 for %s not found in manifest", filename)
}

func downloadVerifiedFile(dlURL, expectedSHA string, maxBytes int64) (string, error) {
	if !regexp.MustCompile(`^[0-9a-fA-F]{64}$`).MatchString(expectedSHA) {
		return "", fmt.Errorf("invalid expected SHA-256")
	}
	client := &http.Client{Timeout: 180 * time.Second}
	resp, err := client.Get(dlURL)
	if err != nil {
		return "", fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("archive HTTP %d", resp.StatusCode)
	}
	return verifyAndWriteStream(resp.Body, expectedSHA, maxBytes)
}

func verifyAndWriteStream(r io.Reader, expectedSHA string, maxBytes int64) (string, error) {
	if !regexp.MustCompile(`^[0-9a-fA-F]{64}$`).MatchString(expectedSHA) {
		return "", fmt.Errorf("invalid expected SHA-256")
	}
	tmp, err := os.CreateTemp("", "vxpanel-runtime-*")
	if err != nil {
		return "", fmt.Errorf("create temp archive: %w", err)
	}
	tmpPath := tmp.Name()
	hasher := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(tmp, hasher), io.LimitReader(r, maxBytes+1))
	tmp.Close()
	if copyErr != nil {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("write archive: %w", copyErr)
	}
	if n > maxBytes {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("archive exceeds max size (%d bytes)", maxBytes)
	}
	gotSHA := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(gotSHA, expectedSHA) {
		_ = os.Remove(tmpPath)
		return "", fmt.Errorf("SHA-256 mismatch (expected %s, got %s)", expectedSHA, gotSHA)
	}
	return tmpPath, nil
}

func safeExtractTarGz(tarPath, destDir string) error {
	f, err := os.Open(tarPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()

	cleanDest := filepath.Clean(destDir)
	tr := tar.NewReader(gz)
	extracted := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.IsAbs(hdr.Name) || strings.Contains(hdr.Name, "..") {
			return fmt.Errorf("unsafe tar member path: %s", hdr.Name)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		base := filepath.Base(hdr.Name)
		if base == "." || base == "/" || base == ".." {
			continue
		}
		target := filepath.Join(cleanDest, base)
		if !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("unsafe tar target path: %s", target)
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
		if err != nil {
			return err
		}
		const maxMemberBytes = 256 << 20
		n, copyErr := io.Copy(out, io.LimitReader(tr, maxMemberBytes+1))
		closeErr := out.Close()
		if copyErr != nil {
			_ = os.Remove(target)
			return copyErr
		}
		if closeErr != nil {
			_ = os.Remove(target)
			return closeErr
		}
		if n > maxMemberBytes {
			_ = os.Remove(target)
			return fmt.Errorf("tar member %s exceeds size limit", base)
		}
		extracted++
	}
	if extracted == 0 {
		return fmt.Errorf("no regular files found in archive")
	}
	return nil
}

// safeExtractTarXz decompresses an .xz tarball via xz -dc and extracts it in Go
// with path-traversal, symlink-escape, and per-member size protections (V9-14).
func safeExtractTarXz(xzPath, destDir string, stripComponents int) error {
	cmd := exec.Command("xz", "-dc", xzPath)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("xz start failed: %w", err)
	}
	extractErr := safeExtractTarStream(stdout, destDir, stripComponents)
	waitErr := cmd.Wait()
	if extractErr != nil {
		return extractErr
	}
	if waitErr != nil {
		return fmt.Errorf("xz decompress failed: %w (%s)", waitErr, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func safeExtractTarStream(r io.Reader, destDir string, stripComponents int) error {
	cleanDest := filepath.Clean(destDir)
	tr := tar.NewReader(r)
	extracted := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if filepath.IsAbs(hdr.Name) || strings.Contains(hdr.Name, "..") {
			return fmt.Errorf("unsafe tar member path: %s", hdr.Name)
		}
		rel := filepath.ToSlash(strings.TrimPrefix(hdr.Name, "./"))
		for i := 0; i < stripComponents; i++ {
			idx := strings.IndexByte(rel, '/')
			if idx < 0 {
				rel = ""
				break
			}
			rel = rel[idx+1:]
		}
		rel = strings.TrimPrefix(rel, "/")
		if rel == "" || rel == "." {
			continue
		}
		target := filepath.Join(cleanDest, filepath.FromSlash(rel))
		if target != cleanDest && !strings.HasPrefix(target, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("unsafe tar target path: %s", target)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			mode := os.FileMode(hdr.Mode) & 0777
			if mode == 0 {
				mode = 0644
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return err
			}
			const maxMemberBytes = 256 << 20
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxMemberBytes+1))
			closeErr := out.Close()
			if copyErr != nil {
				_ = os.Remove(target)
				return copyErr
			}
			if closeErr != nil {
				_ = os.Remove(target)
				return closeErr
			}
			if n > maxMemberBytes {
				_ = os.Remove(target)
				return fmt.Errorf("tar member %s exceeds size limit", rel)
			}
			extracted++
		case tar.TypeSymlink:
			if filepath.IsAbs(hdr.Linkname) {
				return fmt.Errorf("unsafe absolute symlink in tar: %s -> %s", rel, hdr.Linkname)
			}
			resolvedLink := filepath.Clean(filepath.Join(filepath.Dir(target), filepath.FromSlash(hdr.Linkname)))
			if resolvedLink != cleanDest && !strings.HasPrefix(resolvedLink, cleanDest+string(os.PathSeparator)) {
				return fmt.Errorf("unsafe symlink target escapes destDir: %s -> %s", rel, hdr.Linkname)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		default:
			continue
		}
	}
	if extracted == 0 {
		return fmt.Errorf("no regular files found in archive")
	}
	return nil
}

func verifyELFBinary(binPath string) error {
	f, err := os.Open(binPath)
	if err != nil {
		return err
	}
	defer f.Close()
	var magic [4]byte
	if _, err := io.ReadFull(f, magic[:]); err != nil {
		return fmt.Errorf("read binary header: %w", err)
	}
	if !bytes.Equal(magic[:], []byte{0x7f, 'E', 'L', 'F'}) {
		return fmt.Errorf("%s is not a valid ELF binary", filepath.Base(binPath))
	}
	return nil
}

// resolvePHPBinary returns the isolated PHP CLI binary path if installed,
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
		cleanLatest := strings.TrimSpace(e.Latest)
		if semverPatchRe.MatchString(cleanLatest) {
			latest[cycle] = cleanLatest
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
		if !seen[major] && semverPatchRe.MatchString(clean) {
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

		// Isolated prefix installation under /usr/local/vxpanel/php/<version>/bin
		// so every PHP version (8.3.x, 8.4.x, 8.5.x, 8.6.x, ...) runs side-by-side regardless
		// of whether the OS distro repo (apt/packages.sury.org/dnf) has published packages yet.
		latestMap := fetchLatestPHPReleases()
		exact := validatePatchVersion(latestMap[version], version+".0")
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

		downloadVerifyExtract := func(dlURL, destDir, binName string) error {
			expectedSHA, sErr := fetchSingleSHA256(dlURL + ".sha256")
			if sErr != nil {
				return sErr
			}
			tmpPath, dErr := downloadVerifiedFile(dlURL, expectedSHA, 256<<20)
			if dErr != nil {
				return dErr
			}
			defer os.Remove(tmpPath)
			if xErr := safeExtractTarGz(tmpPath, destDir); xErr != nil {
				return xErr
			}
			binPath := filepath.Join(destDir, binName)
			if eErr := verifyELFBinary(binPath); eErr != nil {
				_ = os.Remove(binPath)
				return eErr
			}
			return os.Chmod(binPath, 0755)
		}

		if err := downloadVerifyExtract(cliURL, binDir, "php"); err == nil {
			_ = downloadVerifyExtract(fpmURL, binDir, "php-fpm")
			// Expose /usr/bin/php<version> only if not already a real OS binary;
			// never overwrite global /usr/local/bin/php across versions (V9-16).
			sysLink := "/usr/bin/php" + version
			if info, sErr := os.Lstat(sysLink); os.IsNotExist(sErr) || (sErr == nil && info.Mode()&os.ModeSymlink != 0) {
				_ = os.Remove(sysLink)
				_ = os.Symlink(filepath.Join(binDir, "php"), sysLink)
			}
			return fmt.Sprintf("PHP %s installed in isolated prefix %s", exact, targetDir), nil
		}

		// Fallback to OS package manager (apt / dnf) if static-php.dev archive/checksum is unavailable
		if _, err := exec.LookPath("apt-get"); err == nil {
			const aptScript = `set -e
export DEBIAN_FRONTEND=noninteractive
if ! ls /etc/apt/sources.list.d/*sury* >/dev/null 2>&1 && ! dpkg -s debsuryorg-repository-php >/dev/null 2>&1; then
  apt-get update -y
  apt-get install -y software-properties-common ca-certificates lsb-release curl
  apt-get install -y debsuryorg-repository-php || {
    TMP_SURY_DIR="$(mktemp -d)"
    chmod 700 "$TMP_SURY_DIR"
    trap 'rm -rf "$TMP_SURY_DIR"' EXIT
    curl --proto '=https' --tlsv1.2 -fsSLo "$TMP_SURY_DIR/debsuryorg-archive-keyring.deb" https://packages.sury.org/debsuryorg-archive-keyring.deb
    dpkg -i "$TMP_SURY_DIR/debsuryorg-archive-keyring.deb"
    rm -rf "$TMP_SURY_DIR"
    echo "deb [signed-by=/usr/share/keyrings/debsuryorg-archive-keyring.gpg] https://packages.sury.org/php/ $(lsb_release -sc) main" > /etc/apt/sources.list.d/php.list
  }
  add-apt-repository -y --remove ppa:ondrej/php >/dev/null 2>&1 || true
fi
apt-get update -y
if ! apt-cache show "php${PHP_VERSION}-fpm" >/dev/null 2>&1; then
  echo "PHP ${PHP_VERSION} (${PHP_EXACT}) could not be downloaded with verified checksum from static-php.dev and php${PHP_VERSION}-fpm is not yet published in packages.sury.org/php for this Ubuntu/Debian release." >&2
  exit 1
fi
apt-get install -y "php${PHP_VERSION}-fpm" "php${PHP_VERSION}-cli" "php${PHP_VERSION}-mysql" "php${PHP_VERSION}-xml" "php${PHP_VERSION}-curl" "php${PHP_VERSION}-mbstring" "php${PHP_VERSION}-zip" "php${PHP_VERSION}-gd" "php${PHP_VERSION}-intl"
systemctl enable --now "php${PHP_VERSION}-fpm"
`
			cmd := exec.Command("bash", "-c", aptScript)
			cmd.Env = append(os.Environ(), "PHP_VERSION="+version, "PHP_EXACT="+exact)
			if out, err := cmd.CombinedOutput(); err != nil {
				return "", fmt.Errorf("PHP %s install failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
			}
			return fmt.Sprintf("PHP %s (FPM + extensions) installed and running", version), nil
		}
		// AlmaLinux / RHEL fallback via dnf
		nodot := strings.ReplaceAll(version, ".", "")
		const dnfScript = `set -e
dnf install -y "php${PHP_NODOT}-php-fpm" "php${PHP_NODOT}-php-cli" "php${PHP_NODOT}-php-mysqlnd" "php${PHP_NODOT}-php-xml" "php${PHP_NODOT}-php-mbstring" || dnf install -y php php-fpm php-cli php-mysqlnd
systemctl enable --now "php${PHP_NODOT}-php-fpm" || systemctl enable --now php-fpm
`
		cmd := exec.Command("bash", "-c", dnfScript)
		cmd.Env = append(os.Environ(), "PHP_NODOT="+nodot)
		if out, err := cmd.CombinedOutput(); err != nil {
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
		exact := validatePatchVersion(latestMap[major], "")
		if exact == "" {
			fallback := version
			if !strings.Contains(fallback, ".") {
				fallback = version + ".0.0"
			}
			exact = validatePatchVersion(fallback, fmt.Sprintf("%d.0.0", major))
		}
		arch := "x64"
		if runtime.GOARCH == "arm64" {
			arch = "arm64"
		}
		targetDir := filepath.Join(nodeInstallBase, fmt.Sprintf("v%d", major))
		tarName := fmt.Sprintf("node-v%s-linux-%s.tar.xz", exact, arch)
		baseURL := fmt.Sprintf("https://nodejs.org/dist/v%s", exact)
		if err := os.MkdirAll(targetDir, 0755); err != nil {
			return "", fmt.Errorf("create target dir: %w", err)
		}
		expectedSHA, err := fetchManifestSHA256(baseURL+"/SHASUMS256.txt", tarName)
		if err != nil {
			return "", fmt.Errorf("Node.js v%s checksum failed: %w", exact, err)
		}
		tmpTarPath, err := downloadVerifiedFile(baseURL+"/"+tarName, expectedSHA, 256<<20)
		if err != nil {
			return "", fmt.Errorf("Node.js v%s download failed: %w", exact, err)
		}
		defer os.Remove(tmpTarPath)
		if err := safeExtractTarXz(tmpTarPath, targetDir, 1); err != nil {
			return "", fmt.Errorf("Node.js v%s extract failed: %w", exact, err)
		}
		// Keep each Node.js version isolated under /usr/local/vxpanel/node/v<major>/bin
		// without overwriting global /usr/local/bin/{node,npm,npx} symlinks (V9-16).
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
			const aptUninstall = `set -e
export DEBIAN_FRONTEND=noninteractive
systemctl stop "php${PHP_VERSION}-fpm" || true
systemctl disable "php${PHP_VERSION}-fpm" || true
apt-get remove -y "php${PHP_VERSION}-*" || true
apt-get autoremove -y || true
`
			cmd := exec.Command("bash", "-c", aptUninstall)
			cmd.Env = append(os.Environ(), "PHP_VERSION="+version)
			if out, err := cmd.CombinedOutput(); err != nil && !removedIsolated {
				return "", fmt.Errorf("PHP %s uninstall failed: %w (%s)", version, err, strings.TrimSpace(string(out)))
			}
			return fmt.Sprintf("PHP %s uninstalled", version), nil
		}
		nodot := strings.ReplaceAll(version, ".", "")
		const dnfUninstall = `set -e
systemctl stop "php${PHP_NODOT}-php-fpm" || true
dnf remove -y "php${PHP_NODOT}-*" || true
`
		cmd := exec.Command("bash", "-c", dnfUninstall)
		cmd.Env = append(os.Environ(), "PHP_NODOT="+nodot)
		if out, err := cmd.CombinedOutput(); err != nil && !removedIsolated {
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
