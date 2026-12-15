# VidexPulse (vxpanel) — AI Web Hosting Control Panel

**VidexPulse (`vxpanel`)** is a lightweight, single-binary **Go** web hosting control panel for **Ubuntu (22.04 / 24.04 / 26.04 LTS)** and **AlmaLinux / Rocky / RHEL (8–10)**. It bridges traditional hosting (Nginx, Apache, PHP, Joomla, WordPress, Node.js, MariaDB, phpMyAdmin, chrooted FTP) with modern Docker Compose stacks, Caddy Auto-SSL, n8n event automation, **VidexPulse AI-Pilot** (MCP), CrowdSec IPS, and Trivy CVE scanning.

- **Product Page & Downloads:** https://www.videxpulse.com/products/control-panel
- **Menu-by-Menu Documentation:** https://www.videxpulse.com/products/control-panel/docs
- **GitHub Repository:** https://github.com/muraliwebworld/videxpulse-hosting-control-panel
- **Community Forum:** https://www.videxpulse.com/community
- **Support:** https://www.videxpulse.com/support

---

## Key Features

### 1. Websites & Dual Reverse Proxy
- **Caddy (Default):** Zero-downtime routing via Caddy's Admin API (`:2019`) with automatic Let's Encrypt HTTPS & HTTP/3.
- **Nginx (Atomic Vhosts):** Configs verified with `nginx -t` before atomic swap & reload.
- **Stack / App Category Selector:** Quick-map domains to `n8n`, `WordPress + Redis`, `phpMyAdmin`, `Custom Docker`, `Qdrant`, `Ollama`, or `Native Apps` with editable ports.
- **Redirects & Rewrites:** Per-domain `301` permanent redirects, `302` temporary redirects, and internal URL rewrites.
- **Nginx & Apache Per-Site Settings:** Configure `client_max_body_size`, proxy read timeouts, index files, Gzip, strict security headers, proxy buffering, and custom Nginx/Apache directives.

![Websites & Reverse Proxy](https://www.videxpulse.com/screenshots/control-panel/vxpanel-websites-proxy.png)

### 2. AI & App Stacks (Async Docker Compose)
All stack deployments, `Start` / `Restart` / `Stop` actions, and deletions run asynchronously with a global top progress bar:
- **Custom Docker Apps:** Deploy via Docker Hub/GHCR image, custom `docker-compose.yml`, or directly from a **GitHub Repository** (`docker-compose.yml` or `Dockerfile`).
- **WordPress + MariaDB + Redis:** Deploy multiple isolated WordPress 6 (PHP 8.3) + MariaDB 11.4 + Redis 7 object-cache stacks on dedicated ports.
- **n8n Automation:** Lite mode (SQLite WAL on `:5678`) or Queue mode (PostgreSQL + Redis + workers on `:5679`).
- **Ollama Local AI:** Self-hosted LLM inference (`:11434`) wired to VidexPulse AI-Pilot & MCP.
- **Qdrant Vector DB:** High-speed vector similarity database (`:6333` / `:6334`).
- **Environment Variables (`.env`) Manager:** Add, edit, and delete stack environment variables from the UI with optional container restart.

![AI & App Stacks](https://www.videxpulse.com/screenshots/control-panel/vxpanel-ai-apps.png)

### 3. Native Apps (No Docker) & Runtime Version Manager
- Deploy **Node.js**, **PHP**, **Joomla 5**, or **Static** sites directly on the host via `systemd` under `/var/www/<name>`.
- **PHP & Node.js Version Manager:** Install and uninstall multiple **PHP versions (`8.2`–`8.6`/latest)** and **Node.js versions (up to `26.14.0`/latest)** side-by-side and bind a specific version per app.

![Native Apps (No Docker)](https://www.videxpulse.com/screenshots/control-panel/native-apps-non-docker-apps.png)

### 4. MariaDB Databases & phpMyAdmin
- Inspect databases across running MariaDB containers, create or delete standalone databases, reset DB user passwords, view connection info, and deploy/stop/inspect logs for **phpMyAdmin** (`:8088`).

### 5. Chrooted File Manager & FTP Users (`vsftpd`)
- **File Manager:** Browse, edit, **Upload & Unzip**, **Extract** existing `.zip` archives, **Compress** multiple files/folders into `.zip`, **Download**, and modify Unix **Permissions (`chmod`)** recursively or per-item.
- **FTP Users:** Create and manage chrooted `vsftpd` FTP accounts scoped to stack or website directories.

![File Manager](https://www.videxpulse.com/screenshots/control-panel/file-manager.png)

### 6. Utilities & Settings (4-Block Hub)
- **Server settings:** **Server Status** (Caddy, Nginx, Docker, CrowdSec), **System & Storage** (per-container/process RAM breakdown, per-stack disk stats, and async **Disk Optimization** to clear logs & prune Docker/package caches), **Restart Server**, and **Stop Server**.
- **Security:** **Firewall Rules** (UFW/Firewalld), **Banned IPs** (CrowdSec IPS), **Security Shield** (SSH posture hardening), and **Vuln Scanner** (OS updates + async **Trivy** CVE scanner).
- **Utilities:** **Web Server & PHP** global limits, **SSL Monitor** (Auto-SSL + custom PEM upload), **Cron Jobs** (`/etc/cron.d/vxpanel-managed`), **Events & n8n** (HMAC-SHA256 webhooks, full JSON inspector, clear logs), **Backups** (AES-256-GCM encrypted S3 backups), and **Self Upgrade Notification** (1-click SHA-256 verified upgrade from `videxpulse.com`).
- **Custom Brand:** Enable/disable white-label branding with custom logo, favicon, panel title, and login background color.

![Utilities & Settings](https://www.videxpulse.com/screenshots/control-panel/utilities-settings.png)

### 7. Security, Terminal & AI-Pilot
- **Hardened Panel Access:** Mandatory TOTP 2FA, 5-attempt IP lockout, `HttpOnly; SameSite=Strict` cookies, strict CSP/HSTS/X-Frame-Options headers, same-origin CORS & WebSocket origin validation.
- **Browser Terminal & VidexPulse AI-Pilot:** Interactive root WebSocket terminal and MCP-backed AI diagnostic drawer (OpenRouter or local Ollama).

---

## Quickstart Installation & Upgrading

### Fresh Installation
Run as `root` / `sudo` on a fresh **Ubuntu 22.04/24.04 LTS** or **AlmaLinux / Rocky / RHEL 8–10** server:

**Option 1: Install from VidexPulse (Recommended)**
```bash
curl -fsSL https://www.videxpulse.com/install-scripts/install.sh -o install.sh && sudo bash install.sh --with-nginx
```

**Option 2: Install from GitHub Releases**
```bash
curl -fsSL https://github.com/muraliwebworld/videxpulse-hosting-control-panel/releases/latest/download/install.sh -o install.sh && sudo bash install.sh --with-nginx
```
You can also download prebuilt `vxpanel-linux-amd64` / `vxpanel-linux-arm64` binaries and `checksums.txt` directly from [GitHub Releases](https://github.com/muraliwebworld/videxpulse-hosting-control-panel/releases).

### Upgrading to a New Version
Use the **Self Upgrade Notification** bell in the panel UI, or run:

```bash
sudo systemctl stop vxpanel && curl -fsSL https://www.videxpulse.com/install-scripts/install.sh -o install.sh && sudo bash install.sh --with-nginx && sudo systemctl restart caddy
```

---

## CLI Management Commands

```bash
vxpanel version                              # Print version, Go OS/Arch
vxpanel serve                                # Start the control panel server
vxpanel reset-password <password>            # Reset the admin password in SQLite
vxpanel mcp                                  # Run the MCP server over stdio
vxpanel upgrade                              # Download latest release and restart systemd unit
vxpanel decrypt-backup <file.enc> <pass>     # Decrypt an AES-256-GCM backup archive
```

---

## Contributing & License

- **Contributing:** See [CONTRIBUTING.md](CONTRIBUTING.md)
- **Code of Conduct:** See [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md)
- **Security Policy:** See [SECURITY.md](SECURITY.md)
- **License:** [Sustainable Use License](LICENSE.md) — Copyright (c) 2026 [VidexPulse](https://www.videxpulse.com).
