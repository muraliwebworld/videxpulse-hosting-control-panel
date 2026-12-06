import React, { useEffect, useState } from 'react';
import { Cpu, Database, Workflow, Play, Globe, RotateCw, Square } from 'lucide-react';
import { apiFetch } from '../lib/api';

const STACKS = [
  {
    id: 'n8n-queue',
    name: 'n8n Automation (Redis Queue Mode)',
    desc: 'Main webhook node + PostgreSQL + Redis AOF + scalable background workers with auto-pruning.',
    icon: <Workflow className="w-5 h-5 text-amber-400" />,
  },
  {
    id: 'ollama',
    name: 'Ollama Local AI Runtime',
    desc: 'Self-hosted LLM inference engine wired to VXPanel MCP diagnostics and n8n AI workflows.',
    icon: <Cpu className="w-5 h-5 text-indigo-400" />,
  },
  {
    id: 'qdrant',
    name: 'Qdrant Vector Database',
    desc: 'High-speed vector similarity engine for local RAG knowledge bases and semantic search.',
    icon: <Database className="w-5 h-5 text-emerald-400" />,
  },
  {
    id: 'wordpress',
    name: 'WordPress + MariaDB + Redis Cache',
    desc: 'WordPress 6 (PHP 8.3) with MariaDB 11.4 and tuned allkeys-lru Redis object cache.',
    icon: <Globe className="w-5 h-5 text-sky-400" />,
  },
];

interface StackRecord {
  id: number;
  name: string;
  template: string;
  status: string;
}

export function StacksView() {
  const [deploying, setDeploying] = useState<string | null>(null);
  const [feedback, setFeedback] = useState<string | null>(null);
  const [deployed, setDeployed] = useState<StackRecord[]>([]);

  const loadStacks = async () => {
    try {
      const res = await apiFetch('/api/v1/stacks');
      if (res.ok) {
        const data = await res.json();
        setDeployed(data.stacks || []);
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    loadStacks();
  }, []);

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
      setFeedback(res.ok ? `Stack '${templateId}' deployed on vxpanel_net.` : `Deploy failed: ${data.error}`);
      if (res.ok) await loadStacks();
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

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">One-Click AI &amp; Workflow Stacks</h2>
        <p className="text-sm text-slate-400">
          Pre-hardened Docker Compose stacks isolated on <code className="text-indigo-400">vxpanel_net</code>.
        </p>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
        {STACKS.map((s) => (
          <div key={s.id} className="bg-slate-900 border border-slate-800 rounded-xl p-5 flex flex-col justify-between space-y-4">
            <div className="space-y-2">
              <div className="p-2.5 rounded-lg bg-slate-950 border border-slate-800 w-fit">{s.icon}</div>
              <h3 className="font-semibold text-white text-base">{s.name}</h3>
              <p className="text-xs text-slate-400 leading-relaxed">{s.desc}</p>
            </div>

            <button
              onClick={() => deployStack(s.id)}
              disabled={deploying === s.id}
              className="w-full flex items-center justify-center gap-2 px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              <span>{deploying === s.id ? 'Provisioning...' : 'Deploy Stack'}</span>
            </button>
          </div>
        ))}
      </div>

      {feedback && (
        <div className="text-sm text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-4 py-2.5">
          {feedback}
        </div>
      )}

      {deployed.length > 0 && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
          <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
            Deployed Stacks
          </div>
          <div className="divide-y divide-slate-800/70">
            {deployed.map((st) => (
              <div key={st.id} className="px-4 py-3 flex items-center justify-between text-xs">
                <div className="flex items-center gap-3">
                  <span className="font-mono text-white font-medium">{st.name}</span>
                  <span className="px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">{st.status}</span>
                </div>
                <div className="flex items-center gap-2">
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
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
