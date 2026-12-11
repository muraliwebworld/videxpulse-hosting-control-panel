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

export function SitesView() {
  const [domain, setDomain] = useState('');
  const [upstream, setUpstream] = useState('127.0.0.1:5678');
  const [engine, setEngine] = useState<'caddy' | 'nginx'>('caddy');
  const [sites, setSites] = useState<SiteRecord[]>([]);
  const [status, setStatus] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const [logModal, setLogModal] = useState<{ domain: string; type: 'access' | 'error'; text: string } | null>(null);

  const loadSites = async () => {
    try {
      const res = await apiFetch('/api/v1/sites');
      if (res.ok) {
        const data = await res.json();
        setSites(data.sites || []);
      } else {
        const data = await res.json().catch(() => ({}));
        setStatus(`Error loading sites: ${data.error || res.statusText}`);
      }
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    loadSites();
  }, []);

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

      <form onSubmit={handleAddSite} className="bg-slate-900 border border-slate-800 rounded-xl p-5 grid grid-cols-1 md:grid-cols-4 gap-4 items-end">
        <div>
          <label className="block text-xs text-slate-400 mb-1">Domain</label>
          <input
            type="text"
            required
            placeholder="n8n.yourdomain.com"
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
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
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
