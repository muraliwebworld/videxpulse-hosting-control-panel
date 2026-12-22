import React, { useEffect, useState } from 'react';
import {
  Box,
  Cpu,
  Database,
  FileText,
  FolderOpen,
  Globe,
  Link2,
  Lock,
  Play,
  RotateCw,
  SlidersHorizontal,
  Square,
  Trash2,
  UserPlus,
  Workflow,
  X,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

export type StackCategory = 'n8n' | 'ollama' | 'qdrant' | 'wordpress' | 'custom';

interface StackRecord {
  id: number;
  name: string;
  template: string;
  data_dir?: string;
  host_port?: number;
  db_name?: string;
  db_user?: string;
  domain?: string;
  mapped_domain?: string;
  status: string;
}

const CATEGORY_META: Record<
  StackCategory,
  { title: string; desc: string; templates: string[]; cards: { id: string; name: string; desc: string; icon: React.ReactNode }[] }
> = {
  n8n: {
    title: 'n8n Automation',
    desc: 'Deploy lightweight SQLite n8n (1–2 GB VPS) or Redis Queue Mode n8n.',
    templates: ['n8n-lite', 'n8n-queue'],
    cards: [
      {
        id: 'n8n-lite',
        name: 'n8n Automation (Lite / SQLite)',
        desc: 'Single-container n8n with SQLite WAL mode & 768MB heap cap—ideal for 1GB–2GB RAM VPSs.',
        icon: <Workflow className="w-5 h-5 text-emerald-400" />,
      },
      {
        id: 'n8n-queue',
        name: 'n8n Automation (Redis Queue Mode)',
        desc: 'Main webhook node + PostgreSQL + Redis AOF + scalable background workers.',
        icon: <Workflow className="w-5 h-5 text-amber-400" />,
      },
    ],
  },
  ollama: {
    title: 'Ollama Local AI Runtime',
    desc: 'Self-hosted LLM inference engine on videxpulse_net (recommended 8 GB+ RAM).',
    templates: ['ollama'],
    cards: [
      {
        id: 'ollama',
        name: 'Ollama Local AI Runtime',
        desc: 'Runs local models (Qwen 2.5, Gemma, Llama) wired to VXPanel MCP & n8n.',
        icon: <Cpu className="w-5 h-5 text-indigo-400" />,
      },
    ],
  },
  qdrant: {
    title: 'Qdrant Vector Database',
    desc: 'High-speed vector similarity engine for local RAG knowledge bases.',
    templates: ['qdrant'],
    cards: [
      {
        id: 'qdrant',
        name: 'Qdrant Vector Database',
        desc: 'Persistent vector storage on 127.0.0.1:6333 / 6334.',
        icon: <Database className="w-5 h-5 text-emerald-400" />,
      },
    ],
  },
  wordpress: {
    title: 'WordPress + MariaDB + Redis Cache',
    desc: 'Deploy one or more isolated WordPress (latest version) + MariaDB (latest version) + Redis stacks, each on its own localhost port.',
    templates: ['wordpress'],
    cards: [],
  },
  custom: {
    title: 'Custom Docker Apps',
    desc: 'Deploy any Docker Hub/GHCR image or paste a custom docker-compose.yml with persistent storage under /var/lib/vxpanel/stacks/.',
    templates: ['custom'],
    cards: [],
  },
};

export function StackDetailView({
  category,
  onNavigate,
  onDeployStarted,
  activeJobs = [],
}: {
  category: StackCategory;
  onNavigate?: (tab: string, query?: string) => void;
  onDeployStarted?: () => void;
  activeJobs?: Array<{ name: string; template?: string; status: string; message?: string }>;
}) {
  const meta = CATEGORY_META[category];
  const [deploying, setDeploying] = useState<string | null>(null);
  const [progressText, setProgressText] = useState('');
  const [feedback, setFeedback] = useState<string | null>(null);
  const [deployed, setDeployed] = useState<StackRecord[]>([]);

  // Logs modal
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logText, setLogText] = useState('');
  const [logLoading, setLogLoading] = useState(false);

  // Env vars modal
  const [envTarget, setEnvTarget] = useState<string | null>(null);
  const [envVars, setEnvVars] = useState<Array<{ key: string; value: string }>>([]);
  const [envSaving, setEnvSaving] = useState(false);

  // WordPress Multi-Stack state
  const [wpName, setWpName] = useState('wordpress');
  const [wpPort, setWpPort] = useState(8081);
  const [wpDbName, setWpDbName] = useState('');
  const [wpDbUser, setWpDbUser] = useState('');
  const [wpDbPass, setWpDbPass] = useState('');
  const [wpSharedDb, setWpSharedDb] = useState(true);
  const [wpDomain, setWpDomain] = useState('');

  // Custom Docker state
  const [customMode, setCustomMode] = useState<'image' | 'compose' | 'github'>('image');
  const [customName, setCustomName] = useState('');
  const [customImage, setCustomImage] = useState('');
  const [gitUrl, setGitUrl] = useState('');
  const [gitBranch, setGitBranch] = useState('');
  const [gitComposeFile, setGitComposeFile] = useState('');
  const [hostPort, setHostPort] = useState(3001);
  const [containerPort, setContainerPort] = useState(3000);
  const [customCompose, setCustomCompose] = useState(
    `services:\n  app:\n    image: nginx:alpine\n    restart: unless-stopped\n    ports:\n      - "127.0.0.1:3001:80"\n    volumes:\n      - ./app_data:/usr/share/nginx/html\n    networks:\n      - videxpulse_net\n\nnetworks:\n  videxpulse_net:\n    external: true\n`
  );

  const loadStacks = async () => {
    try {
      const res = await apiFetch('/api/v1/stacks');
      if (res.ok) {
        const data = await res.json();
        const all: StackRecord[] = data.stacks || [];
        const filtered = all.filter((s) => meta.templates.includes(s.template));
        setDeployed(filtered);
        if (category === 'wordpress' && filtered.length > 0) {
          const usedPorts = filtered.map((s) => s.host_port || 8081);
          const nextPort = Math.max(8080, ...usedPorts) + 1;
          setWpPort(nextPort);
          setWpName(`wp-site${filtered.length + 1}`);
        }
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    setFeedback(null);
    loadStacks();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [category, activeJobs.map((j) => `${j.name}:${j.status}`).join(',')]);

  const deployStack = async (templateId: string) => {
    setDeploying(templateId);
    setProgressText(`Pulling images and starting '${templateId}' containers...`);
    setFeedback(null);
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({
          name: templateId,
          template: templateId,
          worker_count: 2,
          worker_conc: 10,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        onDeployStarted?.();
        setFeedback(`Deployment queued in background for '${templateId}'. Track progress in the top bar while browsing other pages.`);
        await loadStacks();
      } else {
        setFeedback(`Deploy failed: ${data.error}`);
      }
    } finally {
      setDeploying(null);
      setProgressText('');
    }
  };

  const deployWordPress = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanName = wpName.trim().toLowerCase().replace(/[^a-z0-9_-]/g, '-');
    if (!cleanName) return;
    setDeploying('wordpress');
    setProgressText(`Provisioning WordPress stack '${cleanName}' (MariaDB latest + Redis + WordPress latest) on 127.0.0.1:${wpPort}...`);
    setFeedback(null);
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({
          name: cleanName,
          template: 'wordpress',
          host_port: Number(wpPort),
          db_name: wpDbName.trim(),
          db_user: wpDbUser.trim(),
          db_password: wpDbPass,
          shared_db: wpSharedDb,
          domain: wpDomain.trim(),
        }),
      });
      const data = await res.json();
      if (res.ok) {
        onDeployStarted?.();
        setFeedback(
          `WordPress stack '${cleanName}' deployment started in background (127.0.0.1:${wpPort}). Track progress in the top bar while browsing other pages.`
        );
        setWpDbName('');
        setWpDbUser('');
        setWpDbPass('');
        setWpDomain('');
        await loadStacks();
      } else {
        setFeedback(`Deploy failed: ${data.error}`);
      }
    } finally {
      setDeploying(null);
      setProgressText('');
    }
  };

  const deployCustom = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!customName.trim()) return;
    setDeploying('custom');
    setProgressText(`Deploying custom Docker stack '${customName.trim()}'...`);
    setFeedback(null);
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({
          name: customName.trim(),
          template: 'custom',
          image: customMode === 'image' ? customImage.trim() : '',
          host_port: Number(hostPort),
          container_port: Number(containerPort),
          custom_compose: customMode === 'compose' ? customCompose : '',
          git_url: customMode === 'github' ? gitUrl.trim() : '',
          git_branch: customMode === 'github' ? gitBranch.trim() : '',
          compose_file: customMode === 'github' ? gitComposeFile.trim() : '',
        }),
      });
      const data = await res.json();
      if (res.ok) {
        onDeployStarted?.();
        setFeedback(`Custom app '${customName}' deployment started in background (/var/lib/vxpanel/stacks/${customName.trim()}/).`);
        setCustomName('');
        await loadStacks();
      } else {
        setFeedback(`Deploy failed: ${data.error}`);
      }
    } finally {
      setDeploying(null);
      setProgressText('');
    }
  };

  const controlStack = async (name: string, action: string) => {
    setFeedback(null);
    const verb = action === 'stop' ? 'Stopping' : action === 'restart' ? 'Restarting' : 'Starting';
    setDeploying(`${action}-${name}`);
    setProgressText(`${verb} stack '${name}'...`);
    try {
      const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}/${action}`, { method: 'POST' });
      const data = await res.json();
      if (res.status === 202 || data.job) {
        onDeployStarted?.();
        setFeedback(`${verb} stack '${name}' in background...`);
      } else {
        setFeedback(res.ok ? `Stack '${name}' ${action} succeeded.` : `Action failed: ${data.error}`);
      }
      await loadStacks();
    } finally {
      setDeploying(null);
      setProgressText('');
    }
  };

  const deleteStack = async (name: string) => {
    if (!window.confirm(`Delete stack '${name}' and remove its containers and volumes? This cannot be undone.`)) {
      return;
    }
    setFeedback(null);
    const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}`, { method: 'DELETE' });
    const data = await res.json();
    if (res.ok) {
      setFeedback(`Deleting stack '${name}' in background...`);
      onDeployStarted?.();
      await loadStacks();
    } else {
      setFeedback(`Delete failed: ${data.error}`);
    }
  };

  const openLogs = async (name: string) => {
    setLogTarget(name);
    setLogLoading(true);
    setLogText('Loading container logs...');
    try {
      const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}/logs?tail=150`);
      const data = await res.json();
      setLogText(res.ok ? data.logs || '(no logs yet)' : `Error: ${data.error}`);
    } finally {
      setLogLoading(false);
    }
  };

  const clearLogs = async (name: string) => {
    if (!window.confirm(`Permanently clear container logs for '${name}'?`)) return;
    const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}/logs`, { method: 'DELETE' });
    if (res.ok) setLogText('(logs cleared)');
  };

  const openEnvModal = async (name: string) => {
    setEnvTarget(name);
    setEnvVars([]);
    const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}/env`);
    if (res.ok) {
      const data = await res.json();
      setEnvVars(data.vars?.length ? data.vars : [{ key: '', value: '' }]);
    }
  };

  const saveEnvVars = async (applyRestart: boolean) => {
    if (!envTarget) return;
    setEnvSaving(true);
    try {
      const cleaned = envVars.filter((v) => v.key.trim() !== '');
      const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(envTarget)}/env`, {
        method: 'PUT',
        body: JSON.stringify({ vars: cleaned, apply_restart: applyRestart }),
      });
      if (res.ok) {
        if (applyRestart) {
          onDeployStarted?.();
          setFeedback(`Updated env vars & restarting '${envTarget}' in background...`);
        } else {
          setFeedback(`Saved .env for '${envTarget}'.`);
        }
        setEnvTarget(null);
      } else {
        const d = await res.json().catch(() => ({}));
        setFeedback(`Env save failed: ${d.error || res.statusText}`);
      }
    } finally {
      setEnvSaving(false);
    }
  };

  const activeBgJob = activeJobs.find(
    (j) => (j.name.startsWith('ctl-') || j.name.startsWith('delete-')) && j.status === 'deploying'
  );

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">{meta.title}</h2>
        <p className="text-xs text-slate-400">{meta.desc}</p>
      </div>

      {/* Progress Bar */}
      {(deploying || activeBgJob) && (
        <div className="bg-indigo-950/40 border border-indigo-500/40 rounded-xl p-4 space-y-2.5">
          <div className="flex items-center justify-between text-xs text-indigo-200 font-medium">
            <span className="flex items-center gap-2">
              <RotateCw className="w-4 h-4 animate-spin text-indigo-400" />
              <span>{progressText || activeBgJob?.message || `Deploying ${deploying}...`}</span>
            </span>
            <span className="text-indigo-400 text-[11px]">Running in background...</span>
          </div>
          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div className="h-full bg-indigo-500 rounded-full animate-pulse w-2/3" />
          </div>
        </div>
      )}

      {meta.cards.length > 0 && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {meta.cards.map((t) => (
            <div key={t.id} className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-col justify-between space-y-4">
              <div className="space-y-2">
                <div className="flex items-center gap-2.5">
                  {t.icon}
                  <h3 className="font-semibold text-white text-sm">{t.name}</h3>
                </div>
                <p className="text-xs text-slate-400 leading-relaxed">{t.desc}</p>
              </div>
              <button
                onClick={() => deployStack(t.id)}
                disabled={deploying !== null}
                className="flex items-center justify-center gap-2 w-full py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-xs font-medium text-white transition"
              >
                <Play className="w-3.5 h-3.5" />
                <span>{deploying === t.id ? 'Deploying...' : 'Deploy Stack'}</span>
              </button>
            </div>
          ))}
        </div>
      )}

      {/* Multi-Stack WordPress + Redis Form */}
      {category === 'wordpress' && (
        <form onSubmit={deployWordPress} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <div className="flex items-center gap-2">
              <Globe className="w-5 h-5 text-sky-400" />
              <span className="font-semibold text-white text-sm">Deploy WordPress + MariaDB + Redis Stack</span>
            </div>
            <span className="text-[11px] text-slate-400">
              Each stack uses its own Stack Name, Host Port, MariaDB database, and <code className="text-indigo-300">wp_content</code> folder.
            </span>
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
            <div>
              <label className="block text-slate-400 mb-1">Stack Name (unique)</label>
              <input
                type="text"
                required
                placeholder="wp-blog1"
                value={wpName}
                onChange={(e) => setWpName(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Host Port (127.0.0.1)</label>
              <input
                type="number"
                required
                min={1024}
                max={65535}
                value={wpPort}
                onChange={(e) => setWpPort(Number(e.target.value))}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Site Domain (optional)</label>
              <input
                type="text"
                placeholder="blog.example.com"
                value={wpDomain}
                onChange={(e) => setWpDomain(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Database Name (optional)</label>
              <input
                type="text"
                placeholder={`wp_${wpName || 'wordpress'}`}
                value={wpDbName}
                onChange={(e) => setWpDbName(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Database User (optional)</label>
              <input
                type="text"
                placeholder={`wp_${wpName || 'wordpress'}`}
                value={wpDbUser}
                onChange={(e) => setWpDbUser(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Database Password (optional)</label>
              <input
                type="password"
                placeholder="Auto-generated if blank"
                value={wpDbPass}
                onChange={(e) => setWpDbPass(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
              />
            </div>
          </div>

          <label className="flex items-start gap-2.5 p-3 rounded-lg bg-slate-950/70 border border-slate-800 cursor-pointer text-xs">
            <input
              type="checkbox"
              checked={wpSharedDb}
              onChange={(e) => setWpSharedDb(e.target.checked)}
              className="mt-0.5 rounded border-slate-700 bg-slate-900 text-indigo-500"
            />
            <span>
              <span className="font-medium text-white">Use shared MariaDB &amp; Redis (Low RAM)</span>
              <span className="block text-slate-400 text-[11px] mt-0.5">
                Reuses <code className="text-indigo-300">vxpanel_mariadb</code> (isolated database &amp; user per site) and <code className="text-indigo-300">vxpanel_redis</code> (unique cache salt), saving ~100–200 MB RAM per WordPress site. Uncheck for dedicated containers.
              </span>
            </span>
          </label>

          <button
            type="submit"
            disabled={deploying !== null}
            className="flex items-center gap-2 px-5 py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
          >
            <Play className="w-3.5 h-3.5" />
            <span>{deploying === 'wordpress' ? 'Deploying WordPress Stack...' : 'Deploy WordPress + Redis Stack'}</span>
          </button>
        </form>
      )}

      {/* Custom Docker Apps */}
      {category === 'custom' && (
        <>
          <div className="bg-slate-900/70 border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-3 text-xs">
            <div className="space-y-1">
              <div className="font-semibold text-white">Where Docker App Files &amp; Assets Are Stored</div>
              <p className="text-slate-400">
                Every Docker stack is stored under <code className="text-indigo-300">/var/lib/vxpanel/stacks/&lt;stack-name&gt;/</code> with its <code className="text-slate-200">docker-compose.yml</code> and mounted folders (e.g. <code className="text-slate-200">./app_data</code>, <code className="text-slate-200">./wp_content</code>, <code className="text-slate-200">./db_data</code>).
              </p>
            </div>
            {onNavigate && (
              <button
                type="button"
                onClick={() => onNavigate('files', '?path=/var/lib/vxpanel/stacks')}
                className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-white font-medium"
              >
                <FolderOpen className="w-3.5 h-3.5 text-indigo-400" />
                <span>Browse Stack Files</span>
              </button>
            )}
          </div>

          <form onSubmit={deployCustom} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <Box className="w-5 h-5 text-indigo-400" />
                <span className="font-semibold text-white text-sm">New Custom Container / Compose</span>
              </div>
              <div className="flex items-center gap-1 bg-slate-950 border border-slate-800 p-1 rounded-lg text-xs">
                <button
                  type="button"
                  onClick={() => setCustomMode('image')}
                  className={`px-3 py-1 rounded-md ${customMode === 'image' ? 'bg-indigo-600 text-white' : 'text-slate-400'}`}
                >
                  Docker Image
                </button>
                <button
                  type="button"
                  onClick={() => setCustomMode('compose')}
                  className={`px-3 py-1 rounded-md ${customMode === 'compose' ? 'bg-indigo-600 text-white' : 'text-slate-400'}`}
                >
                  docker-compose.yml
                </button>
                <button
                  type="button"
                  onClick={() => setCustomMode('github')}
                  className={`px-3 py-1 rounded-md ${customMode === 'github' ? 'bg-indigo-600 text-white' : 'text-slate-400'}`}
                >
                  GitHub Repo
                </button>
              </div>
            </div>

            <div className="grid grid-cols-1 md:grid-cols-4 gap-3 text-xs">
              <div>
                <label className="block text-slate-400 mb-1">App Name</label>
                <input
                  type="text"
                  required
                  placeholder="uptime-kuma"
                  value={customName}
                  onChange={(e) => setCustomName(e.target.value)}
                  className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                />
              </div>
              {customMode === 'image' && (
                <>
                  <div>
                    <label className="block text-slate-400 mb-1">Docker Image</label>
                    <input
                      type="text"
                      required
                      placeholder="louislam/uptime-kuma:1"
                      value={customImage}
                      onChange={(e) => setCustomImage(e.target.value)}
                      className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Host Port (127.0.0.1)</label>
                    <input
                      type="number"
                      required
                      value={hostPort}
                      onChange={(e) => setHostPort(Number(e.target.value))}
                      className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                    />
                  </div>
                  <div>
                    <label className="block text-slate-400 mb-1">Container Port</label>
                    <input
                      type="number"
                      required
                      value={containerPort}
                      onChange={(e) => setContainerPort(Number(e.target.value))}
                      className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                    />
                  </div>
                </>
              )}
            </div>

            {customMode === 'compose' && (
              <textarea
                rows={8}
                value={customCompose}
                onChange={(e) => setCustomCompose(e.target.value)}
                spellCheck={false}
                className="w-full p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-xs text-slate-100"
              />
            )}

            {customMode === 'github' && (
              <div className="grid grid-cols-1 md:grid-cols-4 gap-3 text-xs">
                <div className="md:col-span-2">
                  <label className="block text-slate-400 mb-1">GitHub Repository URL</label>
                  <input
                    type="url"
                    required
                    placeholder="https://github.com/username/my-docker-app.git"
                    value={gitUrl}
                    onChange={(e) => setGitUrl(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Branch (optional)</label>
                  <input
                    type="text"
                    placeholder="main"
                    value={gitBranch}
                    onChange={(e) => setGitBranch(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Compose File (optional)</label>
                  <input
                    type="text"
                    placeholder="docker-compose.yml"
                    value={gitComposeFile}
                    onChange={(e) => setGitComposeFile(e.target.value)}
                    className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Host Port (if Dockerfile)</label>
                  <input
                    type="number"
                    value={hostPort}
                    onChange={(e) => setHostPort(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Container Port (if Dockerfile)</label>
                  <input
                    type="number"
                    value={containerPort}
                    onChange={(e) => setContainerPort(Number(e.target.value))}
                    className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
                  />
                </div>
              </div>
            )}

            <button
              type="submit"
              disabled={deploying === 'custom'}
              className="flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              <span>{deploying === 'custom' ? 'Deploying...' : 'Deploy Custom App'}</span>
            </button>
          </form>
        </>
      )}

      {feedback && (
        <div className="text-sm text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-4 py-2.5">
          {feedback}
        </div>
      )}

      {/* Deployed Stacks Cards */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
          Deployed {meta.title} Instances
        </div>
        <div className="divide-y divide-slate-800/70">
          {deployed.length === 0 ? (
            <div className="p-6 text-center text-xs text-slate-500">No instances deployed in this category yet.</div>
          ) : (
            deployed.map((st) => {
              const stackDir = st.data_dir || `/var/lib/vxpanel/stacks/${st.name}`;
              return (
                <div key={st.id} className="p-4 space-y-3 text-xs">
                  <div className="flex flex-wrap items-center justify-between gap-3">
                    <div className="flex flex-wrap items-center gap-2.5">
                      <span className="font-mono text-sm text-white font-semibold">{st.name}</span>
                      <span className="px-2 py-0.5 rounded-full bg-slate-800 text-slate-400">{st.template}</span>
                      <span
                        className={`px-2 py-0.5 rounded-full ${
                          st.status === 'running' ? 'bg-emerald-500/10 text-emerald-400' : 'bg-slate-800 text-slate-300'
                        }`}
                      >
                        {st.status}
                      </span>
                      {st.host_port ? (
                        <code className="px-2 py-0.5 rounded bg-slate-950 border border-slate-800 text-indigo-300">
                          127.0.0.1:{st.host_port}
                        </code>
                      ) : null}
                      {st.mapped_domain ? (
                        <a
                          href={`https://${st.mapped_domain}`}
                          target="_blank"
                          rel="noopener noreferrer"
                          className="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-emerald-500/10 border border-emerald-500/30 text-emerald-300 hover:underline"
                        >
                          <Globe className="w-3 h-3" />
                          <span>{st.mapped_domain}</span>
                        </a>
                      ) : (
                        <span className="text-slate-500">Domain not mapped</span>
                      )}
                    </div>

                    <div className="flex items-center gap-1.5">
                      {(() => {
                        const activeJob = activeJobs.find(
                          (j) => (j.name === `ctl-${st.name}` || j.name === `delete-${st.name}`) && j.status === 'deploying'
                        );
                        const busy = Boolean(activeJob);
                        const activeAction = activeJob?.template?.replace('stack-', '') || '';
                        return (
                          <>
                            <button
                              disabled={busy}
                              onClick={() => controlStack(st.name, 'start')}
                              className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-emerald-600/30 disabled:opacity-50 text-slate-200"
                            >
                              {activeAction === 'start' ? (
                                <RotateCw className="w-3 h-3 animate-spin text-emerald-400" />
                              ) : (
                                <Play className="w-3 h-3" />
                              )}
                              <span>{activeAction === 'start' ? 'Starting...' : 'Start'}</span>
                            </button>
                            <button
                              disabled={busy}
                              onClick={() => controlStack(st.name, 'restart')}
                              className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200"
                            >
                              <RotateCw className={`w-3 h-3 ${activeAction === 'restart' ? 'animate-spin text-indigo-400' : ''}`} />
                              <span>{activeAction === 'restart' ? 'Restarting...' : 'Restart'}</span>
                            </button>
                            <button
                              disabled={busy}
                              onClick={() => controlStack(st.name, 'stop')}
                              className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-rose-600/30 disabled:opacity-50 text-slate-200"
                            >
                              {activeAction === 'stop' ? (
                                <RotateCw className="w-3 h-3 animate-spin text-amber-400" />
                              ) : (
                                <Square className="w-3 h-3" />
                              )}
                              <span>{activeAction === 'stop' ? 'Stopping...' : 'Stop'}</span>
                            </button>
                            <button
                              disabled={busy}
                              onClick={() => deleteStack(st.name)}
                              className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-rose-600/40 disabled:opacity-50 text-rose-300"
                              title="Delete stack and containers"
                            >
                              {activeAction === 'delete' ? (
                                <RotateCw className="w-3 h-3 animate-spin text-rose-400" />
                              ) : (
                                <Trash2 className="w-3 h-3" />
                              )}
                              <span>{activeAction === 'delete' ? 'Deleting...' : 'Delete'}</span>
                            </button>
                          </>
                        );
                      })()}
                    </div>
                  </div>

                  {/* Quick Action Bar */}
                  <div className="flex flex-wrap items-center gap-2 pt-2 border-t border-slate-800/60">
                    {onNavigate && (
                      <>
                        <button
                          type="button"
                          onClick={() => onNavigate('files', `?path=${encodeURIComponent(stackDir)}`)}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                        >
                          <FolderOpen className="w-3.5 h-3.5 text-amber-400" />
                          <span>Files</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => onNavigate('databases')}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                        >
                          <Database className="w-3.5 h-3.5 text-indigo-400" />
                          <span>Database{st.db_name ? ` (${st.db_name})` : ''}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() =>
                            onNavigate(
                              'ftp',
                              `?stack=${encodeURIComponent(st.name)}&home=${encodeURIComponent(stackDir)}`
                            )
                          }
                          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                        >
                          <UserPlus className="w-3.5 h-3.5 text-emerald-400" />
                          <span>FTP Users</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => onNavigate('sites')}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                        >
                          <Link2 className="w-3.5 h-3.5 text-sky-400" />
                          <span>{st.mapped_domain ? 'Proxy Settings' : 'Map Domain'}</span>
                        </button>
                        <button
                          type="button"
                          onClick={() => onNavigate('ssl')}
                          className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                        >
                          <Lock className="w-3.5 h-3.5 text-emerald-400" />
                          <span>SSL Upload</span>
                        </button>
                      </>
                    )}
                    <button
                      type="button"
                      onClick={() => openEnvModal(st.name)}
                      className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                    >
                      <SlidersHorizontal className="w-3.5 h-3.5 text-amber-400" />
                      <span>Env Vars</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => openLogs(st.name)}
                      className="inline-flex items-center gap-1.5 px-2.5 py-1.5 rounded-lg bg-slate-950 border border-slate-800 hover:border-indigo-500/40 text-slate-200"
                    >
                      <FileText className="w-3.5 h-3.5 text-slate-300" />
                      <span>Logs</span>
                    </button>
                    <span className="ml-auto text-[11px] font-mono text-slate-500">{stackDir}</span>
                  </div>
                </div>
              );
            })
          )}
        </div>
      </div>

      {logTarget && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl flex flex-col max-h-[80vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">Container Logs: {logTarget}</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => clearLogs(logTarget)}
                  className="px-2.5 py-1 rounded bg-rose-600/20 hover:bg-rose-600/40 text-xs text-rose-300"
                >
                  Clear Log
                </button>
                <button
                  onClick={() => openLogs(logTarget)}
                  disabled={logLoading}
                  className="px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
                >
                  Refresh
                </button>
                <button onClick={() => setLogTarget(null)} className="text-slate-400 hover:text-white">
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {logText}
            </pre>
          </div>
        </div>
      )}
      {envTarget && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-2xl flex flex-col max-h-[85vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">Environment Variables (.env): {envTarget}</span>
              <button type="button" onClick={() => setEnvTarget(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="p-4 space-y-2.5 overflow-y-auto flex-1 text-xs">
              {envVars.map((v, idx) => (
                <div key={idx} className="flex items-center gap-2">
                  <input
                    type="text"
                    placeholder="KEY"
                    value={v.key}
                    onChange={(e) => {
                      const next = [...envVars];
                      next[idx] = { ...next[idx], key: e.target.value };
                      setEnvVars(next);
                    }}
                    className="w-48 px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                  />
                  <input
                    type="text"
                    placeholder="VALUE"
                    value={v.value}
                    onChange={(e) => {
                      const next = [...envVars];
                      next[idx] = { ...next[idx], value: e.target.value };
                      setEnvVars(next);
                    }}
                    className="flex-1 px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                  />
                  <button
                    type="button"
                    onClick={() => setEnvVars(envVars.filter((_, i) => i !== idx))}
                    className="p-1.5 rounded bg-slate-800 hover:bg-rose-600/40 text-rose-300"
                    title="Remove variable"
                  >
                    <Trash2 className="w-3.5 h-3.5" />
                  </button>
                </div>
              ))}
              <button
                type="button"
                onClick={() => setEnvVars([...envVars, { key: '', value: '' }])}
                className="px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300 font-medium"
              >
                + Add Variable
              </button>
            </div>
            <div className="px-4 py-3 border-t border-slate-800 flex items-center justify-end gap-2 text-xs">
              <button
                type="button"
                disabled={envSaving}
                onClick={() => saveEnvVars(false)}
                className="px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-white"
              >
                Save Only
              </button>
              <button
                type="button"
                disabled={envSaving}
                onClick={() => saveEnvVars(true)}
                className="px-3.5 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium"
              >
                {envSaving ? 'Saving...' : 'Save & Restart Stack'}
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
