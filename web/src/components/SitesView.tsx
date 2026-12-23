import React, { useEffect, useState } from 'react';
import { ArrowRightLeft, Globe, Plus, CheckCircle2, Shield, SlidersHorizontal, Trash2, FileText, X } from 'lucide-react';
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
  const [rulesDomain, setRulesDomain] = useState<string | null>(null);
  const [rules, setRules] = useState<Array<{ id: number; rule_type: string; source_path: string; target_url: string }>>([]);
  const [newRuleType, setNewRuleType] = useState<'redirect_301' | 'redirect_302' | 'rewrite'>('redirect_301');
  const [newRuleSource, setNewRuleSource] = useState('/old-path');
  const [newRuleTarget, setNewRuleTarget] = useState('https://example.com/new-path');
  const DEFAULT_SITE_SETTINGS = {
    client_max_body: '100M',
    proxy_read_timeout: '300s',
    gzip_enabled: true,
    security_headers: true,
    proxy_buffering: false,
    force_https: false,
    redirect_www: false,
    index_files: 'index.html index.htm index.php',
    custom_directives: '',
    apache_directives: '',
  };
  const [settingsDomain, setSettingsDomain] = useState<string | null>(null);
  const [settingsError, setSettingsError] = useState<string | null>(null);
  const [settingsLoading, setSettingsLoading] = useState(false);
  const [siteSettings, setSiteSettings] = useState(DEFAULT_SITE_SETTINGS);

  // Per-site ModSecurity WAF modal state
  const [wafDomain, setWafDomain] = useState<string | null>(null);
  const [wafEngine, setWafEngine] = useState<string>('nginx');
  const [wafModSecAvail, setWafModSecAvail] = useState(false);
  const [wafCorazaAvail, setWafCorazaAvail] = useState(false);
  const [wafConfig, setWafConfig] = useState({ waf_mode: 'detect', waf_paranoia: 1, waf_ruleset: 'owasp-crs', waf_profile: 'generic' });
  const [wafExclusions, setWafExclusions] = useState<Array<{ id: number; rule_id: number; path_prefix: string; reason: string }>>([]);
  const [wafError, setWafError] = useState<string | null>(null);
  const [newExRuleId, setNewExRuleId] = useState('');
  const [newExPath, setNewExPath] = useState('');
  const [newExReason, setNewExReason] = useState('');

  const openWAFModal = async (targetDomain: string) => {
    setWafDomain(targetDomain);
    setWafError(null);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(targetDomain)}/waf`);
    if (res.ok) {
      const data = await res.json();
      setWafEngine(data.proxy_engine || 'nginx');
      setWafModSecAvail(Boolean(data.modsec_available));
      setWafCorazaAvail(Boolean(data.coraza_available));
      if (data.config) setWafConfig(data.config);
      setWafExclusions(data.exclusions || []);
    } else {
      setWafError('Failed to load site WAF configuration');
    }
  };

  const saveSiteWAF = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!wafDomain) return;
    setWafError(null);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(wafDomain)}/waf`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(wafConfig),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setStatus(`Saved WAF settings for ${wafDomain}`);
      setWafDomain(null);
      loadSites();
    } else {
      setWafError(data.error || 'Failed to save WAF settings');
    }
  };

  const addSiteWAFExclusion = async () => {
    if (!wafDomain) return;
    const ruleId = parseInt(newExRuleId, 10);
    if (!ruleId || ruleId < 1) {
      setWafError('Enter a valid numeric ModSecurity Rule ID');
      return;
    }
    setWafError(null);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(wafDomain)}/waf/exclusions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ rule_id: ruleId, path_prefix: newExPath.trim(), reason: newExReason.trim() }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setNewExRuleId('');
      setNewExPath('');
      setNewExReason('');
      openWAFModal(wafDomain);
    } else {
      setWafError(data.error || 'Failed to add exclusion');
    }
  };

  const deleteSiteWAFExclusion = async (id: number) => {
    if (!wafDomain) return;
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(wafDomain)}/waf/exclusions/${id}`, { method: 'DELETE' });
    if (res.ok) {
      openWAFModal(wafDomain);
    }
  };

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

  const clearSiteLog = async () => {
    if (!logModal) return;
    if (!window.confirm(`Permanently clear ${logModal.type} logs for ${logModal.domain}?`)) return;
    const res = await apiFetch(
      `/api/v1/sites/${encodeURIComponent(logModal.domain)}/logs?type=${logModal.type}`,
      { method: 'DELETE' }
    );
    if (res.ok) {
      setLogModal({ ...logModal, text: '(logs cleared)' });
    }
  };

  const openRulesModal = async (targetDomain: string) => {
    setRulesDomain(targetDomain);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(targetDomain)}/rules`);
    if (res.ok) {
      const data = await res.json();
      setRules(data.rules || []);
    }
  };

  const addRule = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!rulesDomain) return;
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(rulesDomain)}/rules`, {
      method: 'POST',
      body: JSON.stringify({ rule_type: newRuleType, source_path: newRuleSource, target_url: newRuleTarget }),
    });
    if (res.ok) {
      await openRulesModal(rulesDomain);
    }
  };

  const deleteRule = async (id: number) => {
    if (!rulesDomain) return;
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(rulesDomain)}/rules/${id}`, { method: 'DELETE' });
    if (res.ok) await openRulesModal(rulesDomain);
  };

  const openSettingsModal = async (targetDomain: string) => {
    setSettingsDomain(targetDomain);
    setSettingsError(null);
    setSiteSettings(DEFAULT_SITE_SETTINGS);
    setSettingsLoading(true);
    try {
      const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(targetDomain)}/settings`);
      if (!res.ok) {
        setSettingsError('Failed to load site settings');
        return;
      }
      const data = await res.json();
      if (data.settings) setSiteSettings(data.settings);
    } catch {
      setSettingsError('Failed to load site settings');
    } finally {
      setSettingsLoading(false);
    }
  };

  const saveSiteSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settingsDomain) return;
    setSettingsError(null);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(settingsDomain)}/settings`, {
      method: 'PUT',
      body: JSON.stringify(siteSettings),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setStatus(`Updated server settings for ${settingsDomain}`);
      setSettingsDomain(null);
    } else {
      setSettingsError(data.error || 'Failed to save server settings');
    }
  };

  const insertWordPressSubpathTemplate = () => {
    const snippet = `# Route /management/ subpath to a deployed WordPress + Redis stack (adjust port e.g. 8081)
location ^~ /management/ {
    proxy_pass http://127.0.0.1:8081;
    proxy_hide_header X-Frame-Options;
    proxy_hide_header Content-Security-Policy;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    add_header X-Frame-Options "SAMEORIGIN" always;
    add_header X-Content-Type-Options "nosniff" always;
    add_header Referrer-Policy "strict-origin-when-cross-origin" always;
}

location ^~ /management/wp-json/ {
    proxy_pass http://127.0.0.1:8081;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}`;
    setSiteSettings((prev) => ({
      ...prev,
      custom_directives: prev.custom_directives ? `${prev.custom_directives}\n\n${snippet}` : snippet,
    }));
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
                        onClick={() => openRulesModal(s.domain)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300"
                        title="Redirects & Rewrites"
                      >
                        <ArrowRightLeft className="w-3 h-3" />
                        <span>Redirects</span>
                      </button>
                      <button
                        onClick={() => openWAFModal(s.domain)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-emerald-300"
                        title="Web Firewall (ModSecurity / OWASP CRS)"
                      >
                        <Shield className="w-3 h-3" />
                        <span>WAF</span>
                      </button>
                      <button
                        onClick={() => openSettingsModal(s.domain)}
                        className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                        title="Site Server Settings"
                      >
                        <SlidersHorizontal className="w-3 h-3" />
                        <span>Settings</span>
                      </button>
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
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={clearSiteLog}
                  className="px-2.5 py-1 rounded bg-rose-600/20 hover:bg-rose-600/40 text-xs text-rose-300"
                >
                  Clear Log
                </button>
                <button onClick={() => setLogModal(null)} className="text-slate-400 hover:text-white">
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {logModal.text}
            </pre>
          </div>
        </div>
      )}

      {rulesDomain && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-2xl flex flex-col max-h-[85vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between text-xs text-white font-semibold">
              <span>Redirects &amp; Rewrites — {rulesDomain}</span>
              <button type="button" onClick={() => setRulesDomain(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="p-4 space-y-4 overflow-y-auto text-xs">
              <form onSubmit={addRule} className="grid grid-cols-1 md:grid-cols-4 gap-2 items-end">
                <div>
                  <label className="block text-slate-400 mb-1">Rule Type</label>
                  <select
                    value={newRuleType}
                    onChange={(e) => setNewRuleType(e.target.value as 'redirect_301' | 'redirect_302' | 'rewrite')}
                    className="w-full px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 text-white"
                  >
                    <option value="redirect_301">301 Permanent</option>
                    <option value="redirect_302">302 Temporary</option>
                    <option value="rewrite">Internal Rewrite</option>
                  </select>
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Source Path</label>
                  <input
                    type="text"
                    required
                    value={newRuleSource}
                    onChange={(e) => setNewRuleSource(e.target.value)}
                    className="w-full px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                  />
                </div>
                <div>
                  <label className="block text-slate-400 mb-1">Target URL / URI</label>
                  <input
                    type="text"
                    required
                    value={newRuleTarget}
                    onChange={(e) => setNewRuleTarget(e.target.value)}
                    className="w-full px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                  />
                </div>
                <button className="px-3 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
                  + Add Rule
                </button>
              </form>

              <div className="divide-y divide-slate-800 border border-slate-800 rounded-lg">
                {rules.length === 0 ? (
                  <div className="p-4 text-center text-slate-500">No redirect or rewrite rules configured.</div>
                ) : (
                  rules.map((r) => (
                    <div key={r.id} className="px-3 py-2 flex items-center justify-between gap-2">
                      <div className="flex items-center gap-2 font-mono">
                        <span className="px-2 py-0.5 rounded bg-indigo-500/10 text-indigo-300 text-[10px]">{r.rule_type}</span>
                        <span className="text-white">{r.source_path}</span>
                        <span className="text-slate-500">→</span>
                        <span className="text-emerald-300">{r.target_url}</span>
                      </div>
                      <button type="button" onClick={() => deleteRule(r.id)} className="text-rose-400 hover:text-rose-300 p-1">
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  ))
                )}
              </div>
            </div>
          </div>
        </div>
      )}

      {settingsDomain && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <form onSubmit={saveSiteSettings} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl p-5 space-y-4 text-xs max-h-[90vh] overflow-y-auto">
            <div className="flex items-center justify-between text-white font-semibold">
              <span>Nginx &amp; Apache Settings — {settingsDomain}</span>
              <button type="button" onClick={() => setSettingsDomain(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            {sites.find((s) => s.domain === settingsDomain)?.proxy_engine === 'caddy' && (
              <div className="px-3 py-2 rounded-lg bg-amber-500/10 border border-amber-500/30 text-amber-300">
                This domain currently uses <strong>Caddy</strong>. The HTTP→HTTPS and non-www→www redirects apply to both Caddy and Nginx, while Additional Nginx Directives only apply when the Proxy Engine is set to <strong>Nginx</strong>.
              </div>
            )}
            {sites.find((s) => s.domain === settingsDomain)?.proxy_engine === 'nginx' && (
              <div className="px-3 py-2 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-emerald-300">
                <strong>Edge TLS Architecture:</strong> Caddy automatically manages HTTPS/Auto-SSL and HTTP→HTTPS / www redirects on ports <strong>80/443</strong> and forwards requests to this Nginx backend on <strong>127.0.0.1:18080</strong>. Custom Nginx Directives and security headers pass through untouched.
              </div>
            )}
            {settingsError && (
              <div className="px-3 py-2 rounded-lg bg-rose-950/50 border border-rose-500/30 text-rose-300 font-mono">
                {settingsError}
              </div>
            )}
            <div className="grid grid-cols-1 sm:grid-cols-3 gap-3">
              <div>
                <label className="block text-slate-400 mb-1">Max Upload Size</label>
                <input
                  type="text"
                  value={siteSettings.client_max_body}
                  onChange={(e) => setSiteSettings({ ...siteSettings, client_max_body: e.target.value })}
                  className="w-full px-3 py-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                />
              </div>
              <div>
                <label className="block text-slate-400 mb-1">Proxy Read Timeout</label>
                <input
                  type="text"
                  value={siteSettings.proxy_read_timeout}
                  onChange={(e) => setSiteSettings({ ...siteSettings, proxy_read_timeout: e.target.value })}
                  className="w-full px-3 py-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                />
              </div>
              <div>
                <label className="block text-slate-400 mb-1">Index Files</label>
                <input
                  type="text"
                  value={siteSettings.index_files}
                  onChange={(e) => setSiteSettings({ ...siteSettings, index_files: e.target.value })}
                  className="w-full px-3 py-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
                />
              </div>
            </div>
            <div className="flex flex-wrap gap-4">
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={siteSettings.gzip_enabled}
                  onChange={(e) => setSiteSettings({ ...siteSettings, gzip_enabled: e.target.checked })}
                  className="accent-indigo-500"
                />
                <span className="text-slate-200">Enable Gzip Compression</span>
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={siteSettings.security_headers}
                  onChange={(e) => setSiteSettings({ ...siteSettings, security_headers: e.target.checked })}
                  className="accent-indigo-500"
                />
                <span className="text-slate-200">Strict Security Headers (HSTS &amp; Permissions-Policy)</span>
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={siteSettings.proxy_buffering}
                  onChange={(e) => setSiteSettings({ ...siteSettings, proxy_buffering: e.target.checked })}
                  className="accent-indigo-500"
                />
                <span className="text-slate-200">Enable Proxy Buffering</span>
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={siteSettings.force_https}
                  onChange={(e) => setSiteSettings({ ...siteSettings, force_https: e.target.checked })}
                  className="accent-indigo-500"
                />
                <span className="text-slate-200">Redirect visitors from HTTP to HTTPS (SEO-friendly 301)</span>
              </label>
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={siteSettings.redirect_www}
                  disabled={settingsDomain.toLowerCase().startsWith('www.')}
                  onChange={(e) => setSiteSettings({ ...siteSettings, redirect_www: e.target.checked })}
                  className="accent-indigo-500 disabled:opacity-40"
                />
                <span className="text-slate-200">
                  Redirect non-www to www (SEO-friendly 301: https:// → https://www)
                  {settingsDomain.toLowerCase().startsWith('www.') && (
                    <span className="ml-1 text-slate-500">(already a www. domain)</span>
                  )}
                </span>
              </label>
            </div>
            <div>
              <div className="flex items-center justify-between mb-1">
                <label className="block text-slate-400">
                  Additional Nginx Directives (supports <code className="text-indigo-300">location</code>, <code className="text-indigo-300">proxy_pass</code>, <code className="text-indigo-300">add_header</code>, <code className="text-indigo-300">proxy_hide_header</code>; validated with <code className="text-indigo-300">nginx -t</code>)
                </label>
                <button
                  type="button"
                  onClick={insertWordPressSubpathTemplate}
                  className="px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-[11px] text-indigo-300"
                >
                  + WordPress Subpath (/management/) Template
                </button>
              </div>
              <textarea
                rows={10}
                value={siteSettings.custom_directives}
                onChange={(e) => setSiteSettings({ ...siteSettings, custom_directives: e.target.value })}
                placeholder="# e.g. location ^~ /management/ { proxy_pass http://127.0.0.1:8081; ... }"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">
                Apache Directives (Reference Notes — stored for migration reference; not auto-written to web root)
              </label>
              <textarea
                rows={4}
                value={siteSettings.apache_directives}
                onChange={(e) => setSiteSettings({ ...siteSettings, apache_directives: e.target.value })}
                placeholder="# Optional migration reference notes"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setSettingsDomain(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">
                Cancel
              </button>
              <button
                type="submit"
                disabled={settingsLoading}
                className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium"
              >
                {settingsLoading ? 'Loading...' : 'Save & Apply'}
              </button>
            </div>
          </form>
        </div>
      )}

      {wafDomain && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={saveSiteWAF} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-2xl p-5 space-y-4 text-xs max-h-[90vh] overflow-y-auto">
            <div className="flex items-center justify-between text-white font-semibold">
              <span className="flex items-center gap-2">
                <Shield className="w-4 h-4 text-emerald-400" />
                Web Firewall — {wafDomain}
                <span className="px-1.5 py-0.5 rounded bg-slate-800 text-[10px] uppercase text-slate-300">
                  {wafEngine === 'nginx' ? (wafModSecAvail ? 'ModSecurity v3' : 'Nginx Fallback WAF') : (wafCorazaAvail ? 'Coraza + OWASP CRS' : 'Caddy Fallback WAF')}
                </span>
              </span>
              <button type="button" onClick={() => setWafDomain(null)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>

            {wafError && <div className="p-2.5 rounded bg-red-950/60 border border-red-800/60 text-red-200">{wafError}</div>}

            {wafEngine === 'caddy' && !wafCorazaAvail && (
              <div className="p-2.5 rounded bg-amber-950/40 border border-amber-800/40 text-amber-200">
                Coraza-Caddy (<code>http.handlers.waf</code>) is not installed yet. Go to <strong>Web Firewall (WAF) → Install Coraza (Caddy)</strong> to enable full OWASP CRS v4 inspection for this site.
              </div>
            )}

            <div className="grid grid-cols-2 gap-3">
              <div>
                <label className="block text-slate-400 mb-1">Mode</label>
                <select
                  value={wafConfig.waf_mode}
                  onChange={(e) => setWafConfig({ ...wafConfig, waf_mode: e.target.value })}
                  className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
                >
                  <option value="detect">Detection Only (recommended first)</option>
                  <option value="block">Blocking (HTTP 403)</option>
                  <option value="off">Off</option>
                </select>
              </div>
              <div>
                <label className="block text-slate-400 mb-1">Paranoia Level (1–4)</label>
                <select
                  value={wafConfig.waf_paranoia}
                  onChange={(e) => setWafConfig({ ...wafConfig, waf_paranoia: parseInt(e.target.value, 10) })}
                  className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
                >
                  <option value={1}>Level 1 — Standard (lowest false positives)</option>
                  <option value={2}>Level 2 — Elevated</option>
                  <option value={3}>Level 3 — Strict</option>
                  <option value={4}>Level 4 — Paranoid</option>
                </select>
              </div>
              <div>
                <label className="block text-slate-400 mb-1">Ruleset</label>
                <select
                  value={wafConfig.waf_ruleset}
                  onChange={(e) => setWafConfig({ ...wafConfig, waf_ruleset: e.target.value })}
                  className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
                >
                  <option value="owasp-crs">OWASP CRS v4 (Free)</option>
                </select>
              </div>
              <div>
                <label className="block text-slate-400 mb-1">Application Profile</label>
                <select
                  value={wafConfig.waf_profile}
                  onChange={(e) => setWafConfig({ ...wafConfig, waf_profile: e.target.value })}
                  className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
                >
                  <option value="generic">Generic</option>
                  <option value="wordpress">WordPress (tunes /wp-admin & /wp-json)</option>
                  <option value="spa-api">SPA + JSON API</option>
                </select>
              </div>
            </div>

            <div className="border-t border-slate-800 pt-3 space-y-2">
              <div className="text-slate-300 font-medium">Rule Exclusions (structured)</div>
              <div className="flex flex-wrap gap-2">
                <input
                  value={newExRuleId}
                  onChange={(e) => setNewExRuleId(e.target.value)}
                  placeholder="Rule ID (e.g. 942100)"
                  className="p-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white w-36"
                />
                <input
                  value={newExPath}
                  onChange={(e) => setNewExPath(e.target.value)}
                  placeholder="Path prefix (optional, /wp-admin/)"
                  className="p-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white flex-1 min-w-[160px]"
                />
                <input
                  value={newExReason}
                  onChange={(e) => setNewExReason(e.target.value)}
                  placeholder="Reason"
                  className="p-1.5 rounded bg-slate-950 border border-slate-800 text-white w-36"
                />
                <button type="button" onClick={addSiteWAFExclusion} className="px-3 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-emerald-300">
                  Add
                </button>
              </div>
              {wafExclusions.length > 0 && (
                <div className="space-y-1 max-h-36 overflow-y-auto">
                  {wafExclusions.map((ex) => (
                    <div key={ex.id} className="flex items-center justify-between px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800">
                      <span className="font-mono text-slate-300">
                        Rule <strong className="text-indigo-300">{ex.rule_id}</strong>
                        {ex.path_prefix ? ` on ${ex.path_prefix}` : ' (entire site)'}
                        {ex.reason ? <span className="text-slate-500"> — {ex.reason}</span> : null}
                      </span>
                      <button type="button" onClick={() => deleteSiteWAFExclusion(ex.id)} className="text-red-400 hover:text-red-300">
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </div>
                  ))}
                </div>
              )}
            </div>

            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setWafDomain(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button type="submit" className="px-4 py-1.5 rounded bg-emerald-600 hover:bg-emerald-500 text-white font-medium">Save & Apply</button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
