import React, { useEffect, useState } from 'react';
import { Globe, Plus, CheckCircle2, Trash2, FileText, X } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface SiteRecord {
  id: number;
  domain: string;
  proxy_engine: 'caddy' | 'nginx';
  upstream_target: string;
  ssl_enabled: boolean;
  waf_enabled: boolean;
  status: string;
}

interface StackItem {
  name: string;
  template: string;
  host_port?: number;
  status: string;
}

interface NativeAppItem {
  name: string;
  runtime: string;
  port?: number;
  status: string;
}

type ProxyCategory = 'n8n' | 'wordpress' | 'phpmyadmin' | 'docker' | 'qdrant' | 'ollama' | 'native' | 'custom';

const CATEGORY_CONFIG: Array<{
  id: ProxyCategory;
  label: string;
  defaultPort: number;
  placeholder: string;
}> = [
  { id: 'n8n', label: 'n8n Automation', defaultPort: 5678, placeholder: 'n8n.yourdomain.com' },
  { id: 'wordpress', label: 'WordPress + Redis', defaultPort: 8081, placeholder: 'blog.yourdomain.com' },
  { id: 'phpmyadmin', label: 'phpMyAdmin', defaultPort: 8088, placeholder: 'pma.yourdomain.com' },
  { id: 'docker', label: 'Custom Docker Apps', defaultPort: 3000, placeholder: 'app.yourdomain.com' },
  { id: 'qdrant', label: 'Qdrant Vector DB', defaultPort: 6333, placeholder: 'qdrant.yourdomain.com' },
  { id: 'ollama', label: 'Ollama Local AI', defaultPort: 11434, placeholder: 'ollama.yourdomain.com' },
  { id: 'native', label: 'Native Apps (No Docker)', defaultPort: 3100, placeholder: 'site.yourdomain.com' },
  { id: 'custom', label: 'Custom / Panel Upstream', defaultPort: 8443, placeholder: 'panel.yourdomain.com' },
];

export function SitesView() {
  const [domain, setDomain] = useState('');
  const [category, setCategory] = useState<ProxyCategory>('n8n');
  const [port, setPort] = useState<string>('5678');
  const [selectedInstance, setSelectedInstance] = useState<string>('');
  const [upstream, setUpstream] = useState('127.0.0.1:5678');
  const [engine, setEngine] = useState<'caddy' | 'nginx'>('caddy');
  const [sites, setSites] = useState<SiteRecord[]>([]);
  const [stacks, setStacks] = useState<StackItem[]>([]);
  const [nativeApps, setNativeApps] = useState<NativeAppItem[]>([]);
  const [status, setStatus] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [logModal, setLogModal] = useState<{ domain: string; type: 'access' | 'error'; text: string } | null>(null);

  const loadSites = async () => {
    try {
      const [sitesRes, stacksRes, nativeRes] = await Promise.all([
        apiFetch('/api/v1/sites'),
        apiFetch('/api/v1/stacks'),
        apiFetch('/api/v1/native-apps'),
      ]);
      if (sitesRes.ok) {
        const data = await sitesRes.json();
        setSites(data.sites || []);
      } else {
        const data = await sitesRes.json().catch(() => ({}));
        setStatus(`Error loading sites: ${data.error || sitesRes.statusText}`);
      }
      if (stacksRes.ok) {
        const sData = await stacksRes.json();
        setStacks(sData.stacks || []);
      }
      if (nativeRes.ok) {
        const nData = await nativeRes.json();
        setNativeApps(nData.apps || []);
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    loadSites();
  }, []);

  const instancesForCategory = (cat: ProxyCategory) => {
    if (cat === 'native') {
      return nativeApps.map((a) => ({
        name: a.name,
        port: a.port || 3100,
        status: a.status,
      }));
    }
    const matchTemplate = (tpl: string) => {
      if (cat === 'n8n') return tpl === 'n8n-lite' || tpl === 'n8n-queue';
      if (cat === 'wordpress') return tpl === 'wordpress';
      if (cat === 'phpmyadmin') return tpl === 'phpmyadmin';
      if (cat === 'docker') return tpl === 'custom';
      if (cat === 'qdrant') return tpl === 'qdrant';
      if (cat === 'ollama') return tpl === 'ollama';
      return false;
    };
    return stacks
      .filter((s) => matchTemplate(s.template))
      .map((s) => ({
        name: s.name,
        port: s.host_port || CATEGORY_CONFIG.find((c) => c.id === cat)?.defaultPort || 8081,
        status: s.status,
      }));
  };

  const handleCategoryChange = (nextCat: ProxyCategory) => {
    setCategory(nextCat);
    const matching = instancesForCategory(nextCat);
    const cfg = CATEGORY_CONFIG.find((c) => c.id === nextCat)!;
    if (matching.length > 0) {
      const first = matching[0];
      setSelectedInstance(first.name);
      setPort(String(first.port));
      setUpstream(`127.0.0.1:${first.port}`);
    } else {
      setSelectedInstance('');
      setPort(String(cfg.defaultPort));
      setUpstream(nextCat === 'custom' ? `https://127.0.0.1:${cfg.defaultPort}` : `127.0.0.1:${cfg.defaultPort}`);
    }
  };

  const handleInstanceChange = (name: string) => {
    setSelectedInstance(name);
    const inst = instancesForCategory(category).find((i) => i.name === name);
    if (inst) {
      setPort(String(inst.port));
      setUpstream(`127.0.0.1:${inst.port}`);
    }
  };

  const handlePortChange = (nextPort: string) => {
    const digits = nextPort.replace(/[^\d]/g, '');
    setPort(digits);
    if (digits) {
      if (upstream.startsWith('https://')) {
        setUpstream(`https://127.0.0.1:${digits}`);
      } else {
        setUpstream(`127.0.0.1:${digits}`);
      }
    }
  };

  const handleAddSite = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setStatus(null);
    try {
      const res = await apiFetch('/api/v1/sites', {
        method: 'POST',
        body: JSON.stringify({
          domain,
          proxy_engine: engine,
          upstream_target: upstream,
          ssl_enabled: true,
          waf_enabled: true,
        }),
      });
      const data = await res.json();
      setStatus(res.ok ? `Route active for ${domain} via ${engine.toUpperCase()}` : `Error: ${data.error}`);
      if (res.ok) {
        setDomain('');
        await loadSites();
      }
    } finally {
      setLoading(false);
    }
  };

  const handleDelete = async (targetDomain: string) => {
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(targetDomain)}`, {
      method: 'DELETE',
    });
    if (res.ok) {
      setStatus(`Removed route for ${targetDomain}`);
      await loadSites();
    }
  };

  const openSiteLog = async (targetDomain: string, logType: 'access' | 'error') => {
    setLogModal({ domain: targetDomain, type: logType, text: 'Loading logs...' });
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(targetDomain)}/logs?type=${logType}&lines=120`);
    const data = await res.json();
    setLogModal({
      domain: targetDomain,
      type: logType,
      text: res.ok ? data.logs || '(empty)' : `Error: ${data.error}`,
    });
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">Websites &amp; Reverse Proxy</h2>
        <p className="text-sm text-slate-400">
          Route domains with zero-downtime Caddy Auto-SSL or atomic <code className="text-indigo-400">nginx -t</code> vhosts.
        </p>
      </div>

      <form onSubmit={handleAddSite} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div>
            <label className="block text-xs text-slate-400 mb-1">Stack / App Category</label>
            <select
              value={category}
              onChange={(e) => handleCategoryChange(e.target.value as ProxyCategory)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
            >
              {CATEGORY_CONFIG.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.label}
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">Deployed Stack / App (optional)</label>
            <select
              value={selectedInstance}
              onChange={(e) => handleInstanceChange(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
            >
              <option value="">
                {instancesForCategory(category).length === 0 ? 'No active stack in this category (manual port)' : 'Select deployed instance...'}
              </option>
              {instancesForCategory(category).map((inst) => (
                <option key={inst.name} value={inst.name}>
                  {inst.name} (:{inst.port} • {inst.status})
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">Local Port (Editable)</label>
            <input
              type="text"
              inputMode="numeric"
              placeholder="5678"
              value={port}
              onChange={(e) => handlePortChange(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm font-mono text-white"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-4 gap-4 items-end">
          <div>
            <label className="block text-xs text-slate-400 mb-1">Domain</label>
            <input
              type="text"
              required
              placeholder={CATEGORY_CONFIG.find((c) => c.id === category)?.placeholder || 'app.yourdomain.com'}
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
            />
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">Upstream Target</label>
            <input
              type="text"
              required
              placeholder="127.0.0.1:5678"
              value={upstream}
              onChange={(e) => setUpstream(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm font-mono text-white"
            />
          </div>

          <div>
            <label className="block text-xs text-slate-400 mb-1">Proxy Engine</label>
            <select
              value={engine}
              onChange={(e) => setEngine(e.target.value as 'caddy' | 'nginx')}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
            >
              <option value="caddy">Caddy (Auto-SSL + HTTP/3)</option>
              <option value="nginx">Nginx (Atomic Vhost)</option>
            </select>
          </div>

          <button
            disabled={loading}
            className="flex items-center justify-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-sm font-medium text-white disabled:opacity-50"
          >
            <Plus className="w-4 h-4" />
            <span>{loading ? 'Applying...' : 'Deploy Route'}</span>
          </button>
        </div>
      </form>

      {status && (
        <div className="flex items-center gap-2 text-sm text-emerald-400 bg-emerald-500/10 border border-emerald-500/30 rounded-lg px-4 py-2.5">
          <CheckCircle2 className="w-4 h-4 shrink-0" />
          <span>{status}</span>
        </div>
      )}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-3 px-4">Domain</th>
              <th className="py-3 px-4">Engine</th>
              <th className="py-3 px-4">Upstream</th>
              <th className="py-3 px-4 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {sites.length === 0 ? (
              <tr>
                <td colSpan={4} className="py-6 text-center text-slate-500">
                  No sites routed yet.
                </td>
              </tr>
            ) : (
              sites.map((s) => (
                <tr key={s.id} className="hover:bg-slate-800/40">
                  <td className="py-3 px-4 font-mono text-white flex items-center gap-2">
                    <Globe className="w-3.5 h-3.5 text-indigo-400" />
                    <span>{s.domain}</span>
                  </td>
                  <td className="py-3 px-4 uppercase text-slate-300">{s.proxy_engine}</td>
                  <td className="py-3 px-4 font-mono text-slate-400">{s.upstream_target}</td>
                  <td className="py-3 px-4 text-right">
                    <div className="inline-flex items-center gap-1.5">
                      <button
                        onClick={() => openSiteLog(s.domain, 'access')}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                        title="Access Log"
                      >
                        <FileText className="w-3 h-3" />
                        <span>Access</span>
                      </button>
                      <button
                        onClick={() => openSiteLog(s.domain, 'error')}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-amber-300"
                        title="Error Log"
                      >
                        <FileText className="w-3 h-3" />
                        <span>Error</span>
                      </button>
                      <button
                        onClick={() => handleDelete(s.domain)}
                        className="p-1.5 text-slate-400 hover:text-rose-400 rounded hover:bg-slate-800"
                        title="Delete route"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {logModal && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl flex flex-col max-h-[80vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">
                {logModal.domain} — {logModal.type.toUpperCase()} LOG
              </span>
              <button onClick={() => setLogModal(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {logModal.text}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
