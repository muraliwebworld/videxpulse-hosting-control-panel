# VXPanel (Videxpulse Web Panel) — Complete User & Deployment Guide

VXPanel is a single-binary Go control panel that bridges **traditional hosting** (Nginx, PHP/WordPress, Node.js, databases) with **modern container & AI automation** (Caddy, Docker Compose, n8n Queue Mode, Ollama, Qdrant, CrowdSec, and MCP).

---

## Table of Contents
1. [Architecture & Core Concepts](#1-architecture--core-concepts)
2. [Feature-by-Feature Reference](#2-feature-by-feature-reference)
   - [Websites & Reverse Proxy](#websites--reverse-proxy)
   - [AI & App Stacks (One-Click)](#ai--app-stacks-one-click)
   - [Chrooted File Manager](#chrooted-file-manager)
   - [SSL / TLS Certificate Monitor](#ssl--tls-certificate-monitor)
   - [Security Shield (CrowdSec & Firewall)](#security-shield-crowdsec--firewall)
   - [Encrypted S3 / Backblaze B2 Backups](#encrypted-s3--backblaze-b2-backups)
   - [Events & n8n Webhook Integration](#events--n8n-webhook-integration)
   - [Browser Terminal](#browser-terminal)
   - [AI Ops Co-Pilot & MCP Server](#ai-ops-co-pilot--mcp-server)
3. [Step-by-Step Project Deployment Recipes](#3-step-by-step-project-deployment-recipes)
   - [Recipe A: Any Custom Docker Image / Container App](#recipe-a-any-custom-docker-image--container-app)
   - [Recipe B: WordPress + MariaDB + Redis Object Cache](#recipe-b-wordpress--mariadb--redis-object-cache)
   - [Recipe C: Node.js / Next.js / Express App](#recipe-c-nodejs--nextjs--express-app)
   - [Recipe D: Python (FastAPI / Django) + PostgreSQL](#recipe-d-python-fastapi--django--postgresql)
   - [Recipe E: Static Site / React SPA (Vite / Astro)](#recipe-e-static-site--react-spa-vite--astro)
   - [Recipe F: PHP / Laravel App](#recipe-f-php--laravel-app)
4. [Integrating Any App with n8n Workflows](#4-integrating-any-app-with-n8n-workflows)
5. [Disaster Recovery & CLI Reference](#5-disaster-recovery--cli-reference)

---

## 1. Architecture & Core Concepts

- **Dual Reverse Proxy**:
  - **Caddy (Default on `:80` / `:443`)**: Zero-downtime live routing via Caddy's Admin API (`127.0.0.1:2019`), automatic Let's Encrypt HTTPS, and HTTP/3 QUIC.
  - **Nginx (Optional `--with-nginx`)**: Template-generated vhosts in `/etc/vxpanel/nginx/sites-enabled/` validated with `nginx -t` before atomic swap & reload.
- **Shared Docker Network (`videxpulse_net`)**: All one-click stacks and custom Docker Compose apps join `videxpulse_net` so containers can communicate by service/container name while binding only `127.0.0.1:<port>` to the host.
- **Allowed File Manager Roots**:
  - `/var/www` — Static sites, PHP/Laravel/WordPress web roots
  - `/var/lib/vxpanel/stacks` — Docker Compose stacks and `.env` files
  - `/etc/vxpanel` — VXPanel configuration and Nginx vhosts

---

## 2. Feature-by-Feature Reference

### Websites & Reverse Proxy
1. Point your domain's **DNS A Record** (e.g. `app.yourdomain.com`) to your VPS public IP.
2. Open **Websites & Proxy** in VXPanel.
3. Enter:
   - **Domain**: `app.yourdomain.com`
   - **Upstream Target**: `127.0.0.1:<app_port>` (e.g. `127.0.0.1:3000` or `127.0.0.1:5678`)
   - **Proxy Engine**: `Caddy (Auto-SSL + HTTP/3)` (recommended) or `Nginx (Atomic Vhost)`
4. Click **Deploy Route**. Caddy immediately provisions a Let's Encrypt TLS certificate on the first HTTPS request.

### AI & App Stacks (One-Click)
Deploys production-hardened Docker Compose stacks into `/var/lib/vxpanel/stacks/<stack-name>/`:
- **n8n Automation (Redis Queue Mode)**: Main UI/Webhook node (`127.0.0.1:5678`), PostgreSQL 16, Redis 7 AOF, and scalable `n8n-worker` replicas.
- **Ollama Local AI Runtime**: Local LLM inference (`127.0.0.1:11434`) — recommended for 8 GB+ RAM VPSs.
- **Qdrant Vector Database**: Vector search (`127.0.0.1:6333`) for RAG pipelines.
- **WordPress + MariaDB + Redis Cache**: WordPress 6 (PHP 8.3) on `127.0.0.1:8081` with MariaDB 11.4 and Redis `allkeys-lru` object cache.

### Chrooted File Manager
Browse, create, upload, and edit files up to 2 MB inside `/var/www`, `/var/lib/vxpanel/stacks`, and `/etc/vxpanel`. Symlink escapes and `../` traversal are blocked at the Go API level, and saves use atomic `.vxtmp` writes.

### SSL / TLS Certificate Monitor
Runs a live TLS 1.2+ handshake (`tls.DialWithDialer`) against every SSL-enabled domain every 6 hours (or on-demand via **Probe Now**). Emits `ssl.expiring_soon` (< 14 days) and `ssl.probe_failed` events to the Event Bus.

### Security Shield (CrowdSec & Firewall)
- `install.sh` enables **UFW** (Ubuntu) or **Firewalld** (AlmaLinux), **CrowdSec IPS**, and `sysctl` SYN-flood hardening.
- Use **Security Shield** in the UI to immediately ban abusive IPs across CrowdSec + host firewall.

### Encrypted S3 / Backblaze B2 Backups
1. Open **Backups**, enter your S3/Backblaze B2/Cloudflare R2 endpoint, bucket, keys, and an **AES-256-GCM Encryption Passphrase**.
2. Click **Save Settings** (enables scheduled background backups) or **Run Backup Now**.
3. VXPanel creates a consistent SQLite `VACUUM INTO` snapshot, archives `/etc/vxpanel`, `/var/lib/vxpanel/stacks`, and `/var/www`, encrypts locally with AES-256-GCM, and uploads to S3.

### Events & n8n Webhook Integration
1. Open **Events & n8n**.
2. Register your n8n webhook URL (e.g. `http://127.0.0.1:5678/webhook/vxpanel-events` or `http://n8n-main:5678/webhook/vxpanel-events`).
3. Every server event (`proxy.502.spike`, `server.ram.high`, `server.disk.high`, `ssl.expiring_soon`, `backup.completed`, `waf.attack.blocked`) is signed with `X-VXPanel-Signature` (HMAC-SHA256).

### Browser Terminal
Full interactive root shell (`xterm.js` + `creack/pty` over authenticated WebSocket) for running `docker compose`, `cscli`, `journalctl`, or `htop`.

### AI Ops Co-Pilot & MCP Server
- **In-Panel Drawer**: Click **AI Ops Co-Pilot**, choose **OpenRouter (Cloud)** (recommended for 2 GB RAM VPSs) or **Local Ollama**, enter your model (e.g. `google/gemini-2.5-flash`) and API key (or set `VXPANEL_AI_API_KEY` in `/etc/vxpanel/config.env`).
- **External MCP Clients**: Connect VS Code, Claude Desktop, or n8n to `https://<your-ip>:8443/api/v1/mcp` with `Authorization: Bearer <VXPANEL_API_TOKEN>`.

---

## 3. Step-by-Step Project Deployment Recipes

### Recipe A: Any Custom Docker Image / Container App
Use this pattern for **any Docker image** (Go, Rust, Ghost, Umami, PocketBase, Uptime Kuma, custom GHCR/Docker Hub images):

1. **Create a stack folder** in **File Manager** (under `/var/lib/vxpanel/stacks/myapp`) or in **Browser Terminal**:
   ```bash
   mkdir -p /var/lib/vxpanel/stacks/myapp
   ```
2. **Create `docker-compose.yml`** in **File Manager** at `/var/lib/vxpanel/stacks/myapp/docker-compose.yml`:
   ```yaml
   services:
     app:
       image: ghcr.io/your-org/your-app:latest
       restart: unless-stopped
       ports:
         - "127.0.0.1:3001:3000"
       env_file:
         - .env
       volumes:
         - ./data:/app/data
       networks:
         - videxpulse_net

   networks:
     videxpulse_net:
       external: true
   ```
   > **Important**: Always bind to `127.0.0.1:<host_port>:<container_port>` so the app isn't exposed directly bypassing Caddy/Nginx & CrowdSec.
3. **Start the container** in **Browser Terminal**:
   ```bash
   cd /var/lib/vxpanel/stacks/myapp && docker compose up -d
   ```
4. **Expose it with Auto-SSL** in **Websites & Proxy**:
   - Domain: `myapp.yourdomain.com`
   - Upstream Target: `127.0.0.1:3001`
   - Proxy Engine: `Caddy`

---

### Recipe B: WordPress + MariaDB + Redis Object Cache
1. Go to **AI & App Stacks** → click **Deploy Stack** on **WordPress + MariaDB + Redis Cache** (binds to `127.0.0.1:8081`).
2. Go to **Websites & Proxy** → add your domain (e.g. `blog.yourdomain.com`) pointing to `127.0.0.1:8081` with **Caddy**.
3. Open `https://blog.yourdomain.com` to complete the WordPress 5-minute install.
4. In WordPress Admin → **Plugins → Add New**, install **Redis Object Cache** and click **Enable Object Cache** (`WP_REDIS_HOST` and `WP_CACHE_KEY_SALT` are already pre-configured).

---

### Recipe C: Node.js / Next.js / Express App
1. Place your app in `/var/lib/vxpanel/stacks/node-app` (or `git clone` via **Browser Terminal**).
2. Add a `Dockerfile`:
   ```dockerfile
   FROM node:22-alpine
   WORKDIR /app
   COPY package*.json ./
   RUN npm ci --omit=dev
   COPY . .
   RUN npm run build
   EXPOSE 3000
   CMD ["npm", "start"]
   ```
3. Add `/var/lib/vxpanel/stacks/node-app/docker-compose.yml`:
   ```yaml
   services:
     web:
       build: .
       restart: unless-stopped
       ports:
         - "127.0.0.1:3002:3000"
       environment:
         NODE_ENV: production
       networks:
         - videxpulse_net

   networks:
     videxpulse_net:
       external: true
   ```
4. Run `cd /var/lib/vxpanel/stacks/node-app && docker compose up -d --build` in **Browser Terminal**.
5. Route `nodeapp.yourdomain.com` → `127.0.0.1:3002` in **Websites & Proxy**.

---

### Recipe D: Python (FastAPI / Django) + PostgreSQL
1. In `/var/lib/vxpanel/stacks/python-api`, create `Dockerfile`:
   ```dockerfile
   FROM python:3.12-slim
   WORKDIR /app
   COPY requirements.txt .
   RUN pip install --no-cache-dir -r requirements.txt
   COPY . .
   CMD ["uvicorn", "main:app", "--host", "0.0.0.0", "--port", "8000"]
   ```
2. Create `docker-compose.yml`:
   ```yaml
   services:
     db:
       image: postgres:16-alpine
       restart: unless-stopped
       environment:
         POSTGRES_USER: app
         POSTGRES_PASSWORD: change_me_strong
         POSTGRES_DB: appdb
       volumes:
         - ./pg_data:/var/lib/postgresql/data
       networks:
         - videxpulse_net

     api:
       build: .
       restart: unless-stopped
       ports:
         - "127.0.0.1:8000:8000"
       environment:
         DATABASE_URL: postgresql://app:change_me_strong@db:5432/appdb
       depends_on:
         - db
       networks:
         - videxpulse_net

   networks:
     videxpulse_net:
       external: true
   ```
3. Run `docker compose up -d --build`, then route `api.yourdomain.com` → `127.0.0.1:8000`.

---

### Recipe E: Static Site / React SPA (Vite / Astro)
1. Upload or build your static files into `/var/www/mysite/dist`.
2. Create `/var/lib/vxpanel/stacks/static-sites/docker-compose.yml`:
   ```yaml
   services:
     static:
       image: nginx:alpine
       restart: unless-stopped
       ports:
         - "127.0.0.1:8090:80"
       volumes:
         - /var/www/mysite/dist:/usr/share/nginx/html:ro
       networks:
         - videxpulse_net
   networks:
     videxpulse_net:
       external: true
   ```
3. Start with `docker compose up -d` and route `mysite.com` → `127.0.0.1:8090` in **Websites & Proxy**.

---

### Recipe F: PHP / Laravel App
1. Place your Laravel project in `/var/www/laravel`.
2. Create `/var/lib/vxpanel/stacks/laravel/docker-compose.yml`:
   ```yaml
   services:
     app:
       image: serversideup/php:8.3-fpm-nginx
       restart: unless-stopped
       ports:
         - "127.0.0.1:8085:8080"
       volumes:
         - /var/www/laravel:/var/www/html
       environment:
         PHP_OPCACHE_ENABLE: "1"
       networks:
         - videxpulse_net
   networks:
     videxpulse_net:
       external: true
   ```
3. Start with `docker compose up -d` and route `laravel.yourdomain.com` → `127.0.0.1:8085` in **Websites & Proxy**.

---

## 4. Integrating Any App with n8n Workflows

### Step 1: Deploy & Route n8n
1. In **AI & App Stacks**, deploy **n8n Automation (Redis Queue Mode)** (note: on a 2 GB RAM VPS, add a 2 GB swapfile first).
2. In **Websites & Proxy**, route `n8n.yourdomain.com` → `127.0.0.1:5678` via **Caddy**.

### Step 2: Connect VXPanel Event Bus → n8n
1. In n8n, import any JSON template from `templates/n8n-workflows/` in this repo:
   - `502-spike-auto-heal.json`
   - `waf-repeat-offender-ban.json`
   - `ssl-expiry-alert.json`
   - `backup-status-notify.json`
   - `resource-spike-alert.json`
   - `git-webhook-deploy.json`
2. Copy the n8n **Production Webhook URL** (e.g. `https://n8n.yourdomain.com/webhook/vxpanel-events` or `http://127.0.0.1:5678/webhook/vxpanel-events`).
3. In VXPanel **Events & n8n**, register that webhook URL.

### Step 3: Allow n8n to Call VXPanel APIs (Self-Healing & Deploys)
1. Get your `VXPANEL_API_TOKEN` from `/etc/vxpanel/config.env` via **Browser Terminal**:
   ```bash
   sudo grep VXPANEL_API_TOKEN /etc/vxpanel/config.env
   ```
2. Add `VXPANEL_API_TOKEN` to your n8n stack's environment variables so n8n HTTP Request nodes can authenticate with:
   - `Authorization: Bearer <VXPANEL_API_TOKEN>`
3. Example automated actions n8n can trigger on VXPanel:
   - **Restart a service**: `POST http://host.docker.internal:8443/api/v1/services/docker/restart`
   - **Restart a Docker stack**: `POST http://host.docker.internal:8443/api/v1/stacks/myapp/restart`
   - **Ban an attacker IP**: `POST http://host.docker.internal:8443/api/v1/firewall/block-ip` with `{"ip":"...","reason":"..."}`

---

## 5. Disaster Recovery & CLI Reference

```bash
vxpanel version                                  # Check installed version & arch
vxpanel reset-password <new-password>            # Reset admin UI password
vxpanel mcp                                      # Run MCP server over stdio
vxpanel upgrade                                  # Self-update from GitHub Releases
vxpanel decrypt-backup <file.tar.gz.enc> <pass>  # Decrypt offsite backup archive
```
