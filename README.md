# VXPanel — AI-Native, Event-Driven Web Control Panel

**VXPanel (Videxpulse Web Panel)** is a lightweight, single-binary **Go** server control panel built for **Ubuntu (22.04 / 24.04 LTS)** and **AlmaLinux / Rocky / RHEL (8 & 9)**.

> 📖 **Full Step-by-Step Guide & Project Recipes:** See [docs/GUIDE.md](docs/GUIDE.md) (also built into the panel's **Help & Docs** menu) for deploying custom Docker images, Node.js/Next.js, Python/FastAPI, PHP/Laravel, WordPress + Redis, static SPAs, and n8n workflow integrations.

---

## Core Capabilities

* **Single Static Binary (`CGO_ENABLED=0`):** React + TypeScript + Tailwind UI bundled directly via `//go:embed`.
* **Cross-Distro OS Abstraction (`OSDriver`):** Native support for **Ubuntu (`apt-get`, `ufw`)** and **AlmaLinux (`dnf`, `firewalld`, SELinux)**.
* **Dual Reverse Proxy Engine:**
  * **Caddy (Default):** Zero-downtime live routing via Caddy's local Admin API (`:2019`) with automatic HTTPS & HTTP/3.
  * **Nginx (Atomic Vhosts):** Template-generated configs verified with `nginx -t` prior to atomic swap & reload.
* **One-Click AI & Workflow Stacks:** Pre-hardened Docker Compose deployments isolated on `videxpulse_net`:
  * **n8n (Redis Queue Mode):** Main webhook node + scalable `n8n-worker` replicas + PostgreSQL + Redis AOF.
  * **Ollama:** Local LLM inference runtime wired directly to VXPanel diagnostics.
  * **Qdrant:** Vector database for local RAG pipelines.
  * **WordPress + MariaDB + Redis Object Cache:** Tuned `allkeys-lru` ephemeral cache with `WP_REDIS_HOST` & `WP_CACHE_KEY_SALT`.
* **Event-Driven Automation Bus:** Emits HMAC-SHA256 signed JSON webhooks (`proxy.502.spike`, `server.cpu.high`, `waf.attack.blocked`, `ssl.expiring_soon`, `backup.completed`) to n8n and live SSE streams.
* **Built-In MCP Server & AI Ops Co-Pilot:** Exposes safe diagnostic and firewall tools over Streamable HTTP (`/api/v1/mcp`) and stdio (`vxpanel mcp`).
* **Security First ("Shield Mode"):** Automated **CrowdSec** IPS installation, kernel `sysctl` SYN-flood hardening, UFW/Firewalld, Coraza/WAF toggles, SSH hardening, and auto-TLS on `:8443`.

---

## System Architecture

```text
+-------------------------------------------------------------------+
|                     VXPanel Web UI (React)                        |
|  (Bundled inside Go binary via //go:embed for 1-file              |
|   deployment + optional standalone Vite dev server)               |
+---------------------------------+---------------------------------+
                                  | REST / WebSockets / SSE
+---------------------------------v---------------------------------+
|                 vxpanel-daemon (Go Single Binary)                 |
|  +---------------+  +---------------+  +-----------------------+  |
|  | OS Driver     |  | Proxy Driver  |  | Internal Event Bus    |  |
|  | - Ubuntu      |  | - Caddy API   |  | (SQLite Event Log +   |  |
|  | - AlmaLinux   |  | - Nginx Conf  |  |  HMAC Webhook Engine) |  |
|  +---------------+  +---------------+  +-----------+-----------+  |
+---------+-------------------+----------------------+--------------+
          |                   |                      |
          v                   v                      v
[Systemd / Firewall]  [Docker Engine]        [n8n & AI MCP Bridge]
(UFW / Firewalld,     (Managed Stacks:       (Webhook triggers,
 CrowdSec, SSL)        n8n, Redis, DBs,       Ollama / OpenRouter,
                       Qdrant, Apps)          Read/Write System MCP)
```

---

## Quickstart Installation

Run the universal bootstrap script as `root` on a fresh **Ubuntu 22.04/24.04** or **AlmaLinux 8/9** server:

```bash
# Default installation (Caddy proxy + Docker + CrowdSec + Firewall + VXPanel on port 8443)
curl -fsSL https://github.com/muraliwebworld/vxpanel-web-panel/releases/latest/download/install.sh | sudo bash

# Optional: Install Nginx alongside Caddy & customize panel port
curl -fsSL https://github.com/muraliwebworld/vxpanel-web-panel/releases/latest/download/install.sh | sudo bash -s -- --with-nginx --port 8443
```

---

## CLI Management Commands

```bash
vxpanel version                              # Print version, Go OS/Arch
vxpanel serve                                # Start the control plane HTTP/WebSocket server
vxpanel reset-password <password>            # Reset the admin user password in SQLite
vxpanel mcp                                  # Run the MCP server over stdio (for local AI clients)
vxpanel upgrade                              # Download latest release binary and restart systemd unit
vxpanel decrypt-backup <file.enc> <pass>     # Decrypt an AES-256-GCM offsite backup archive
```

---

## n8n Event Bus & Webhook Integration

VXPanel signs every outbound event payload with `X-VXPanel-Signature` (HMAC-SHA256 using `VXPANEL_JWT_SECRET`) so your n8n workflows can verify authenticity before triggering automated actions.

### Built-In Event Types

| Event Type | Severity | Trigger Condition |
| :--- | :--- | :--- |
| `proxy.502.spike` | `critical` | Upstream reverse proxy returns repeated `502 Bad Gateway` errors |
| `server.cpu.high` / `server.ram.high` / `server.disk.high` | `warning` / `critical` | Host resource utilization exceeds configured thresholds |
| `waf.attack.blocked` | `warning` | CrowdSec / WAF detects repeated malicious requests from an IP |
| `ssl.expiring_soon` | `warning` | Live TLS probe detects a domain certificate expiring in less than 14 days |
| `ssl.probe_failed` | `critical` | TLS handshake or certificate chain validation fails |
| `backup.completed` | `info` | Encrypted `.tar.gz.enc` archive successfully uploaded to S3 / Backblaze B2 |
| `backup.failed` | `critical` | Backup archival, encryption, or S3 upload encountered an error |

---

## Model Context Protocol (MCP) Setup

### Connecting External MCP Clients (VS Code / Claude Desktop / n8n)

Via Streamable HTTP:
```json
{
  "mcpServers": {
    "vxpanel": {
      "url": "https://your-server-ip:8443/api/v1/mcp",
      "headers": {
        "Authorization": "Bearer YOUR_VXPANEL_API_TOKEN"
      }
    }
  }
}
```

Via Local Stdio (over SSH):
```json
{
  "mcpServers": {
    "vxpanel-ssh": {
      "command": "ssh",
      "args": ["root@your-server-ip", "/usr/local/bin/vxpanel", "mcp"]
    }
  }
}
```

---

## Building from Source

```bash
# 1. Build the React + Tailwind frontend
cd web && npm install && npm run build && cd ..

# 2. Cross-compile static Linux binaries (no CGO required)
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o dist/vxpanel-linux-amd64 ./cmd/vxpanel
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-s -w" -o dist/vxpanel-linux-arm64 ./cmd/vxpanel
```

## License

MIT License — built by **Videxpulse**.
