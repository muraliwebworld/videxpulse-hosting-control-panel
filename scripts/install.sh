#!/usr/bin/env bash
# ==============================================================================
# VXPanel (Videxpulse Web Panel) - Universal OS Bootstrap & Hardening Installer
# Supports: Ubuntu 22.04/24.04 LTS | AlmaLinux / Rocky / RHEL 8 & 9
# Usage:
#   curl -fsSL https://get.vxpanel.dev/install.sh | sudo bash
#   curl -fsSL https://get.vxpanel.dev/install.sh | sudo bash -s -- --with-nginx --port 8443
# ==============================================================================

set -euo pipefail

# --- Configuration & Defaults ---
VXPANEL_VERSION="${VXPANEL_VERSION:-latest}"
VXPANEL_PORT="${VXPANEL_PORT:-8443}"
INSTALL_NGINX=false
SKIP_FIREWALL=false
GITHUB_REPO="muraliwebworld/videxpulse-hosting-control-panel"

BIN_PATH="/usr/local/bin/vxpanel"
DATA_DIR="/var/lib/vxpanel"
CONFIG_DIR="/etc/vxpanel"
LOG_DIR="/var/log/vxpanel"
SYSTEMD_UNIT="/etc/systemd/system/vxpanel.service"

# --- Terminal Colors ---
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'

log_info() { echo -e "${BLUE}[VXPanel]${NC} $1"; }
log_ok()   { echo -e "${GREEN}[ OK ]${NC} $1"; }
log_warn() { echo -e "${YELLOW}[ WARN ]${NC} $1"; }
log_err()  { echo -e "${RED}[ ERROR ]${NC} $1" >&2; }

# --- Parse CLI Flags ---
while [[ $# -gt 0 ]]; do
  case "$1" in
    --with-nginx)
      INSTALL_NGINX=true
      shift
      ;;
    --port)
      VXPANEL_PORT="$2"
      shift 2
      ;;
    --version)
      VXPANEL_VERSION="$2"
      shift 2
      ;;
    --skip-firewall)
      SKIP_FIREWALL=true
      shift
      ;;
    *)
      log_err "Unknown option: $1"
      exit 1
      ;;
  esac
done

# --- 1. Root & Architecture Verification ---
check_root() {
  if [[ "${EUID}" -ne 0 ]]; then
    log_err "This installer must be run as root. Use: sudo bash install.sh"
    exit 1
  fi
}

detect_arch() {
  local raw_arch
  raw_arch="$(uname -m)"
  case "${raw_arch}" in
    x86_64|amd64) ARCH="amd64" ;;
    aarch64|arm64) ARCH="arm64" ;;
    *)
      log_err "Unsupported CPU architecture: ${raw_arch}"
      exit 1
      ;;
  esac
  log_info "Detected architecture: ${ARCH}"
}

# --- 2. Operating System Detection ---
detect_os() {
  if [[ ! -f /etc/os-release ]]; then
    log_err "Cannot detect OS (/etc/os-release missing)."
    exit 1
  fi

  # shellcheck disable=SC1091
  source /etc/os-release
  OS_ID="${ID:-unknown}"
  OS_VERSION_ID="${VERSION_ID:-0}"
  OS_MAJOR="${OS_VERSION_ID%%.*}"

  case "${OS_ID}" in
    ubuntu)
      OS_FAMILY="debian"
      if [[ "${OS_VERSION_ID}" != "22.04" && "${OS_VERSION_ID}" != "24.04" ]]; then
        log_warn "Ubuntu ${OS_VERSION_ID} detected. Officially tested on 22.04 and 24.04 LTS."
      fi
      ;;
    almalinux|rocky|rhel)
      OS_FAMILY="rhel"
      if [[ "${OS_MAJOR}" -lt 8 ]]; then
        log_err "AlmaLinux/RHEL 8 or 9 is required (detected ${OS_VERSION_ID})."
        exit 1
      fi
      ;;
    *)
      log_err "Unsupported OS: ${OS_ID}. VXPanel supports Ubuntu and AlmaLinux."
      exit 1
      ;;
  esac
  log_info "Detected OS: ${PRETTY_NAME} (Family: ${OS_FAMILY})"
}

# --- 3. Base Dependencies & Time Sync ---
install_base_packages() {
  log_info "Installing base utilities, curl, git, sqlite3, and time sync..."
  if [[ "${OS_FAMILY}" == "debian" ]]; then
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq
    apt-get install -y -qq curl wget git jq unzip tar ca-certificates gnupg \
      lsb-release sqlite3 acl chrony unattended-upgrades apt-transport-https
    systemctl enable --now chrony
  else
    dnf install -y -q epel-release
    dnf install -y -q curl wget git jq unzip tar ca-certificates gnupg2 \
      sqlite acl chrony policycoreutils-python-utils dnf-automatic firewalld
    systemctl enable --now chronyd
    systemctl enable --now dnf-automatic.timer
  fi
  log_ok "Base system packages installed."
}

# --- 4. Docker Engine & Compose Plugin ---
install_docker() {
  if command -v docker &>/dev/null; then
    log_ok "Docker already installed ($(docker --version))."
  else
    log_info "Installing official Docker Engine & Compose plugin..."
    curl -fsSL https://get.docker.com | sh
  fi

  mkdir -p /etc/docker
  cat <<'EOF' > /etc/docker/daemon.json
{
  "log-driver": "json-file",
  "log-opts": {
    "max-size": "20m",
    "max-file": "3"
  },
  "live-restore": true
}
EOF

  systemctl enable --now docker
  docker network inspect videxpulse_net >/dev/null 2>&1 || docker network create videxpulse_net
  log_ok "Docker Engine ready with 'videxpulse_net' bridge network."
}

# --- 5. Reverse Proxy Layer (Caddy Default + Optional Nginx) ---
install_proxies() {
  log_info "Installing Caddy reverse proxy..."
  if [[ "${OS_FAMILY}" == "debian" ]]; then
    if ! command -v caddy &>/dev/null; then
      curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
      curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' | tee /etc/apt/sources.list.d/caddy-stable.list >/dev/null
      apt-get update -qq
      apt-get install -y -qq caddy
    fi
  else
    if ! command -v caddy &>/dev/null; then
      dnf install -y -q 'dnf-command(copr)'
      dnf copr enable -y @caddy/caddy
      dnf install -y -q caddy
    fi
  fi
  systemctl enable --now caddy
  log_ok "Caddy installed and running."

  if [[ "${INSTALL_NGINX}" == "true" ]]; then
    log_info "Installing Nginx alongside Caddy (--with-nginx specified)..."
    if [[ "${OS_FAMILY}" == "debian" ]]; then
      apt-get install -y -qq nginx
      rm -f /etc/nginx/sites-enabled/default
    else
      dnf install -y -q nginx
      if [[ -f /etc/nginx/nginx.conf ]]; then
        sed -i -E 's/^([[:space:]]*)listen[[:space:]]+80;/\1listen       127.0.0.1:18080;/g; s/^([[:space:]]*)listen[[:space:]]+\[::\]:80;/\1# listen       [::]:80; (disabled: Caddy terminates IPv6 edge TLS)/g; s/^([[:space:]]*)listen[[:space:]]+\[::1\]:18080;/\1# listen       [::1]:18080; (disabled: IPv4 loopback only)/g' /etc/nginx/nginx.conf || true
      fi
    fi
    mkdir -p "${CONFIG_DIR}/nginx/sites-enabled"
    if [[ -f /etc/nginx/nginx.conf ]] && ! grep -q "${CONFIG_DIR}/nginx/sites-enabled" /etc/nginx/nginx.conf; then
      sed -i "s|include /etc/nginx/conf.d/\*.conf;|include /etc/nginx/conf.d/*.conf;\n    include ${CONFIG_DIR}/nginx/sites-enabled/*.conf;|" /etc/nginx/nginx.conf || true
    fi
    systemctl enable --now nginx || true
    log_ok "Nginx installed and active (backend listener on 127.0.0.1:18080 behind Caddy Edge TLS)."
  fi
}

# --- 6. Security Hardening (CrowdSec, Firewall, SELinux, Kernel Sysctl) ---
harden_system() {
  log_info "Applying security hardening (CrowdSec + Firewall + Kernel sysctl)..."

  # A. Install CrowdSec Threat Intelligence & IPS
  if ! command -v cscli &>/dev/null; then
    curl -s https://install.crowdsec.net | sh
    if [[ "${OS_FAMILY}" == "debian" ]]; then
      apt-get install -y -qq crowdsec crowdsec-firewall-bouncer-iptables
    else
      dnf install -y -q crowdsec crowdsec-firewall-bouncer-nftables
    fi
    systemctl enable --now crowdsec
  fi
  log_ok "CrowdSec IPS active."

  # A2. Trivy is installed on-demand with SHA-256 verification from the Vuln Scanner UI
  log_info "Trivy scanner can be installed with SHA-256 verification from Security -> Vuln Scanner."

  # B. Kernel Network Hardening
  cat <<'EOF' > /etc/sysctl.d/99-vxpanel-hardening.conf
# Anti-spoofing & SYN flood protection
net.ipv4.tcp_syncookies = 1
net.ipv4.conf.all.rp_filter = 1
net.ipv4.conf.default.rp_filter = 1

# Disable ICMP redirects & source routing
net.ipv4.conf.all.accept_redirects = 0
net.ipv6.conf.all.accept_redirects = 0
net.ipv4.conf.all.send_redirects = 0
net.ipv4.conf.all.accept_source_route = 0

# Increase connection tracking & file descriptors for AI/n8n/Proxy workloads
fs.file-max = 2097152
net.core.somaxconn = 65535
EOF
  sysctl --system >/dev/null
  log_ok "Kernel network hardening applied."

  # C. SELinux Booleans for AlmaLinux / RHEL
  if [[ "${OS_FAMILY}" == "rhel" ]] && command -v setsebool &>/dev/null; then
    if [[ "$(getenforce)" != "Disabled" ]]; then
      log_info "Configuring SELinux booleans for reverse proxy & containers..."
      setsebool -P httpd_can_network_connect 1
      setsebool -P httpd_can_network_relay 1
      setsebool -P container_manage_cgroup 1
      log_ok "SELinux booleans updated."
    fi
  fi

  # D. Host Firewall (UFW vs Firewalld)
  if [[ "${SKIP_FIREWALL}" == "true" ]]; then
    log_warn "Skipping firewall setup (--skip-firewall)."
    return
  fi

  local ssh_port
  ssh_port="$(grep -E '^Port ' /etc/ssh/sshd_config | awk '{print $2}' | head -n1 || true)"
  ssh_port="${ssh_port:-22}"

  if [[ "${OS_FAMILY}" == "debian" ]]; then
    ufw --force reset >/dev/null
    ufw default deny incoming >/dev/null
    ufw default allow outgoing >/dev/null
    ufw allow "${ssh_port}/tcp" comment 'SSH' >/dev/null
    ufw allow 80/tcp comment 'HTTP' >/dev/null
    ufw allow 443/tcp comment 'HTTPS' >/dev/null
    ufw allow 443/udp comment 'HTTP3-QUIC' >/dev/null
    ufw allow "${VXPANEL_PORT}/tcp" comment 'VXPanel UI' >/dev/null
    ufw --force enable >/dev/null
    log_ok "UFW configured (Allowed: SSH ${ssh_port}, 80, 443, VXPanel ${VXPANEL_PORT})."
  else
    if ! command -v firewall-cmd &>/dev/null || ! systemctl list-unit-files firewalld.service &>/dev/null; then
      log_info "Installing firewalld..."
      dnf install -y -q firewalld
    fi
    systemctl enable --now firewalld
    firewall-cmd --permanent --add-port="${ssh_port}/tcp" >/dev/null
    firewall-cmd --permanent --add-service=http >/dev/null
    firewall-cmd --permanent --add-service=https >/dev/null
    firewall-cmd --permanent --add-port=443/udp >/dev/null
    firewall-cmd --permanent --add-port="${VXPANEL_PORT}/tcp" >/dev/null
    firewall-cmd --reload >/dev/null
    log_ok "Firewalld configured (Allowed: SSH ${ssh_port}, 80, 443, VXPanel ${VXPANEL_PORT})."
  fi
}

# --- 7. Directory Structure, Config & Binary Installation ---
setup_vxpanel() {
  log_info "Setting up VXPanel directories and configuration..."
  mkdir -p "${DATA_DIR}/backups" "${DATA_DIR}/stacks" "${CONFIG_DIR}/certs" "${LOG_DIR}"
  chmod 700 "${DATA_DIR}" "${CONFIG_DIR}"
  # Shared HTTP-01 ACME webroot sits outside ${DATA_DIR} (0700) so unprivileged caddy can serve challenges (N-17).
  mkdir -p /var/lib/vxpanel-acme/.well-known/acme-challenge
  chmod 755 /var/lib/vxpanel-acme /var/lib/vxpanel-acme/.well-known /var/lib/vxpanel-acme/.well-known/acme-challenge
  # ModSecurity v3 ruleset directory for Nginx Web Firewall (optional, populated from panel UI or installer)
  mkdir -p /etc/nginx/modsec/profiles /etc/nginx/modsec/sites
  chmod 750 /etc/nginx/modsec /etc/nginx/modsec/profiles /etc/nginx/modsec/sites || true

  local jwt_secret api_token admin_pass
  jwt_secret="$(openssl rand -hex 32)"
  api_token="$(openssl rand -hex 24)"
  admin_pass="$(openssl rand -base64 16 | tr -dc 'a-zA-Z0-9' | head -c 16)"

  if [[ ! -f "${CONFIG_DIR}/config.env" ]]; then
    cat <<EOF > "${CONFIG_DIR}/config.env"
VXPANEL_PORT=${VXPANEL_PORT}
VXPANEL_DATA_DIR=${DATA_DIR}
VXPANEL_DB_PATH=${DATA_DIR}/vxpanel.db
VXPANEL_JWT_SECRET=${jwt_secret}
VXPANEL_API_TOKEN=${api_token}
VXPANEL_ADMIN_PASS=${admin_pass}
VXPANEL_OS_FAMILY=${OS_FAMILY}
VXPANEL_DEFAULT_PROXY=caddy
VXPANEL_TLS_CERT=${CONFIG_DIR}/certs/vxpanel.crt
VXPANEL_TLS_KEY=${CONFIG_DIR}/certs/vxpanel.key
EOF
    chmod 600 "${CONFIG_DIR}/config.env"
  fi

  # Download compiled Go release binary (or use local build if present during dev)
  if [[ -f "./vxpanel" ]]; then
    log_info "Local ./vxpanel binary found; installing to ${BIN_PATH}..."
    install -m 0755 ./vxpanel "${BIN_PATH}"
  else
    local download_url
    if [[ "${VXPANEL_VERSION}" == "latest" ]]; then
      download_url="https://github.com/${GITHUB_REPO}/releases/latest/download/vxpanel-linux-${ARCH}"
    else
      download_url="https://github.com/${GITHUB_REPO}/releases/download/${VXPANEL_VERSION}/vxpanel-linux-${ARCH}"
    fi

    log_info "Downloading VXPanel binary from ${download_url}..."
    if ! curl -fsSL "${download_url}" -o "${BIN_PATH}"; then
      log_warn "Release binary not yet published at ${download_url}."
      log_warn "Place your compiled Go binary at ${BIN_PATH} and run: systemctl start vxpanel"
      touch "${BIN_PATH}"
    fi
    chmod 0755 "${BIN_PATH}"
  fi

  if [[ -d /usr/bin ]]; then
    ln -sf "${BIN_PATH}" /usr/bin/vxpanel
  fi

  if [[ -s "${BIN_PATH}" ]]; then
    "${BIN_PATH}" reset-password "${admin_pass}" >/dev/null 2>&1 || true
  fi

  # Create Systemd Unit
  cat <<EOF > "${SYSTEMD_UNIT}"
[Unit]
Description=VXPanel - Videxpulse AI-Native Web Control Panel
Documentation=https://docs.vxpanel.dev
After=network-online.target docker.service caddy.service
Wants=network-online.target

[Service]
Type=simple
User=root
Group=root
EnvironmentFile=${CONFIG_DIR}/config.env
ExecStart=${BIN_PATH} serve
Restart=always
RestartSec=3
LimitNOFILE=1048576

# Allow full host administration & Browser Terminal apt/dnf upgrades
NoNewPrivileges=false

StandardOutput=append:${LOG_DIR}/vxpanel.log
StandardError=append:${LOG_DIR}/vxpanel-error.log

[Install]
WantedBy=multi-user.target
EOF

  systemctl daemon-reload
  if [[ -s "${BIN_PATH}" ]]; then
    systemctl enable --now vxpanel
  else
    systemctl enable vxpanel
  fi

  # Summary Output
  local server_ip
  server_ip="$(curl -fsSL -4 https://ifconfig.me || hostname -I | awk '{print $1}')"

  local creds_file="${CONFIG_DIR}/initial-credentials.txt"
  cat > "${creds_file}" <<EOF
VXPANEL_ADMIN_USER=admin
VXPANEL_ADMIN_PASS=${admin_pass}
VXPANEL_API_TOKEN=${api_token}
EOF
  chmod 600 "${creds_file}"

  echo ""
  echo -e "${GREEN}==================================================================${NC}"
  echo -e "${GREEN}  VXPanel (Videxpulse Web Panel) Bootstrap Complete!${NC}"
  echo -e "${GREEN}==================================================================${NC}"
  echo -e "  Panel URL      : ${BLUE}https://${server_ip}:${VXPANEL_PORT}${NC}"
  echo -e "  OS Family      : ${OS_FAMILY} (${ARCH})"
  echo -e "  Default Proxy  : Caddy (Nginx installed: ${INSTALL_NGINX})"
  echo -e "  Security Stack : CrowdSec IPS + Kernel Sysctl + Host Firewall"
  echo -e "  Config File    : ${CONFIG_DIR}/config.env"
  echo -e "  Credentials    : ${YELLOW}${creds_file}${NC} (mode 0600 — read & delete after login)"
  echo -e "${GREEN}------------------------------------------------------------------${NC}"
  echo -e "  ${YELLOW}Cloud Firewall / AWS Lightsail / EC2 Networking (Required Ports):${NC}"
  echo -e "    22/tcp            SSH"
  echo -e "    80/tcp            HTTP & Let's Encrypt / ACME SSL"
  echo -e "    443/tcp + udp     HTTPS & HTTP/3 (Caddy / Nginx)"
  echo -e "    ${VXPANEL_PORT}/tcp          Initial Panel Setup (https://${server_ip}:${VXPANEL_PORT})"
  echo -e "    21/tcp            FTP (optional, + 40000-40100/tcp passive)"
  echo -e "  ${BLUE}Lightsail Tip:${NC} Instance -> Networking -> IPv4 Firewall -> + Add rule -> Custom -> TCP -> ${VXPANEL_PORT}"
  echo -e "  ${BLUE}Next Step    :${NC} Map a domain (e.g. panel.yourdomain.com -> 127.0.0.1:${VXPANEL_PORT}), then close ${VXPANEL_PORT}/tcp."
  echo -e "${GREEN}==================================================================${NC}"
}

# --- Main Execution ---
main() {
  check_root
  detect_arch
  detect_os
  install_base_packages
  install_docker
  install_proxies
  harden_system
  setup_vxpanel
}

main "$@"
