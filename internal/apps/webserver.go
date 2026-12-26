package apps

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	validNginxSizeRe = regexp.MustCompile(`^[1-9][0-9]{0,5}[kKmMgG]?$`)
	validPHPSizeRe   = regexp.MustCompile(`^[1-9][0-9]{0,5}[KMG]?$`)
	validPHPMemoryRe = regexp.MustCompile(`^(-1|[1-9][0-9]{0,5}[KMG]?)$`)
)

type WebServerSettings struct {
	NginxInstalled         bool   `json:"nginx_installed"`
	ApacheInstalled        bool   `json:"apache_installed"`
	PHPInstalled           bool   `json:"php_installed"`
	NginxClientMaxBody     string `json:"nginx_client_max_body"`
	NginxKeepaliveTimeout  int    `json:"nginx_keepalive_timeout"`
	NginxWorkerConnections int    `json:"nginx_worker_connections"`
	NginxGzip              bool   `json:"nginx_gzip"`
	PHPMaxUpload           string `json:"php_max_upload"`
	PHPPostMaxSize         string `json:"php_post_max_size"`
	PHPMemoryLimit         string `json:"php_memory_limit"`
	PHPMaxExecutionTime    int    `json:"php_max_execution_time"`
}

func DefaultWebServerSettings() WebServerSettings {
	_, ngErr := exec.LookPath("nginx")
	_, ap1Err := exec.LookPath("apache2")
	_, ap2Err := exec.LookPath("httpd")
	_, phpErr := exec.LookPath("php")
	return WebServerSettings{
		NginxInstalled:         ngErr == nil,
		ApacheInstalled:        ap1Err == nil || ap2Err == nil,
		PHPInstalled:           phpErr == nil,
		NginxClientMaxBody:     "100M",
		NginxKeepaliveTimeout:  65,
		NginxWorkerConnections: 1024,
		NginxGzip:              true,
		PHPMaxUpload:           "64M",
		PHPPostMaxSize:         "64M",
		PHPMemoryLimit:         "256M",
		PHPMaxExecutionTime:    120,
	}
}

func ApplyWebServerSettings(s WebServerSettings) error {
	if s.NginxClientMaxBody == "" {
		s.NginxClientMaxBody = "100M"
	}
	if s.NginxKeepaliveTimeout <= 0 {
		s.NginxKeepaliveTimeout = 65
	}
	if s.PHPMaxUpload == "" {
		s.PHPMaxUpload = "64M"
	}
	if s.PHPPostMaxSize == "" {
		s.PHPPostMaxSize = "64M"
	}
	if s.PHPMemoryLimit == "" {
		s.PHPMemoryLimit = "256M"
	}
	if s.PHPMaxExecutionTime <= 0 {
		s.PHPMaxExecutionTime = 120
	}
	// Strict validation prevents Nginx / php.ini directive injection via size fields.
	if !validNginxSizeRe.MatchString(s.NginxClientMaxBody) {
		return fmt.Errorf("invalid nginx_client_max_body %q (e.g. 100M)", s.NginxClientMaxBody)
	}
	if s.NginxKeepaliveTimeout < 5 || s.NginxKeepaliveTimeout > 600 {
		return fmt.Errorf("nginx_keepalive_timeout must be between 5 and 600")
	}
	if !validPHPSizeRe.MatchString(s.PHPMaxUpload) {
		return fmt.Errorf("invalid php_max_upload %q (e.g. 64M)", s.PHPMaxUpload)
	}
	if !validPHPSizeRe.MatchString(s.PHPPostMaxSize) {
		return fmt.Errorf("invalid php_post_max_size %q (e.g. 64M)", s.PHPPostMaxSize)
	}
	if !validPHPMemoryRe.MatchString(s.PHPMemoryLimit) {
		return fmt.Errorf("invalid php_memory_limit %q (e.g. 256M)", s.PHPMemoryLimit)
	}
	if s.PHPMaxExecutionTime < 10 || s.PHPMaxExecutionTime > 3600 {
		return fmt.Errorf("php_max_execution_time must be between 10 and 3600")
	}

	// Apply Nginx global tuning if Nginx is installed
	if _, err := exec.LookPath("nginx"); err == nil {
		if _, statErr := os.Stat("/etc/nginx/conf.d"); statErr == nil {
			gzipStr := "off"
			if s.NginxGzip {
				gzipStr = "on"
			}
			conf := fmt.Sprintf("# Managed by VidexPulse Control Panel\nclient_max_body_size %s;\nkeepalive_timeout %d;\ngzip %s;\n",
				s.NginxClientMaxBody, s.NginxKeepaliveTimeout, gzipStr)
			confPath := "/etc/nginx/conf.d/vxpanel-tuning.conf"
			_ = os.WriteFile(confPath, []byte(conf), 0644)
			if out, tErr := exec.Command("nginx", "-t").CombinedOutput(); tErr != nil {
				_ = os.Remove(confPath)
				return fmt.Errorf("nginx config test failed: %s", strings.TrimSpace(string(out)))
			}
			_ = exec.Command("systemctl", "reload", "nginx").Run()
		}
	}

	// Apply PHP tuning across all installed PHP versions (/etc/php/*/fpm/conf.d and cli/conf.d)
	phpIni := fmt.Sprintf("; Managed by VidexPulse Control Panel\nupload_max_filesize = %s\npost_max_size = %s\nmemory_limit = %s\nmax_execution_time = %d\n",
		s.PHPMaxUpload, s.PHPPostMaxSize, s.PHPMemoryLimit, s.PHPMaxExecutionTime)
	if dirs, err := filepath.Glob("/etc/php/*/fpm/conf.d"); err == nil {
		for _, d := range dirs {
			_ = os.WriteFile(filepath.Join(d, "99-vxpanel.ini"), []byte(phpIni), 0644)
		}
		if units, uErr := filepath.Glob("/lib/systemd/system/php*-fpm.service"); uErr == nil {
			for _, u := range units {
				_ = exec.Command("systemctl", "reload", filepath.Base(u)).Run()
			}
		}
	}
	if _, err := os.Stat("/etc/php.d"); err == nil {
		_ = os.WriteFile("/etc/php.d/99-vxpanel.ini", []byte(phpIni), 0644)
		_ = exec.Command("systemctl", "reload", "php-fpm").Run()
	}

	// Apply Apache tuning if Apache2 is installed
	if _, err := os.Stat("/etc/apache2/conf-available"); err == nil {
		apConf := fmt.Sprintf("# Managed by VidexPulse Control Panel\nKeepAlive On\nKeepAliveTimeout %d\nLimitRequestBody 104857600\n",
			s.NginxKeepaliveTimeout)
		_ = os.WriteFile("/etc/apache2/conf-available/vxpanel-tuning.conf", []byte(apConf), 0644)
		_ = exec.Command("a2enconf", "vxpanel-tuning").Run()
		_ = exec.Command("systemctl", "reload", "apache2").Run()
	}

	return nil
}
