package mail

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

const (
	VmailRoot            = "/var/vmail"
	PostfixDomainsFile   = "/etc/postfix/virtual_domains"
	PostfixMailboxesFile = "/etc/postfix/virtual_mailboxes"
	DovecotUsersFile     = "/etc/dovecot/users"
	RoundcubeContainer   = "vxpanel_roundcube"
	RoundcubeLocalPort   = "8090"
)

var (
	mailOpMu   sync.Mutex // install / roundcube deploy jobs
	mailSyncMu sync.Mutex // Postfix/Dovecot config writes + postmap + reload (W-07)
	localRe    = regexp.MustCompile(`^[a-z0-9][a-z0-9._\-]{0,62}$`)
	domainRe  = regexp.MustCompile(`^[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9\-]{0,61}[a-z0-9])?)+$`)
	invalidPW = regexp.MustCompile(`[\x00-\x1f\x7f]`)
)

type Account struct {
	ID        int    `json:"id"`
	Email     string `json:"email"`
	Domain    string `json:"domain"`
	LocalPart string `json:"local_part"`
	QuotaMB   int    `json:"quota_mb"`
	Status    string `json:"status"`
	CreatedAt string `json:"created_at"`
}

type DNSRecord struct {
	Type     string `json:"type"`
	Host     string `json:"host"`
	Value    string `json:"value"`
	Priority string `json:"priority,omitempty"`
	Purpose  string `json:"purpose"`
}

type Status struct {
	PostfixInstalled   bool   `json:"postfix_installed"`
	PostfixActive      bool   `json:"postfix_active"`
	DovecotInstalled   bool   `json:"dovecot_installed"`
	DovecotActive      bool   `json:"dovecot_active"`
	RoundcubeRunning   bool   `json:"roundcube_running"`
	RoundcubePort      string `json:"roundcube_port"`
	AccountCount       int    `json:"account_count"`
	DomainCount        int    `json:"domain_count"`
	PendingDeleteCount int    `json:"pending_delete_count"`
	CrowdSecMailActive bool   `json:"crowdsec_mail_active"`
	FirewallBackend    string `json:"firewall_backend"`
	FirewallActive     bool   `json:"firewall_active"`
	Hostname           string `json:"hostname"`
}

// TryAcquireOp serializes mail server installation and Roundcube deployment jobs.
func TryAcquireOp() bool { return mailOpMu.TryLock() }

// ReleaseOp releases the global mail maintenance lock.
func ReleaseOp() { mailOpMu.Unlock() }

// ValidateEmail validates an email address strictly to prevent injection and path traversal.
func ValidateEmail(email string) (local, domain string, err error) {
	e := strings.ToLower(strings.TrimSpace(email))
	parts := strings.Split(e, "@")
	if len(parts) != 2 {
		return "", "", fmt.Errorf("invalid email address format (expected user@domain.com)")
	}
	local, domain = parts[0], parts[1]
	if strings.Contains(local, "..") || !localRe.MatchString(local) {
		return "", "", fmt.Errorf("invalid email username %q (use letters, numbers, '.', '-', '_')", local)
	}
	if strings.Contains(domain, "..") || !domainRe.MatchString(domain) {
		return "", "", fmt.Errorf("invalid email domain %q", domain)
	}
	return local, domain, nil
}

// ValidatePassword ensures strong enough mailbox passwords with no control characters.
func ValidatePassword(pw string) error {
	if len(pw) < 8 || len(pw) > 128 {
		return fmt.Errorf("password must be between 8 and 128 characters")
	}
	if invalidPW.MatchString(pw) {
		return fmt.Errorf("password must not contain control characters or newlines")
	}
	return nil
}

// HashPassword generates a salted Dovecot-compatible {SHA512-CRYPT} password hash via openssl stdin.
// The plaintext password is never passed as a command-line argument or stored in SQLite.
func HashPassword(pw string) (string, error) {
	if err := ValidatePassword(pw); err != nil {
		return "", err
	}
	cmd := exec.Command("openssl", "passwd", "-6", "-stdin")
	cmd.Stdin = strings.NewReader(pw + "\n")
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("openssl password hash failed: %w (%s)", err, strings.TrimSpace(stderr.String()))
	}
	h := strings.TrimSpace(out.String())
	if !strings.HasPrefix(h, "$6$") {
		return "", fmt.Errorf("unexpected hash output from openssl")
	}
	return "{SHA512-CRYPT}" + h, nil
}

func isServiceActive(name string) bool {
	return exec.Command("systemctl", "is-active", "--quiet", name).Run() == nil
}

func isRoundcubeRunning() bool {
	out, err := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", RoundcubeContainer).Output()
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

func firewallState() (backend string, active bool) {
	if _, err := exec.LookPath("ufw"); err == nil {
		out, err := exec.Command("ufw", "status").Output()
		return "ufw", err == nil && strings.Contains(strings.ToLower(string(out)), "status: active")
	}
	if _, err := exec.LookPath("firewall-cmd"); err == nil {
		return "firewalld", exec.Command("firewall-cmd", "--state").Run() == nil
	}
	return "none", false
}

func crowdsecMailCollectionsActive() bool {
	if _, err := exec.LookPath("cscli"); err != nil || !isServiceActive("crowdsec") {
		return false
	}
	if _, err := os.Stat("/etc/crowdsec/acquis.d/vxpanel-mail.yaml"); err != nil {
		return false
	}
	out, err := exec.Command("cscli", "collections", "list", "-o", "json").Output()
	if err != nil {
		return false
	}
	var parsed struct {
		Collections []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"collections"`
	}
	if json.Unmarshal(out, &parsed) != nil {
		return false
	}
	needed := map[string]bool{
		"crowdsecurity/linux":   false,
		"crowdsecurity/postfix": false,
		"crowdsecurity/dovecot": false,
	}
	for _, c := range parsed.Collections {
		if _, ok := needed[c.Name]; ok && (c.Status == "enabled" || c.Status == "") {
			needed[c.Name] = true
		}
	}
	for _, ok := range needed {
		if !ok {
			return false
		}
	}
	return true
}

func GetStatus(db *sql.DB) Status {
	_, pfErr := exec.LookPath("postfix")
	_, dvErr := exec.LookPath("dovecot")
	hostname, _ := os.Hostname()
	fwBackend, fwActive := firewallState()
	st := Status{
		PostfixInstalled:   pfErr == nil,
		PostfixActive:      isServiceActive("postfix"),
		DovecotInstalled:   dvErr == nil,
		DovecotActive:      isServiceActive("dovecot"),
		RoundcubeRunning:   isRoundcubeRunning(),
		RoundcubePort:      RoundcubeLocalPort,
		CrowdSecMailActive: crowdsecMailCollectionsActive(),
		FirewallBackend:    fwBackend,
		FirewallActive:     fwActive,
		Hostname:           hostname,
	}
	if db != nil {
		_ = db.QueryRow(`SELECT COUNT(*) FROM mail_accounts WHERE status = 'active'`).Scan(&st.AccountCount)
		_ = db.QueryRow(`SELECT COUNT(DISTINCT domain) FROM mail_accounts WHERE status = 'active'`).Scan(&st.DomainCount)
		_ = db.QueryRow(`SELECT COUNT(*) FROM mail_accounts WHERE status = 'deleting'`).Scan(&st.PendingDeleteCount)
	}
	return st
}

func ListAccounts(db *sql.DB) ([]Account, error) {
	rows, err := db.Query(`SELECT id, email, domain, local_part, quota_mb, status, created_at FROM mail_accounts ORDER BY domain ASC, local_part ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Account, 0)
	for rows.Next() {
		var a Account
		if err := rows.Scan(&a.ID, &a.Email, &a.Domain, &a.LocalPart, &a.QuotaMB, &a.Status, &a.CreatedAt); err == nil {
			out = append(out, a)
		}
	}
	return out, nil
}

func CreateAccount(db *sql.DB, email, password string, quotaMB int) (Account, error) {
	local, domain, err := ValidateEmail(email)
	if err != nil {
		return Account{}, err
	}
	if quotaMB <= 0 {
		quotaMB = 1024
	}
	if quotaMB > 102400 {
		quotaMB = 102400
	}
	hash, err := HashPassword(password)
	if err != nil {
		return Account{}, err
	}
	fullEmail := local + "@" + domain
	res, err := db.Exec(
		`INSERT INTO mail_accounts (email, domain, local_part, password_hash, quota_mb, status) VALUES (?, ?, ?, ?, ?, 'active')`,
		fullEmail, domain, local, hash, quotaMB,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return Account{}, fmt.Errorf("email account %s already exists", fullEmail)
		}
		return Account{}, err
	}
	id, _ := res.LastInsertId()
	maildir := filepath.Join(VmailRoot, domain, local)
	_ = os.MkdirAll(maildir, 0770)
	if err := SyncConfigs(db); err != nil {
		return Account{ID: int(id), Email: fullEmail, Domain: domain, LocalPart: local, QuotaMB: quotaMB, Status: "active"},
			fmt.Errorf("account created, but mail configuration sync failed: %w", err)
	}
	return Account{
		ID:        int(id),
		Email:     fullEmail,
		Domain:    domain,
		LocalPart: local,
		QuotaMB:   quotaMB,
		Status:    "active",
	}, nil
}

func UpdatePassword(db *sql.DB, id int, newPassword string) (string, error) {
	var email string
	if err := db.QueryRow(`SELECT email FROM mail_accounts WHERE id = ?`, id).Scan(&email); err != nil {
		return "", fmt.Errorf("mail account not found")
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return "", err
	}
	if _, err := db.Exec(`UPDATE mail_accounts SET password_hash = ? WHERE id = ?`, hash, id); err != nil {
		return "", err
	}
	if err := SyncConfigs(db); err != nil {
		return email, fmt.Errorf("password updated in database, but mail configuration sync failed: %w", err)
	}
	return email, nil
}

func DeleteAccount(db *sql.DB, id int) (string, error) {
	var email, domain, local string
	if err := db.QueryRow(`SELECT email, domain, local_part FROM mail_accounts WHERE id = ?`, id).Scan(&email, &domain, &local); err != nil {
		return "", fmt.Errorf("mail account not found")
	}
	// Mark inactive and sync BEFORE removing Maildir or row so deleted accounts cannot stay
	// authenticatable in Dovecot if SyncConfigs fails (W-09).
	if _, err := db.Exec(`UPDATE mail_accounts SET status = 'deleting' WHERE id = ?`, id); err != nil {
		return "", err
	}
	if err := SyncConfigs(db); err != nil {
		return email, fmt.Errorf("account marked for deletion, but mail sync failed (retry sync): %w", err)
	}
	// Safely remove Maildir strictly under VmailRoot without following symlinks
	target := filepath.Clean(filepath.Join(VmailRoot, domain, local))
	cleanRoot := filepath.Clean(VmailRoot) + string(os.PathSeparator)
	if strings.HasPrefix(target, cleanRoot) {
		if fi, lErr := os.Lstat(target); lErr == nil && fi.Mode()&os.ModeSymlink == 0 {
			_ = os.RemoveAll(target)
		}
	}
	if _, err := db.Exec(`DELETE FROM mail_accounts WHERE id = ?`, id); err != nil {
		return email, err
	}
	return email, nil
}

// DeleteDomainAccounts removes all mailboxes and Maildirs for a deleted domain (W-11).
func DeleteDomainAccounts(db *sql.DB, domain string) (int, error) {
	d := strings.ToLower(strings.TrimSpace(domain))
	rows, err := db.Query(`SELECT id, local_part FROM mail_accounts WHERE domain = ?`, d)
	if err != nil {
		return 0, err
	}
	type item struct {
		id    int
		local string
	}
	var items []item
	for rows.Next() {
		var it item
		if rows.Scan(&it.id, &it.local) == nil {
			items = append(items, it)
		}
	}
	rows.Close()
	if len(items) == 0 {
		return 0, nil
	}
	if _, err := db.Exec(`UPDATE mail_accounts SET status = 'deleting' WHERE domain = ?`, d); err != nil {
		return 0, err
	}
	if err := SyncConfigs(db); err != nil {
		return 0, fmt.Errorf("mail sync failed purging domain %s: %w", d, err)
	}
	cleanRoot := filepath.Clean(VmailRoot) + string(os.PathSeparator)
	for _, it := range items {
		target := filepath.Clean(filepath.Join(VmailRoot, d, it.local))
		if strings.HasPrefix(target, cleanRoot) {
			if fi, lErr := os.Lstat(target); lErr == nil && fi.Mode()&os.ModeSymlink == 0 {
				_ = os.RemoveAll(target)
			}
		}
	}
	_, err = db.Exec(`DELETE FROM mail_accounts WHERE domain = ?`, d)
	return len(items), err
}

// RenderConfigs builds Postfix virtual domain/mailbox maps and Dovecot passwd-file contents.
func RenderConfigs(db *sql.DB) (virtualDomains, virtualMailboxes, dovecotUsers string, err error) {
	rows, err := db.Query(`SELECT email, domain, local_part, password_hash, quota_mb FROM mail_accounts WHERE status = 'active' ORDER BY domain ASC, local_part ASC`)
	if err != nil {
		return "", "", "", err
	}
	defer rows.Close()

	domainSet := make(map[string]bool)
	var mbBuf, dvBuf strings.Builder
	for rows.Next() {
		var email, domain, local, hash string
		var quotaMB int
		if err := rows.Scan(&email, &domain, &local, &hash, &quotaMB); err != nil {
			continue
		}
		domainSet[domain] = true
		mbBuf.WriteString(fmt.Sprintf("%s %s/%s/\n", email, domain, local))
		dvBuf.WriteString(fmt.Sprintf("%s:%s:5000:5000::%s/%s/%s::userdb_quota_rule=*:storage=%dM\n",
			email, hash, VmailRoot, domain, local, quotaMB))
	}

	var domBuf strings.Builder
	for d := range domainSet {
		domBuf.WriteString(d + " OK\n")
	}
	return domBuf.String(), mbBuf.String(), dvBuf.String(), nil
}

// SyncConfigs atomically updates Postfix and Dovecot map files and reloads services if running.
// Serialized by mailSyncMu so concurrent requests never interleave temp files or postmap DB writes (W-07).
func SyncConfigs(db *sql.DB) error {
	mailSyncMu.Lock()
	defer mailSyncMu.Unlock()

	domains, mailboxes, dovecotUsers, err := RenderConfigs(db)
	if err != nil {
		return err
	}
	if _, err := os.Stat("/etc/postfix"); err == nil {
		if err := writeAtomic(PostfixDomainsFile, []byte(domains), 0644); err != nil {
			return err
		}
		if err := writeAtomic(PostfixMailboxesFile, []byte(mailboxes), 0644); err != nil {
			return err
		}
		if _, err := exec.LookPath("postmap"); err == nil {
			if out, err := exec.Command("postmap", PostfixDomainsFile).CombinedOutput(); err != nil {
				return fmt.Errorf("postmap virtual_domains failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
			if out, err := exec.Command("postmap", PostfixMailboxesFile).CombinedOutput(); err != nil {
				return fmt.Errorf("postmap virtual_mailboxes failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
		if isServiceActive("postfix") {
			if out, err := exec.Command("systemctl", "reload", "postfix").CombinedOutput(); err != nil {
				return fmt.Errorf("postfix reload failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}
	if _, err := os.Stat("/etc/dovecot"); err == nil {
		if err := writeAtomic(DovecotUsersFile, []byte(dovecotUsers), 0640); err != nil {
			return err
		}
		if isServiceActive("dovecot") {
			if out, err := exec.Command("systemctl", "reload", "dovecot").CombinedOutput(); err != nil {
				return fmt.Errorf("dovecot reload failed: %w (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}
	return nil
}

// InstallMailStack installs and configures Postfix (SMTP) + Dovecot (IMAP/POP3/SASL) with virtual Maildir accounts.
func InstallMailStack(db *sql.DB) error {
	if _, err := exec.LookPath("apt-get"); err != nil {
		return fmt.Errorf("automated mail install currently supports Debian/Ubuntu (apt-get)")
	}
	upd := exec.Command("apt-get", "update")
	upd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if out, err := upd.CombinedOutput(); err != nil {
		return fmt.Errorf("apt-get update failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	inst := exec.Command("apt-get", "install", "-y", "postfix", "dovecot-imapd", "dovecot-pop3d", "dovecot-lmtpd")
	inst.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive")
	if out, err := inst.CombinedOutput(); err != nil {
		return fmt.Errorf("install postfix/dovecot failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	// Create dedicated vmail user/group (uid/gid 5000)
	_ = exec.Command("groupadd", "-g", "5000", "vmail").Run()
	_ = exec.Command("useradd", "-g", "vmail", "-u", "5000", "-d", VmailRoot, "-s", "/usr/sbin/nologin", "vmail").Run()
	if err := os.MkdirAll(VmailRoot, 0770); err != nil {
		return err
	}
	_ = exec.Command("chown", "-R", "vmail:vmail", VmailRoot).Run()

	// Configure Dovecot passwd-file + Maildir + Postfix SASL socket.
	// Security note (W-02): the SASL socket is owned by postfix:postfix (0660) so Postfix smtpd can
	// authenticate SMTP clients. Pair with auth_failure_delay + auth_verbose + smtpd_tls_auth_only
	// so credentials are never sent in clear text and brute-force attempts are slowed and logged.
	dovecotCfg := `# Managed by VidexPulse - Dovecot virtual mailbox config
protocols = imap pop3 lmtp
mail_location = maildir:` + VmailRoot + `/%d/%n
auth_mechanisms = plain login
auth_failure_delay = 2 secs
auth_verbose = yes
passdb {
  driver = passwd-file
  args = scheme=SHA512-CRYPT ` + DovecotUsersFile + `
}
userdb {
  driver = passwd-file
  args = username_format=%u ` + DovecotUsersFile + `
}
service auth {
  unix_listener /var/spool/postfix/private/auth {
    mode = 0660
    user = postfix
    group = postfix
  }
}
service lmtp {
  unix_listener /var/spool/postfix/private/dovecot-lmtp {
    mode = 0600
    user = postfix
    group = postfix
  }
}
ssl = yes
`
	if err := writeAtomic("/etc/dovecot/conf.d/99-vxpanel.conf", []byte(dovecotCfg), 0644); err != nil {
		return err
	}

	// Configure Postfix virtual domains, SASL, submission (587), and SMTPS (465)
	postconfCmds := [][]string{
		{"-e", "virtual_mailbox_domains = hash:" + PostfixDomainsFile},
		{"-e", "virtual_mailbox_base = " + VmailRoot},
		{"-e", "virtual_mailbox_maps = hash:" + PostfixMailboxesFile},
		{"-e", "virtual_minimum_uid = 100"},
		{"-e", "virtual_uid_maps = static:5000"},
		{"-e", "virtual_gid_maps = static:5000"},
		{"-e", "virtual_transport = lmtp:unix:private/dovecot-lmtp"},
		{"-e", "smtpd_sasl_type = dovecot"},
		{"-e", "smtpd_sasl_path = private/auth"},
		{"-e", "smtpd_sasl_auth_enable = yes"},
		{"-e", "smtpd_sasl_security_options = noanonymous"},
		{"-e", "smtpd_sasl_tls_security_options = noanonymous"},
		{"-e", "smtpd_tls_auth_only = yes"},
		{"-e", "broken_sasl_auth_clients = no"},
		{"-e", "smtpd_recipient_restrictions = permit_sasl_authenticated, permit_mynetworks, reject_unauth_destination"},
		{"-e", "smtpd_tls_security_level = may"},
		{"-e", "smtp_tls_security_level = may"},
	}
	for _, args := range postconfCmds {
		if out, err := exec.Command("postconf", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("postconf %v failed: %w (%s)", args, err, strings.TrimSpace(string(out)))
		}
	}

	if err := SyncConfigs(db); err != nil {
		return err
	}
	_ = exec.Command("systemctl", "enable", "--now", "dovecot").Run()
	_ = exec.Command("systemctl", "enable", "--now", "postfix").Run()
	// Install required CrowdSec hub collections BEFORE writing the acquis file and reloading (W-20).
	// Without crowdsecurity/linux (syslog-logs), crowdsecurity/postfix, and crowdsecurity/dovecot,
	// /var/log/mail.log lines would be read and discarded with no parser or banning scenario.
	// Note: once vxpanel-mail.yaml exists, `cscli setup` will skip/bail on manually-created acquis files;
	// add future collections directly with `cscli collections install`.
	if _, err := exec.LookPath("cscli"); err == nil {
		if out, err := exec.Command("cscli", "hub", "update").CombinedOutput(); err != nil {
			log.Printf("[Mail] warning: cscli hub update failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
		for _, col := range []string{"crowdsecurity/linux", "crowdsecurity/postfix", "crowdsecurity/dovecot"} {
			if out, err := exec.Command("cscli", "collections", "install", col).CombinedOutput(); err != nil {
				log.Printf("[Mail] warning: could not install CrowdSec collection %s: %v (%s)", col, err, strings.TrimSpace(string(out)))
			}
		}
	}
	// Wire /var/log/mail.log into CrowdSec so Dovecot/Postfix auth_verbose SASL failures
	// are actively monitored and banned on brute-force attempts (W-02, W-20).
	if _, err := os.Stat("/etc/crowdsec/acquis.d"); err == nil {
		acquis := "filenames:\n  - /var/log/mail.log\nlabels:\n  type: syslog\n"
		if err := writeAtomic("/etc/crowdsec/acquis.d/vxpanel-mail.yaml", []byte(acquis), 0644); err != nil {
			log.Printf("[Mail] warning: failed to write CrowdSec mail acquis file: %v", err)
		} else if isServiceActive("crowdsec") {
			if out, err := exec.Command("systemctl", "reload", "crowdsec").CombinedOutput(); err != nil {
				log.Printf("[Mail] warning: failed to reload CrowdSec after mail acquis update: %v (%s)", err, strings.TrimSpace(string(out)))
			}
		}
	}
	// Open mail ports in UFW or firewalld when installed so Postfix/Dovecot are immediately reachable (W-17, W-22).
	fwBackend, fwActive := firewallState()
	if fwBackend == "ufw" {
		if !fwActive {
			log.Printf("[Mail] warning: ufw is installed but inactive; rules recorded but not enforced")
		}
		for _, port := range []string{"25", "465", "587", "993", "995"} {
			if out, err := exec.Command("ufw", "allow", port+"/tcp", "comment", "VidexPulse Mail").CombinedOutput(); err != nil {
				log.Printf("[Mail] warning: ufw allow %s/tcp failed: %v (%s)", port, err, strings.TrimSpace(string(out)))
			}
		}
	} else if fwBackend == "firewalld" {
		if !fwActive {
			log.Printf("[Mail] warning: firewalld is installed but inactive; rules may not take effect until started")
		}
		for _, port := range []string{"25", "465", "587", "993", "995"} {
			if out, err := exec.Command("firewall-cmd", "--permanent", "--add-port="+port+"/tcp").CombinedOutput(); err != nil {
				log.Printf("[Mail] warning: firewall-cmd add-port %s/tcp failed: %v (%s)", port, err, strings.TrimSpace(string(out)))
			}
		}
		if out, err := exec.Command("firewall-cmd", "--reload").CombinedOutput(); err != nil {
			log.Printf("[Mail] warning: firewall-cmd reload failed: %v (%s)", err, strings.TrimSpace(string(out)))
		}
	}
	return nil
}

// DeployRoundcube deploys Roundcube Webmail as a local Docker container bound to 127.0.0.1:8090.
func DeployRoundcube(mailHost string) error {
	mailHost = strings.TrimSpace(mailHost)
	if mailHost == "" {
		mailHost = "host.docker.internal"
	}
	if !domainRe.MatchString(strings.ToLower(mailHost)) && mailHost != "host.docker.internal" {
		return fmt.Errorf("invalid mail host %q", mailHost)
	}
	// Remove existing container cleanly if redeploying
	_ = exec.Command("docker", "rm", "-f", RoundcubeContainer).Run()
	args := []string{
		"run", "-d",
		"--name", RoundcubeContainer,
		"--restart", "unless-stopped",
		"--security-opt", "no-new-privileges:true",
		"--cap-drop", "ALL",
		"--cap-add", "CHOWN",
		"--cap-add", "SETUID",
		"--cap-add", "SETGID",
		"--cap-add", "NET_BIND_SERVICE",
		"--add-host", "host.docker.internal:host-gateway",
		"-p", "127.0.0.1:" + RoundcubeLocalPort + ":80",
		"-e", "ROUNDCUBEMAIL_DEFAULT_HOST=tls://" + mailHost,
		"-e", "ROUNDCUBEMAIL_DEFAULT_PORT=143",
		"-e", "ROUNDCUBEMAIL_SMTP_SERVER=tls://" + mailHost,
		"-e", "ROUNDCUBEMAIL_SMTP_PORT=587",
		"-v", "vxpanel_roundcube_data:/var/www/html/temp",
		"roundcube/roundcubemail:1.6.11-apache",
	}
	if out, err := exec.Command("docker", args...).CombinedOutput(); err != nil {
		return fmt.Errorf("deploy roundcube failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// GenerateDNSRecords returns recommended DNS records for deliverability.
func GenerateDNSRecords(domain, mailHost, serverIP string) []DNSRecord {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "" {
		d = "yourdomain.com"
	}
	if mailHost == "" {
		mailHost = "mail." + d
	}
	if serverIP == "" {
		serverIP = "YOUR_SERVER_IP"
	}
	return []DNSRecord{
		{Type: "A", Host: mailHost, Value: serverIP, Purpose: "Points mail hostname to your server"},
		{Type: "MX", Host: d, Value: mailHost, Priority: "10", Purpose: "Routes incoming emails to Postfix"},
		{Type: "TXT", Host: d, Value: "v=spf1 mx a:" + mailHost + " -all", Purpose: "SPF record authorizing your server to send email"},
		{Type: "TXT", Host: "_dmarc." + d, Value: "v=DMARC1; p=quarantine; rua=mailto:postmaster@" + d, Purpose: "DMARC policy for spam protection & reporting"},
		{Type: "TXT", Host: "default._domainkey." + d, Value: "v=DKIM1; k=rsa; p=<YOUR_OPENDKIM_PUBLIC_KEY>", Purpose: "DKIM signing key (recommended for Gmail/Outlook delivery)"},
	}
}

func writeAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
