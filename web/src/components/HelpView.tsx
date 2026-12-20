import React, { useState } from 'react';
import {
  BookOpen,
  Bot,
  Box,
  Copy,
  Check,
  Globe,
  HardDriveUpload,
  Lock,
  ShieldCheck,
  Terminal,
  Workflow,
} from 'lucide-react';

type SectionKey = 'menus' | 'projects' | 'features' | 'workflows' | 'cli';

const MENU_GUIDES: { menu: string; path: string; summary: string; steps: string[] }[] = [
  {
    menu: '1. Websites & Proxy',
    path: '/sites',
    summary: 'Map public domains to internal Docker/native ports with automatic Caddy HTTPS (Let’s Encrypt) or Nginx.',
    steps: [
      'Point your domain A record to your server public IP.',
      'Click Add Website / Reverse Proxy, enter the domain (e.g. blog.example.com) and upstream (e.g. 127.0.0.1:8081).',
      'Choose Caddy (Auto-SSL) for instant HTTPS or Nginx, then toggle CrowdSec WAF protection if needed.',
    ],
  },
  {
    menu: '2. AI & App Stacks (WordPress + Redis & Custom Docker)',
    path: '/stacks',
    summary: 'Deploy multiple isolated WordPress + MariaDB + Redis stacks, n8n, Ollama, Qdrant, or custom Docker Compose apps.',
    steps: [
      'Open WordPress + Redis and enter a unique Stack Name (e.g. wp-blog1), Host Port (e.g. 8081, 8082), and optional DB Name/User/Password.',
      'Each stack stores its files under /var/lib/vxpanel/stacks/<stack-name>/ (wp_content, db_data, docker-compose.yml).',
      'Use the quick-action bar on each deployed stack card to jump directly to Files, Database, FTP Users, Logs, Domain Mapping, or SSL Upload.',
    ],
  },
  {
    menu: '3. Native Apps (No Docker)',
    path: '/apps/native',
    summary: 'Run Node.js, PHP/Joomla 5, or static websites directly on the host using Nginx + PHP-FPM + systemd.',
    steps: [
      'Choose App Name, Runtime (Node.js, PHP/Joomla, or Static), Document Root (e.g. /var/www/myapp), and Port.',
      'Upload your code via File Manager or FTP Users.',
      'Map your domain in Websites & Proxy to the assigned port or document root.',
    ],
  },
  {
    menu: '4. Databases & phpMyAdmin',
    path: '/databases',
    summary: 'Inspect MariaDB databases across stacks, reset DB user passwords, view connection info, and launch phpMyAdmin.',
    steps: [
      'Click Deploy phpMyAdmin to start phpMyAdmin on 127.0.0.1:8088.',
      'Map a domain (e.g. pma.yourdomain.com → 127.0.0.1:8088) in Websites & Proxy to unlock the Open phpMyAdmin button.',
      'Use Edit Password or Connection Info on any database card to update credentials or view Docker host/port details.',
    ],
  },
  {
    menu: '5. File Manager & FTP Users',
    path: '/files  |  /ftp',
    summary: 'Edit files directly in the browser or create chrooted vsftpd FTP accounts for SFTP/FTP clients like FileZilla.',
    steps: [
      'Use File Manager to browse /var/www, /var/lib/vxpanel/stacks, and /etc/vxpanel, edit configs, or upload archives.',
      'In FTP Users, create a chrooted FTP account scoped to a stack folder (remember to open 21/tcp and 40000-40100/tcp in Firewall/EC2 Security Group).',
    ],
  },
  {
    menu: '6. SSL Monitor, Visitors & Vulnerability Scanner',
    path: '/ssl  |  /visitors  |  /scanner',
    summary: 'Track TLS certificate expiry, upload custom certs, view 10-day access logs, and scan OS + Docker images with Trivy.',
    steps: [
      'In SSL Monitor, inspect Caddy Auto-SSL status or upload custom .crt/.key pairs per domain.',
      'In Vuln Scanner, run Security & Update Scan (uses Trivy if installed) to audit OS packages and container CVEs. Note: the first Trivy scan downloads the CVE DB and may take up to 60s.',
      'To patch container CVEs, run "docker compose pull && docker compose up -d" inside /var/lib/vxpanel/stacks/<stack>, or check fixable CVEs with "trivy image --ignore-unfixed --severity HIGH,CRITICAL <image>". Internal DB/Redis containers are isolated on videxpulse_net and not exposed publicly.',
    ],
  },
  {
    menu: '7. Backups, Events & n8n, Settings & AI-Pilot',
    path: '/backups  |  /events  |  /settings/status',
    summary: 'Schedule AES-256-GCM S3 backups, wire n8n webhooks, manage Firewall/CrowdSec/SSH, and ask VidexPulse AI-Pilot.',
    steps: [
      'Configure S3 bucket & encryption key in Backups to run manual or scheduled encrypted backups.',
      'Open Settings → Firewall Rules / Security Shield to manage ports, CrowdSec bans, and SSH hardening.',
      'Click VidexPulse AI-Pilot in the top bar to diagnose logs, memory, and containers with OpenRouter or local Ollama.',
    ],
  },
];

interface Recipe {
  id: string;
  title: string;
  badge: string;
  summary: string;
  steps: string[];
  codeLabel: string;
  code: string;
}

const RECIPES: Recipe[] = [
  {
    id: 'docker',
    title: 'Any Custom Docker Image (Go, Rust, Ghost, PocketBase, Umami)',
    badge: 'Container',
    summary: 'Run any Docker Hub or GHCR image on videxpulse_net bound to 127.0.0.1 and expose it via Caddy Auto-SSL.',
    steps: [
      'Open File Manager → navigate to /var/lib/vxpanel/stacks and create a folder (e.g. myapp) with docker-compose.yml.',
      'Open Browser Terminal → run: cd /var/lib/vxpanel/stacks/myapp && docker compose up -d',
      'Open Websites & Proxy → add your domain pointing to 127.0.0.1:3001 using Caddy.',
    ],
    codeLabel: '/var/lib/vxpanel/stacks/myapp/docker-compose.yml',
    code: `services:
  app:
    image: ghcr.io/your-org/your-app:latest
    restart: unless-stopped
    ports:
      - "127.0.0.1:3001:3000"
    volumes:
      - ./data:/app/data
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true`,
  },
  {
    id: 'node',
    title: 'Node.js / Next.js / Express App',
    badge: 'Node.js',
    summary: 'Containerize your Node.js or Next.js SSR app with zero host Node version conflicts.',
    steps: [
      'Clone or upload your project to /var/lib/vxpanel/stacks/node-app.',
      'Add the Dockerfile and docker-compose.yml below.',
      'Run docker compose up -d --build in Browser Terminal, then route your domain to 127.0.0.1:3002.',
    ],
    codeLabel: '/var/lib/vxpanel/stacks/node-app/docker-compose.yml',
    code: `services:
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
    external: true`,
  },
  {
    id: 'python',
    title: 'Python (FastAPI / Django) + PostgreSQL',
    badge: 'Python',
    summary: 'Deploy Python APIs with an isolated PostgreSQL 16 database on videxpulse_net.',
    steps: [
      'Place your Python app and Dockerfile in /var/lib/vxpanel/stacks/python-api.',
      'Start the stack with docker compose up -d --build.',
      'Route api.yourdomain.com → 127.0.0.1:8000 in Websites & Proxy.',
    ],
    codeLabel: '/var/lib/vxpanel/stacks/python-api/docker-compose.yml',
    code: `services:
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
    external: true`,
  },
  {
    id: 'wordpress',
    title: 'WordPress + MariaDB + Redis Object Cache',
    badge: 'WordPress',
    summary: 'One-click WordPress (latest version) stack with MariaDB (latest version) and pre-wired Redis allkeys-lru cache.',
    steps: [
      'Go to AI & App Stacks → click Deploy Stack on WordPress + MariaDB + Redis Cache (listens on 127.0.0.1:8081).',
      'Go to Websites & Proxy → add your domain pointing to 127.0.0.1:8081 via Caddy.',
      'Complete WordPress setup, install the Redis Object Cache plugin, and enable it.',
    ],
    codeLabel: 'Pre-injected wp-config constants',
    code: `define('WP_REDIS_HOST', 'wordpress-redis-1');
define('WP_REDIS_PORT', 6379);
define('WP_CACHE_KEY_SALT', 'yourdomain.com:');
define('WP_REDIS_MAXTTL', 86400);`,
  },
  {
    id: 'php-static',
    title: 'PHP / Laravel or Static SPA (Vite / React)',
    badge: 'PHP / Static',
    summary: 'Serve static bundles from /var/www/mysite or PHP/Laravel apps using hardened containers.',
    steps: [
      'Upload your site files into /var/www/mysite via File Manager or scp.',
      'Use nginx:alpine (static) or serversideup/php:8.3-fpm-nginx (Laravel) on 127.0.0.1:8085.',
      'Point your domain to 127.0.0.1:8085 in Websites & Proxy.',
    ],
    codeLabel: '/var/lib/vxpanel/stacks/laravel/docker-compose.yml',
    code: `services:
  app:
    image: serversideup/php:8.3-fpm-nginx
    restart: unless-stopped
    ports:
      - "127.0.0.1:8085:8080"
    volumes:
      - /var/www/laravel:/var/www/html
    networks:
      - videxpulse_net

networks:
  videxpulse_net:
    external: true`,
  },
];

const FEATURES = [
  {
    icon: <Globe className="w-4 h-4 text-indigo-400" />,
    title: 'Websites & Reverse Proxy',
    desc: 'Caddy (default) gives zero-downtime Auto-SSL + HTTP/3 via Admin API (:2019). Optional Nginx mode validates vhosts with nginx -t and auto-rolls back on errors.',
  },
  {
    icon: <Box className="w-4 h-4 text-amber-400" />,
    title: 'AI & App Stacks',
    desc: 'One-click Docker Compose provisioning for n8n (Redis Queue Mode), Ollama, Qdrant, and WordPress + Redis on the shared videxpulse_net bridge.',
  },
  {
    icon: <Lock className="w-4 h-4 text-emerald-400" />,
    title: 'SSL Monitor',
    desc: 'Runs live TLS 1.2+ handshakes every 6 hours across all SSL-enabled domains and fires ssl.expiring_soon (<14 days) or ssl.probe_failed events.',
  },
  {
    icon: <ShieldCheck className="w-4 h-4 text-rose-400" />,
    title: 'Security Shield',
    desc: 'CrowdSec IPS + UFW/Firewalld + kernel sysctl hardening. Block abusive IPs in one click or automatically via n8n WAF escalation workflows.',
  },
  {
    icon: <HardDriveUpload className="w-4 h-4 text-sky-400" />,
    title: 'Encrypted S3 / Backblaze Backups',
    desc: 'Takes a consistent SQLite VACUUM INTO snapshot + /etc/vxpanel + stacks + /var/www, encrypts locally with AES-256-GCM, and uploads to S3/B2/R2.',
  },
  {
    icon: <Bot className="w-4 h-4 text-purple-400" />,
    title: 'AI Ops Co-Pilot & MCP',
    desc: 'Connects to OpenRouter (cloud) or local Ollama using safe MCP diagnostic tools (metrics, redacted logs, Docker status, proxy validation, IP ban with confirmation).',
  },
];

export function HelpView() {
  const [section, setSection] = useState<SectionKey>('projects');
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const copyText = (id: string, text: string) => {
    navigator.clipboard.writeText(text);
    setCopiedId(id);
    setTimeout(() => setCopiedId(null), 1800);
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <BookOpen className="w-5 h-5 text-indigo-400" />
            <span>VXPanel Documentation &amp; Project Recipes</span>
          </h2>
          <p className="text-xs text-slate-400 mt-1">
            Step-by-step guides for deploying Docker apps, Node/Python/PHP/WordPress sites, and integrating n8n workflows.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-1.5 bg-slate-900 border border-slate-800 p-1 rounded-xl text-xs">
          {(
            [
              ['menus', 'Menu-by-Menu Guide'],
              ['projects', 'Project Recipes'],
              ['features', 'All Features'],
              ['workflows', 'n8n Workflows'],
              ['cli', 'CLI & Recovery'],
            ] as [SectionKey, string][]
          ).map(([key, label]) => (
            <button
              key={key}
              onClick={() => setSection(key)}
              className={`px-3 py-1.5 rounded-lg font-medium transition ${
                section === key ? 'bg-indigo-600 text-white' : 'text-slate-400 hover:text-white'
              }`}
            >
              {label}
            </button>
          ))}
        </div>
      </div>

      {section === 'menus' && (
        <div className="space-y-4">
          {MENU_GUIDES.map((g) => (
            <div key={g.menu} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2.5">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h3 className="text-sm font-semibold text-white">{g.menu}</h3>
                <code className="px-2 py-0.5 rounded bg-slate-950 border border-slate-800 text-[11px] text-indigo-300">
                  {g.path}
                </code>
              </div>
              <p className="text-xs text-slate-400">{g.summary}</p>
              <ol className="list-decimal list-inside space-y-1 text-xs text-slate-300 leading-relaxed">
                {g.steps.map((s, idx) => (
                  <li key={idx}>{s}</li>
                ))}
              </ol>
            </div>
          ))}
        </div>
      )}

      {section === 'projects' && (
        <div className="space-y-4">
          {RECIPES.map((r) => (
            <div key={r.id} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-3">
              <div className="flex items-center justify-between gap-2">
                <h3 className="text-base font-semibold text-white">{r.title}</h3>
                <span className="px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-indigo-500/10 text-indigo-300 border border-indigo-500/30">
                  {r.badge}
                </span>
              </div>
              <p className="text-xs text-slate-400">{r.summary}</p>

              <ol className="list-decimal list-inside space-y-1 text-xs text-slate-300">
                {r.steps.map((s, i) => (
                  <li key={i}>{s}</li>
                ))}
              </ol>

              <div className="rounded-lg border border-slate-800 bg-slate-950 overflow-hidden">
                <div className="px-3 py-1.5 border-b border-slate-800 flex items-center justify-between text-[11px] text-slate-400">
                  <span className="font-mono">{r.codeLabel}</span>
                  <button
                    onClick={() => copyText(r.id, r.code)}
                    className="flex items-center gap-1 text-slate-300 hover:text-white"
                  >
                    {copiedId === r.id ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
                    <span>{copiedId === r.id ? 'Copied' : 'Copy'}</span>
                  </button>
                </div>
                <pre className="p-3 text-xs font-mono text-slate-200 overflow-x-auto">{r.code}</pre>
              </div>
            </div>
          ))}
        </div>
      )}

      {section === 'features' && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {FEATURES.map((f, i) => (
            <div key={i} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2">
              <div className="flex items-center gap-2 text-white font-semibold text-sm">
                {f.icon}
                <span>{f.title}</span>
              </div>
              <p className="text-xs text-slate-400 leading-relaxed">{f.desc}</p>
            </div>
          ))}
        </div>
      )}

      {section === 'workflows' && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
          <div className="flex items-center gap-2 text-amber-400 font-semibold text-sm">
            <Workflow className="w-4 h-4" />
            <span>Integrating Apps &amp; Server Events with n8n</span>
          </div>
          <ol className="list-decimal list-inside space-y-2 text-slate-300">
            <li>Deploy <strong>n8n Automation (Redis Queue Mode)</strong> from <strong>AI &amp; App Stacks</strong> and route it in <strong>Websites &amp; Proxy</strong> to <code className="text-indigo-400">127.0.0.1:5678</code>.</li>
            <li>Import ready-to-use JSON templates from <code className="text-indigo-400">templates/n8n-workflows/</code> in the GitHub repo (502 Auto-Heal, WAF Auto-Ban, SSL Expiry, Backup Notify, Resource Spike, Git Deploy).</li>
            <li>Copy your n8n Webhook URL and register it in <strong>Events &amp; n8n</strong>. Outbound payloads are signed with <code className="text-indigo-400">X-VXPanel-Signature</code> (HMAC-SHA256).</li>
            <li>For n8n → VXPanel callbacks (restart stack/service or block IP), read <code className="text-indigo-400">VXPANEL_API_TOKEN</code> from <code className="text-indigo-400">/etc/vxpanel/config.env</code> and pass <code className="text-indigo-400">Authorization: Bearer &lt;token&gt;</code>.</li>
          </ol>
          <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-slate-200 overflow-x-auto">{`POST http://host.docker.internal:8443/api/v1/stacks/myapp/restart
Authorization: Bearer <VXPANEL_API_TOKEN>`}</pre>
        </div>
      )}

      {section === 'cli' && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-3 text-xs">
          <div className="flex items-center gap-2 text-indigo-400 font-semibold text-sm">
            <Terminal className="w-4 h-4" />
            <span>CLI Commands &amp; Disaster Recovery</span>
          </div>
          <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-slate-200 overflow-x-auto">{`vxpanel version                                  # Print version & Go OS/Arch
vxpanel reset-password <new-password>            # Reset admin UI password
vxpanel mcp                                      # Run MCP server over stdio
vxpanel upgrade                                  # Self-update binary from GitHub Releases
vxpanel decrypt-backup <file.tar.gz.enc> <pass>  # Decrypt AES-256-GCM backup archive`}</pre>
        </div>
      )}
    </div>
  );
}
