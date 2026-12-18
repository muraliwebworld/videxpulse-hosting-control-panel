package apps

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestValidatePatchVersion_V9_12(t *testing.T) {
	cases := []struct {
		in       string
		fallback string
		want     string
	}{
		{"8.5.14", "8.5.0", "8.5.14"},
		{"v26.14.0", "26.0.0", "26.14.0"},
		{`8.5.14"; touch /tmp/PWNED_ROOT; echo "`, "8.5.0", "8.5.0"},
		{"8.5.14 && id", "8.5.0", "8.5.0"},
		{"../8.5.14", "8.5.0", "8.5.0"},
		{"", "8.5.0", "8.5.0"},
	}
	for _, tc := range cases {
		if got := validatePatchVersion(tc.in, tc.fallback); got != tc.want {
			t.Errorf("validatePatchVersion(%q, %q) = %q, want %q", tc.in, tc.fallback, got, tc.want)
		}
	}
}

func TestDownloadVerifiedFile_V9_13(t *testing.T) {
	payload := []byte{0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x01, 0x00}
	sum := sha256.Sum256(payload)
	goodSHA := hex.EncodeToString(sum[:])

	// Matching checksum succeeds and passes ELF check
	tmpPath, err := verifyAndWriteStream(bytes.NewReader(payload), goodSHA, 1024)
	if err != nil {
		t.Fatalf("expected verified stream to succeed, got %v", err)
	}
	defer os.Remove(tmpPath)
	if err := verifyELFBinary(tmpPath); err != nil {
		t.Fatalf("expected ELF verification to pass, got %v", err)
	}

	// Mismatched checksum fails closed
	badSHA := "0000000000000000000000000000000000000000000000000000000000000000"
	if _, err := verifyAndWriteStream(bytes.NewReader(payload), badSHA, 1024); err == nil {
		t.Fatal("expected SHA-256 mismatch to fail closed")
	}

	// Non-ELF file fails ELF verification
	nonELF := filepath.Join(t.TempDir(), "not-elf")
	if err := os.WriteFile(nonELF, []byte("#!/bin/sh\necho pwned\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := verifyELFBinary(nonELF); err == nil {
		t.Fatal("expected non-ELF binary to fail verification")
	}
}

func buildTestTarGz(t *testing.T, entries []struct {
	name     string
	typeflag byte
	body     string
	linkname string
}) string {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for _, e := range entries {
		hdr := &tar.Header{
			Name:     e.name,
			Mode:     0755,
			Size:     int64(len(e.body)),
			Typeflag: e.typeflag,
			Linkname: e.linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if e.typeflag == tar.TypeReg && len(e.body) > 0 {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "test.tar.gz")
	if err := os.WriteFile(p, buf.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSafeExtractTarGz_V9_14(t *testing.T) {
	// Rejects path traversal
	evilTar := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     string
		linkname string
	}{
		{name: "../../etc/cron.d/pwn", typeflag: tar.TypeReg, body: "evil"},
	})
	if err := safeExtractTarGz(evilTar, t.TempDir()); err == nil {
		t.Fatal("expected tar-slip traversal to be rejected")
	}

	// Rejects absolute paths
	absTar := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     string
		linkname string
	}{
		{name: "/tmp/pwn", typeflag: tar.TypeReg, body: "evil"},
	})
	if err := safeExtractTarGz(absTar, t.TempDir()); err == nil {
		t.Fatal("expected absolute tar path to be rejected")
	}

	// Skips symlinks and extracts regular file safely
	dest := t.TempDir()
	mixedTar := buildTestTarGz(t, []struct {
		name     string
		typeflag byte
		body     string
		linkname string
	}{
		{name: "evil-link", typeflag: tar.TypeSymlink, linkname: "/etc/passwd"},
		{name: "php", typeflag: tar.TypeReg, body: "ok"},
	})
	if err := safeExtractTarGz(mixedTar, dest); err != nil {
		t.Fatalf("expected safe tar extraction to succeed, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "evil-link")); !os.IsNotExist(err) {
		t.Fatal("expected symlink entry to be skipped")
	}
	if _, err := os.Stat(filepath.Join(dest, "php")); err != nil {
		t.Fatalf("expected regular file php to be extracted, got %v", err)
	}
}

func TestValidateStartCmd_V9_15(t *testing.T) {
	allowed := []string{
		"node server.js",
		"npm start",
		"python3 -m http.server 3100 --bind 127.0.0.1 --directory /var/www/site",
		"/usr/local/vxpanel/php/8.6/bin/php -S 127.0.0.1:8100 -t /var/www/app",
		"/usr/bin/php8.5 -S 127.0.0.1:8101 -t /var/www/app2",
	}
	for _, cmd := range allowed {
		if _, err := validateStartCmd(cmd); err != nil {
			t.Errorf("expected allowed command %q to pass, got %v", cmd, err)
		}
	}

	rejected := []string{
		"",
		"bash -c 'id'",
		"node server.js; id",
		"node server.js && cat /etc/shadow",
		"php -r $(whoami)",
		"php -r `id`",
		"/tmp/evil --serve",
	}
	for _, cmd := range rejected {
		if _, err := validateStartCmd(cmd); err == nil {
			t.Errorf("expected dangerous command %q to be rejected", cmd)
		}
	}
}

func TestSafeExtractTarStream_V9_14_Node(t *testing.T) {
	// Rejects symlink escaping destDir
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "node-v26/bin/escape", Typeflag: tar.TypeSymlink, Linkname: "../../../etc/passwd", Mode: 0777})
	_ = tw.Close()
	if err := safeExtractTarStream(bytes.NewReader(buf.Bytes()), t.TempDir(), 1); err == nil {
		t.Fatal("expected symlink escaping destDir to be rejected")
	}

	// Accepts valid stripped structure + internal relative symlink
	buf.Reset()
	tw = tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "node-v26/lib/npm-cli.js", Typeflag: tar.TypeReg, Size: 2, Mode: 0755})
	_, _ = tw.Write([]byte("ok"))
	_ = tw.WriteHeader(&tar.Header{Name: "node-v26/bin/npm", Typeflag: tar.TypeSymlink, Linkname: "../lib/npm-cli.js", Mode: 0777})
	_ = tw.Close()

	dest := t.TempDir()
	if err := safeExtractTarStream(bytes.NewReader(buf.Bytes()), dest, 1); err != nil {
		t.Fatalf("expected valid stripped tar stream to succeed, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "lib", "npm-cli.js")); err != nil {
		t.Fatalf("expected lib/npm-cli.js to exist, got %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dest, "bin", "npm")); err != nil {
		t.Fatalf("expected bin/npm symlink to exist, got %v", err)
	}
}

func TestIsSafeNativeAppRoot_V9_17(t *testing.T) {
	if _, ok := isSafeNativeAppRoot("/var/www/sarwa-spa"); !ok {
		t.Fatal("expected /var/www/sarwa-spa to be allowed")
	}
	for _, bad := range []string{"/", "/etc", "/var/www", "/var/www/", "/var/www/../etc"} {
		if _, ok := isSafeNativeAppRoot(bad); ok {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
}
