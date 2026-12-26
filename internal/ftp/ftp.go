package ftp

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	validUserRe      = regexp.MustCompile(`^[a-z][a-z0-9_-]{2,24}$`)
	reservedOSUsers  = map[string]bool{
		"root": true, "admin": true, "ubuntu": true, "debian": true, "centos": true,
		"almalinux": true, "rocky": true, "ec2-user": true, "www-data": true, "nginx": true,
		"caddy": true, "postgres": true, "mysql": true, "mariadb": true, "dovecot": true,
		"postfix": true, "vmail": true, "vxpanel-app": true, "sshd": true, "nobody": true,
	}
)

type FTPUser struct {
	ID        int    `json:"id"`
	Username  string `json:"username"`
	HomeDir   string `json:"home_dir"`
	StackName string `json:"stack_name"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

type Manager struct {
	DB       *sql.DB
	OSFamily string
}

func NewManager(db *sql.DB, osFamily string) *Manager {
	return &Manager{DB: db, OSFamily: osFamily}
}

func (m *Manager) ServiceStatus() string {
	out, err := exec.Command("systemctl", "is-active", "vsftpd").CombinedOutput()
	if err != nil {
		if _, lookErr := exec.LookPath("vsftpd"); lookErr != nil {
			return "not-installed"
		}
		return strings.TrimSpace(string(out))
	}
	return strings.TrimSpace(string(out))
}

func (m *Manager) EnsureInstalled() error {
	if _, err := exec.LookPath("vsftpd"); err != nil {
		if m.OSFamily == "debian" {
			if out, iErr := exec.Command("apt-get", "update", "-qq").CombinedOutput(); iErr != nil {
				return fmt.Errorf("apt-get update failed: %s", string(out))
			}
			if out, iErr := exec.Command("apt-get", "install", "-y", "-qq", "vsftpd").CombinedOutput(); iErr != nil {
				return fmt.Errorf("install vsftpd failed: %s", string(out))
			}
		} else {
			if out, iErr := exec.Command("dnf", "install", "-y", "-q", "vsftpd").CombinedOutput(); iErr != nil {
				return fmt.Errorf("install vsftpd failed: %s", string(out))
			}
		}
	}

	confPath := "/etc/vsftpd.conf"
	if m.OSFamily != "debian" {
		confPath = "/etc/vsftpd/vsftpd.conf"
	}
	cfg := `listen=YES
listen_ipv6=NO
anonymous_enable=NO
local_enable=YES
write_enable=YES
local_umask=022
dirmessage_enable=YES
use_localtime=YES
xferlog_enable=YES
connect_from_port_20=YES
chroot_local_user=YES
allow_writeable_chroot=NO
pasv_enable=YES
pasv_min_port=40000
pasv_max_port=40100
pam_service_name=vsftpd
`
	if err := os.WriteFile(confPath, []byte(cfg), 0644); err != nil {
		return fmt.Errorf("write vsftpd config: %w", err)
	}
	// Ensure /sbin/nologin or /usr/sbin/nologin is in /etc/shells for chrooted FTP users
	shellsBytes, _ := os.ReadFile("/etc/shells")
	shells := string(shellsBytes)
	for _, sh := range []string{"/sbin/nologin", "/usr/sbin/nologin"} {
		if !strings.Contains(shells, sh) {
			f, fErr := os.OpenFile("/etc/shells", os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0644)
			if fErr == nil {
				_, _ = f.WriteString(sh + "\n")
				_ = f.Close()
			}
		}
	}
	_, _ = exec.Command("systemctl", "enable", "--now", "vsftpd").CombinedOutput()
	_, _ = exec.Command("systemctl", "restart", "vsftpd").CombinedOutput()
	return nil
}

func (m *Manager) ListUsers() ([]FTPUser, error) {
	rows, err := m.DB.Query(`SELECT id, username, home_dir, stack_name, status, created_at FROM ftp_users ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var users []FTPUser
	for rows.Next() {
		var u FTPUser
		if err := rows.Scan(&u.ID, &u.Username, &u.HomeDir, &u.StackName, &u.Status, &u.CreatedAt); err == nil {
			users = append(users, u)
		}
	}
	return users, nil
}

func sanitizeHomeDir(homeDir string) (string, error) {
	clean := filepath.Clean(strings.TrimSpace(homeDir))
	allowedPrefixes := []string{"/var/www", "/var/lib/vxpanel/stacks"}
	for _, p := range allowedPrefixes {
		if clean == p {
			return "", fmt.Errorf("home_dir must be a per-user subdirectory, not the shared root %s", p)
		}
		if strings.HasPrefix(clean, p+"/") {
			// Resolve existing parent symlinks so a symlink cannot escape allowed roots.
			parent := filepath.Dir(clean)
			if resolvedParent, err := filepath.EvalSymlinks(parent); err == nil {
				resolvedPrefix, pErr := filepath.EvalSymlinks(p)
				if pErr != nil {
					resolvedPrefix = p
				}
				if resolvedParent != resolvedPrefix && !strings.HasPrefix(resolvedParent, resolvedPrefix+"/") {
					return "", fmt.Errorf("home_dir parent symlink escapes %s", p)
				}
			}
			return clean, nil
		}
	}
	return "", fmt.Errorf("home_dir must be a subdirectory inside /var/www or /var/lib/vxpanel/stacks")
}

func validateFTPPassword(password string) error {
	if len(password) < 8 {
		return fmt.Errorf("password must be at least 8 characters")
	}
	for i := 0; i < len(password); i++ {
		b := password[i]
		if b < 0x20 || b == 0x7f || b == ':' || b == '<' || b == '>' {
			return fmt.Errorf("password must not contain <, >, control characters, newlines, or ':'")
		}
	}
	return nil
}

// ValidateCreateUser validates FTP user inputs before async creation.
func ValidateCreateUser(username, password, homeDir string) (string, string, error) {
	cleanUser := strings.ToLower(strings.TrimSpace(username))
	if !validUserRe.MatchString(cleanUser) {
		return "", "", fmt.Errorf("username must be 3-25 lowercase letters, digits, _ or -")
	}
	if reservedOSUsers[cleanUser] {
		return "", "", fmt.Errorf("username %q is reserved and cannot be used for FTP", cleanUser)
	}
	if err := validateFTPPassword(password); err != nil {
		return "", "", err
	}
	cleanHome, err := sanitizeHomeDir(homeDir)
	if err != nil {
		return "", "", err
	}
	return cleanUser, cleanHome, nil
}

func (m *Manager) CreateUser(username, password, homeDir, stackName string) (*FTPUser, error) {
	cleanUser, cleanHome, err := ValidateCreateUser(username, password, homeDir)
	if err != nil {
		return nil, err
	}
	_, statErr := os.Stat(cleanHome)
	dirExisted := statErr == nil
	if !dirExisted {
		if err := os.MkdirAll(cleanHome, 0755); err != nil {
			return nil, fmt.Errorf("create chroot dir: %w", err)
		}
		// Non-writable chroot root owned by root (required when allow_writeable_chroot=NO),
		// applied only to newly created per-user chroot directories.
		_ = os.Chown(cleanHome, 0, 0)
		_ = os.Chmod(cleanHome, 0555)
	}

	if err := m.EnsureInstalled(); err != nil {
		return nil, err
	}

	nologin := "/usr/sbin/nologin"
	if _, err := os.Stat(nologin); err != nil {
		nologin = "/sbin/nologin"
	}

	// Never hijack or overwrite passwords of pre-existing OS/SSH accounts.
	if _, lookupErr := user.Lookup(cleanUser); lookupErr == nil {
		return nil, fmt.Errorf("OS user %q already exists; choose a unique FTP username", cleanUser)
	}
	if out, uErr := exec.Command("useradd", "-d", cleanHome, "-s", nologin, cleanUser).CombinedOutput(); uErr != nil {
		return nil, fmt.Errorf("useradd failed: %s", string(out))
	}

	if err := setOSPassword(cleanUser, password); err != nil {
		return nil, err
	}
	uploadDir := filepath.Join(cleanHome, cleanUser)
	_ = os.MkdirAll(uploadDir, 0755)
	if u, uErr := user.Lookup(cleanUser); uErr == nil {
		if uid, err1 := strconv.Atoi(u.Uid); err1 == nil {
			if gid, err2 := strconv.Atoi(u.Gid); err2 == nil {
				_ = os.Chown(uploadDir, uid, gid)
			}
		}
	}

	_, err = m.DB.Exec(
		`INSERT INTO ftp_users (username, home_dir, stack_name, status) VALUES (?, ?, ?, 'active')`,
		cleanUser, cleanHome, strings.TrimSpace(stackName),
	)
	if err != nil {
		return nil, err
	}

	var created FTPUser
	err = m.DB.QueryRow(
		`SELECT id, username, home_dir, stack_name, status, created_at FROM ftp_users WHERE username = ?`,
		cleanUser,
	).Scan(&created.ID, &created.Username, &created.HomeDir, &created.StackName, &created.Status, &created.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func (m *Manager) UpdatePassword(id int, password string) error {
	if err := validateFTPPassword(password); err != nil {
		return err
	}
	var username string
	if err := m.DB.QueryRow(`SELECT username FROM ftp_users WHERE id = ?`, id).Scan(&username); err != nil {
		return fmt.Errorf("ftp user not found")
	}
	return setOSPassword(username, password)
}

func (m *Manager) DeleteUser(id int) error {
	var username string
	if err := m.DB.QueryRow(`SELECT username FROM ftp_users WHERE id = ?`, id).Scan(&username); err != nil {
		return fmt.Errorf("ftp user not found")
	}
	if !reservedOSUsers[strings.ToLower(username)] {
		if u, uErr := user.Lookup(username); uErr == nil {
			if uid, pErr := strconv.Atoi(u.Uid); pErr == nil && uid >= 1000 {
				_, _ = exec.Command("userdel", username).CombinedOutput()
			}
		}
	}
	_, err := m.DB.Exec(`DELETE FROM ftp_users WHERE id = ?`, id)
	return err
}

func setOSPassword(username, password string) error {
	if err := validateFTPPassword(password); err != nil {
		return err
	}
	cmd := exec.Command("chpasswd")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("%s:%s\n", username, password))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("chpasswd failed: %s", string(out))
	}
	return nil
}
