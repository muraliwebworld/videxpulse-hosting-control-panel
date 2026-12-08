import React, { useEffect, useState } from 'react';
import { Box, Cpu, Database, FileText, Globe, Play, RotateCw, Square, Workflow, X } from 'lucide-react';
import { apiFetch } from '../lib/api';

export type StackCategory = 'n8n' | 'ollama' | 'qdrant' | 'wordpress' | 'custom';

interface StackRecord {
  id: number;
  name: string;
  template: string;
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
    desc: 'WordPress 6 (PHP 8.3) with MariaDB 11.4 and tuned allkeys-lru Redis object cache.',
    templates: ['wordpress'],
    cards: [
      {
        id: 'wordpress',
        name: 'WordPress + MariaDB + Redis Cache',
        desc: 'Isolated WordPress stack bound to 127.0.0.1:8081.',
        icon: <Globe className="w-5 h-5 text-sky-400" />,
      },
    ],
  },
  custom: {
    title: 'Custom Docker Apps',
    desc: 'Deploy any Docker Hub/GHCR image or paste a custom docker-compose.yml.',
    templates: ['custom'],
    cards: [],
  },
};

export function StackDetailView({ category }: { category: StackCategory }) {
  const meta = CATEGORY_META[category];
  const [deploying, setDeploying] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);
  const [deployed, setDeployed] = useState<StackRecord[]>([]);

  // Logs modal
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logText, setLogText] = useState('');
  const [logLoading, setLogLoading] = useState(false);

  // Custom Docker state
  const [customMode, setCustomMode] = useState<'image' | 'compose'>('image');
  const [customName, setCustomName] = useState('');
  const [customImage, setCustomImage] = useState('');
  const [hostPort, setHostPort] = useState(3001);
  const [containerPort, setContainerPort] = useState(3000);
  const [customCompose, setCustomCompose] = useState(
    `services:\n  app:\n    image: nginx:alpine\n    restart: unless-stopped\n    ports:\n      - "127.0.0.1:3001:80"\n    networks:\n      - videxpulse_net\n\nnetworks:\n  videxpulse_net:\n    external: true\n`
  );

  const loadStacks = async () => {
    try {
      const res = await apiFetch('/api/v1/stacks');
      if (res.ok) {
        const data = await res.json();
        const all: StackRecord[] = data.stacks || [];
        setDeployed(all.filter((s) => meta.templates.includes(s.template)));
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    setFeedback(null);
    loadStacks();
  }, [category]);

  const deployStack = async (templateId: string) => {
    setDeploying(templateId);
    setFeedback(null);
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({
          name: templateId,
          template: templateId,
          worker_count: 2,
          worker_conc: 10,
          host_port: 8081,
        }),
      });
      const data = await res.json();
      setFeedback(res.ok ? `Stack '${templateId}' deployed on videxpulse_net.` : `Deploy failed: ${data.error}`);
      if (res.ok) await loadStacks();
    } finally {
      setDeploying(null);
    }
  };

  const deployCustom = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!customName.trim()) return;
    setDeploying('custom');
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
        }),
      });
      const data = await res.json();
      if (res.ok) {
        setFeedback(`Custom app '${customName}' deployed.`);
        setCustomName('');
        await loadStacks();
      } else {
        setFeedback(`Deploy failed: ${data.error}`);
      }
    } finally {
      setDeploying(null);
    }
  };

  const controlStack = async (name: string, action: string) => {
    const res = await apiFetch(`/api/v1/stacks/${encodeURIComponent(name)}/${action}`, { method: 'POST' });
    if (res.ok) {
      setFeedback(`Stack '${name}' ${action} executed.`);
      await loadStacks();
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

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">{meta.title}</h2>
        <p className="text-sm text-slate-400">{meta.desc}</p>
      </div>

      {meta.cards.length > 0 && (
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          {meta.cards.map((c) => (
            <div key={c.id} className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-col justify-between space-y-4">
              <div className="space-y-2">
                <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 w-fit">{c.icon}</div>
                <h3 className="font-semibold text-white text-base">{c.name}</h3>
                <p className="text-xs text-slate-400 leading-relaxed">{c.desc}</p>
              </div>
              <button
                onClick={() => deployStack(c.id)}
                disabled={deploying === c.id}
                className="w-full flex items-center justify-center gap-2 px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
              >
                <Play className="w-3.5 h-3.5" />
                <span>{deploying === c.id ? 'Provisioning...' : 'Deploy Stack'}</span>
              </button>
            </div>
          ))}
        </div>
      )}

      {category === 'custom' && (
        <form onSubmit={deployCustom} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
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

          <button
            type="submit"
            disabled={deploying === 'custom'}
            className="flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
          >
            <Play className="w-3.5 h-3.5" />
            <span>{deploying === 'custom' ? 'Deploying...' : 'Deploy Custom App'}</span>
          </button>
        </form>
      )}

      {feedback && (
        <div className="text-sm text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-4 py-2.5">
          {feedback}
        </div>
      )}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
          Deployed {meta.title} Instances
        </div>
        <div className="divide-y divide-slate-800/70">
          {deployed.length === 0 ? (
            <div className="p-6 text-center text-xs text-slate-500">No instances deployed in this category yet.</div>
          ) : (
            deployed.map((st) => (
              <div key={st.id} className="px-4 py-3 flex items-center justify-between text-xs">
                <div className="flex items-center gap-3">
                  <span className="font-mono text-white font-medium">{st.name}</span>
                  <span className="px-2 py-0.5 rounded-full bg-slate-800 text-slate-400">{st.template}</span>
                  <span
                    className={`px-2 py-0.5 rounded-full ${
                      st.status === 'running' ? 'bg-emerald-500/10 text-emerald-400' : 'bg-slate-800 text-slate-300'
                    }`}
                  >
                    {st.status}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => openLogs(st.name)}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                  >
                    <FileText className="w-3 h-3" />
                    <span>Logs</span>
                  </button>
                  <button
                    onClick={() => controlStack(st.name, 'start')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-emerald-600/30 text-slate-200"
                  >
                    <Play className="w-3 h-3" />
                    <span>Start</span>
                  </button>
                  <button
                    onClick={() => controlStack(st.name, 'restart')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                  >
                    <RotateCw className="w-3 h-3" />
                    <span>Restart</span>
                  </button>
                  <button
                    onClick={() => controlStack(st.name, 'stop')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-rose-600/30 text-slate-200"
                  >
                    <Square className="w-3 h-3" />
                    <span>Stop</span>
                  </button>
                </div>
              </div>
            ))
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
    </div>
  );
}
