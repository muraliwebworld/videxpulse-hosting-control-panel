import React, { useEffect, useState } from 'react';
import { Shield, ShieldAlert, ShieldCheck, Download, RefreshCw, Plus, X, AlertTriangle, Copy, Check, Trash2, ChevronLeft, ChevronRight } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface WAFStatus {
  modsec_available: boolean;
  module_path: string;
  crs_installed: boolean;
  crs_version: string;
  audit_log_path: string;
  coraza_available: boolean;
  coraza_audit_log_path: string;
  blocked_24h: number;
  detected_24h: number;
  sites_blocking: number;
  sites_detecting: number;
  sites_off: number;
  sites_caddy_only: number;
  caddy_sites_blocking: number;
  caddy_sites_detecting: number;
  caddy_sites_off: number;
}

interface WAFEvent {
  id: number;
  domain: string;
  client_ip: string;
  method: string;
  uri: string;
  rule_id: number;
  message: string;
  severity: string;
  action: 'blocked' | 'detected';
  created_at: string;
}

export function WAFView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [status, setStatus] = useState<WAFStatus | null>(null);
  const [events, setEvents] = useState<WAFEvent[]>([]);
  const [domainFilter, setDomainFilter] = useState('');
  const [actionFilter, setActionFilter] = useState('');
  const [page, setPage] = useState(1);
  const [total, setTotal] = useState(0);
  const [totalPages, setTotalPages] = useState(1);
  const [clearDays, setClearDays] = useState<string>('7');
  const pageSize = 20;
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const copyCommand = async (key: string, cmd: string) => {
    try {
      await navigator.clipboard.writeText(cmd);
      setCopiedCmd(key);
      setTimeout(() => setCopiedCmd(null), 2000);
    } catch {
      // clipboard API unavailable
    }
  };

  const [excludeTarget, setExcludeTarget] = useState<{ domain: string; rule_id: number; uri: string } | null>(null);
  const [excludePath, setExcludePath] = useState('');
  const [excludeReason, setExcludeReason] = useState('');

  const loadData = async (targetPage = page) => {
    try {
      const qs = new URLSearchParams();
      if (domainFilter.trim()) qs.set('domain', domainFilter.trim());
      if (actionFilter) qs.set('action', actionFilter);
      qs.set('page', String(targetPage));
      qs.set('limit', String(pageSize));

      const [stRes, evRes] = await Promise.all([
        apiFetch('/api/v1/waf/status'),
        apiFetch(`/api/v1/waf/events?${qs.toString()}`),
      ]);
      if (stRes.ok) {
        setStatus(await stRes.json());
      }
      if (evRes.ok) {
        const data = await evRes.json();
        setEvents(data.events || []);
        setTotal(data.total ?? (data.events?.length || 0));
        setPage(data.page ?? targetPage);
        setTotalPages(data.total_pages ?? 1);
      }
    } catch {
      setError('Failed to load Web Firewall status');
    }
  };

  useEffect(() => {
    loadData(1);
  }, [actionFilter]);

  const clearLogs = async () => {
    const label = clearDays === '0' ? 'ALL WAF event logs' : `WAF event logs older than ${clearDays} day(s)`;
    if (!window.confirm(`Clear ${label}?`)) return;
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const qs = clearDays === '0' ? '' : `?older_than_days=${encodeURIComponent(clearDays)}`;
      const res = await apiFetch(`/api/v1/waf/events${qs}`, { method: 'DELETE' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice(`Cleared ${data.deleted ?? 0} WAF event(s).`);
        loadData(1);
      } else {
        setError(data.error || 'Failed to clear WAF logs');
      }
    } finally {
      setBusy(false);
    }
  };

  const triggerInstall = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/waf/install', { method: 'POST' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice('ModSecurity v3 & OWASP CRS v4 installation started in background.');
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to start ModSecurity install');
      }
    } finally {
      setBusy(false);
    }
  };

  const triggerInstallCoraza = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/waf/coraza/install', { method: 'POST' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice('Coraza WAF (coraza-caddy/v2) installation started in background. Existing Caddy sites will be re-synced automatically.');
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to start Coraza-Caddy install');
      }
    } finally {
      setBusy(false);
    }
  };

  const triggerUpdateCRS = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/waf/rules/update', { method: 'POST' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice('OWASP CRS ruleset update started in background.');
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to start OWASP CRS update');
      }
    } finally {
      setBusy(false);
    }
  };

  const submitExclusion = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!excludeTarget) return;
    setError(null);
    const res = await apiFetch(`/api/v1/sites/${encodeURIComponent(excludeTarget.domain)}/waf/exclusions`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        rule_id: excludeTarget.rule_id,
        path_prefix: excludePath.trim(),
        reason: excludeReason.trim(),
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setNotice(`Added exclusion for rule ${excludeTarget.rule_id} on ${excludeTarget.domain}.`);
      setExcludeTarget(null);
      setExcludePath('');
      setExcludeReason('');
      loadData();
    } else {
      setError(data.error || 'Failed to add exclusion');
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-white flex items-center gap-2">
            <Shield className="w-5 h-5 text-emerald-400" />
            <span>Web Firewall (Coraza-Caddy + ModSecurity v3)</span>
          </h1>
          <p className="text-xs text-slate-400 mt-1">
            Inspects HTTP/HTTPS traffic against OWASP Core Rule Set v4 on both Caddy (Coraza) and Nginx (ModSecurity v3) websites.
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={() => loadData(page)}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh</span>
          </button>
          <button
            onClick={triggerInstallCoraza}
            disabled={busy}
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg disabled:opacity-50 text-white text-xs font-medium ${status?.coraza_available ? 'bg-slate-700 hover:bg-slate-600' : 'bg-emerald-600 hover:bg-emerald-500'}`}
          >
            <Download className="w-3.5 h-3.5" />
            <span>{status?.coraza_available ? 'Re-install Coraza (Caddy)' : 'Install Coraza (Caddy)'}</span>
          </button>
          {status && !status.modsec_available ? (
            <button
              onClick={triggerInstall}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-white text-xs font-medium"
            >
              <Download className="w-3.5 h-3.5" />
              <span>Install ModSecurity + OWASP CRS</span>
            </button>
          ) : (
            <button
              onClick={triggerUpdateCRS}
              disabled={busy}
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium"
            >
              <Download className="w-3.5 h-3.5" />
              <span>Update OWASP CRS</span>
            </button>
          )}
        </div>
      </div>

      {notice && (
        <div className="p-3 rounded-lg bg-emerald-950/60 border border-emerald-700/50 text-emerald-200 text-xs flex justify-between items-center">
          <span>{notice}</span>
          <button onClick={() => setNotice(null)}><X className="w-3.5 h-3.5" /></button>
        </div>
      )}
      {error && (
        <div className="p-3 rounded-lg bg-red-950/60 border border-red-700/50 text-red-200 text-xs flex justify-between items-center">
          <span>{error}</span>
          <button onClick={() => setError(null)}><X className="w-3.5 h-3.5" /></button>
        </div>
      )}

      {status && !status.modsec_available && (
        <div className="p-4 rounded-xl bg-amber-950/40 border border-amber-700/40 text-amber-200 text-xs flex items-start gap-2.5">
          <AlertTriangle className="w-4 h-4 shrink-0 mt-0.5 text-amber-400" />
          <div>
            <p className="font-medium">ModSecurity v3 module is not yet installed on Nginx.</p>
            <p className="text-amber-300/80 mt-0.5">
              Nginx sites are currently protected by the built-in VXPanel fallback rules. Click <strong>Install ModSecurity + OWASP CRS</strong> above to enable full OWASP CRS v4 inspection.
            </p>
          </div>
        </div>
      )}

      <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-5 gap-3">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Caddy Engine</div>
          <div className="text-sm font-semibold mt-1 flex items-center gap-1.5">
            {status?.coraza_available ? (
              <><ShieldCheck className="w-4 h-4 text-emerald-400" /><span className="text-emerald-300">Coraza + CRS</span></>
            ) : (
              <><ShieldAlert className="w-4 h-4 text-amber-400" /><span className="text-amber-300">Fallback Rules</span></>
            )}
          </div>
          <div className="text-[11px] text-slate-500 mt-1">
            coraza-caddy/v2 (embedded CRS)
          </div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Nginx Engine</div>
          <div className="text-sm font-semibold mt-1 flex items-center gap-1.5">
            {status?.modsec_available ? (
              <><ShieldCheck className="w-4 h-4 text-emerald-400" /><span className="text-emerald-300">ModSecurity v3</span></>
            ) : (
              <><ShieldAlert className="w-4 h-4 text-amber-400" /><span className="text-amber-300">Fallback Rules</span></>
            )}
          </div>
          <div className="text-[11px] text-slate-500 mt-1">
            CRS: {status?.crs_installed ? `v${status.crs_version}` : 'Not installed'}
          </div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Blocked (24h)</div>
          <div className="text-xl font-bold text-red-400 mt-1">{status?.blocked_24h ?? 0}</div>
          <div className="text-[11px] text-slate-500 mt-1">HTTP 403 by WAF</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Detected (24h)</div>
          <div className="text-xl font-bold text-amber-400 mt-1">{status?.detected_24h ?? 0}</div>
          <div className="text-[11px] text-slate-500 mt-1">DetectionOnly mode hits</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Sites Coverage</div>
          <div className="text-sm font-semibold text-white mt-1">
            {(status?.sites_blocking ?? 0) + (status?.caddy_sites_blocking ?? 0)} block · {(status?.sites_detecting ?? 0) + (status?.caddy_sites_detecting ?? 0)} detect
          </div>
          <div className="text-[11px] text-slate-500 mt-1">
            Caddy: {status?.sites_caddy_only ?? 0} · Nginx off: {status?.sites_off ?? 0}
          </div>
        </div>
      </div>

      <div className="p-3.5 rounded-xl bg-slate-900/70 border border-slate-800 text-xs text-slate-300 space-y-2">
        <div className="flex items-start justify-between gap-2">
          <div>
            <p className="font-medium text-slate-200">Optional: Prevent OS upgrades from overwriting Coraza-enabled Caddy</p>
            <p className="text-[11px] text-slate-400 mt-0.5">
              Future <code className="text-slate-300">dnf upgrade</code> / <code className="text-slate-300">apt upgrade</code> may replace <code className="text-slate-300">/usr/bin/caddy</code> with the stock binary. You can re-run <strong>Re-install Coraza (Caddy)</strong> anytime, or pin the package manually:
            </p>
          </div>
        </div>
        <div className="grid grid-cols-1 md:grid-cols-2 gap-2 pt-0.5">
          <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-[11px]">
            <span className="text-slate-300 truncate">sudo dnf install -y python3-dnf-plugin-versionlock &amp;&amp; sudo dnf versionlock add caddy</span>
            <button
              type="button"
              onClick={() => copyCommand('dnf', 'sudo dnf install -y python3-dnf-plugin-versionlock && sudo dnf versionlock add caddy')}
              className="shrink-0 text-slate-400 hover:text-white"
              title="Copy AlmaLinux/RHEL command"
            >
              {copiedCmd === 'dnf' ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
            </button>
          </div>
          <div className="flex items-center justify-between gap-2 px-2.5 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-[11px]">
            <span className="text-slate-300 truncate">sudo apt-mark hold caddy</span>
            <button
              type="button"
              onClick={() => copyCommand('apt', 'sudo apt-mark hold caddy')}
              className="shrink-0 text-slate-400 hover:text-white"
              title="Copy Debian/Ubuntu command"
            >
              {copiedCmd === 'apt' ? <Check className="w-3.5 h-3.5 text-emerald-400" /> : <Copy className="w-3.5 h-3.5" />}
            </button>
          </div>
        </div>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="p-4 border-b border-slate-800 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2">
            <h2 className="text-sm font-medium text-white">Recent WAF Events</h2>
            <span className="text-[11px] text-slate-400">({total} total · newest first)</span>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <input
              value={domainFilter}
              onChange={(e) => setDomainFilter(e.target.value)}
              onKeyDown={(e) => e.key === 'Enter' && loadData(1)}
              placeholder="Filter domain..."
              className="px-2.5 py-1 rounded bg-slate-950 border border-slate-800 text-white w-40"
            />
            <select
              value={actionFilter}
              onChange={(e) => setActionFilter(e.target.value)}
              className="px-2.5 py-1 rounded bg-slate-950 border border-slate-800 text-white"
            >
              <option value="">All actions</option>
              <option value="blocked">Blocked</option>
              <option value="detected">Detected</option>
            </select>
            <button onClick={() => loadData(1)} className="px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200">
              Filter
            </button>
            <div className="flex items-center gap-1 pl-2 border-l border-slate-800">
              <select
                value={clearDays}
                onChange={(e) => setClearDays(e.target.value)}
                className="px-2 py-1 rounded bg-slate-950 border border-slate-800 text-slate-200"
              >
                <option value="1">Older than 1d</option>
                <option value="7">Older than 7d</option>
                <option value="30">Older than 30d</option>
                <option value="0">All logs</option>
              </select>
              <button
                onClick={clearLogs}
                disabled={busy}
                className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-red-950/70 hover:bg-red-900/80 border border-red-800/50 text-red-200 disabled:opacity-50"
              >
                <Trash2 className="w-3 h-3" />
                <span>Clear</span>
              </button>
            </div>
          </div>
        </div>

        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead className="bg-slate-950/60 text-slate-400">
              <tr>
                <th className="py-2.5 px-3">Time (UTC)</th>
                <th className="py-2.5 px-3">Action</th>
                <th className="py-2.5 px-3">Domain</th>
                <th className="py-2.5 px-3">Client IP</th>
                <th className="py-2.5 px-3">Request</th>
                <th className="py-2.5 px-3">Rule ID</th>
                <th className="py-2.5 px-3">Message</th>
                <th className="py-2.5 px-3 text-right">Action</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {events.length === 0 ? (
                <tr>
                  <td colSpan={8} className="py-8 text-center text-slate-500">
                    No WAF events recorded for this filter. Audit logs: <code className="text-slate-400">{status?.coraza_audit_log_path || '/var/log/caddy/coraza_audit.log'}</code> · <code className="text-slate-400">{status?.audit_log_path || '/var/log/nginx/modsec_audit.log'}</code>
                  </td>
                </tr>
              ) : (
                events.map((ev) => (
                  <tr key={ev.id} className="hover:bg-slate-800/40">
                    <td className="py-2.5 px-3 font-mono text-[11px] text-slate-400 whitespace-nowrap">{ev.created_at || '-'}</td>
                    <td className="py-2.5 px-3">
                      <span className={`px-2 py-0.5 rounded text-[11px] font-medium ${ev.action === 'blocked' ? 'bg-red-950 text-red-300 border border-red-800/60' : 'bg-amber-950 text-amber-300 border border-amber-800/60'}`}>
                        {ev.action}
                      </span>
                    </td>
                    <td className="py-2.5 px-3 font-mono text-white">{ev.domain || '-'}</td>
                    <td className="py-2.5 px-3 font-mono text-slate-300">{ev.client_ip}</td>
                    <td className="py-2.5 px-3 font-mono text-slate-400 max-w-xs truncate" title={`${ev.method} ${ev.uri}`}>
                      {ev.method} {ev.uri}
                    </td>
                    <td className="py-2.5 px-3 font-mono text-indigo-300">{ev.rule_id || '-'}</td>
                    <td className="py-2.5 px-3 text-slate-300 max-w-sm truncate" title={ev.message}>{ev.message}</td>
                    <td className="py-2.5 px-3 text-right">
                      {ev.domain && ev.rule_id > 0 && (
                        <button
                          onClick={() => {
                            setExcludeTarget({ domain: ev.domain, rule_id: ev.rule_id, uri: ev.uri });
                            setExcludePath('');
                            setExcludeReason('False positive reviewed from WAF events');
                          }}
                          className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                        >
                          <Plus className="w-3 h-3" />
                          <span>Exclude</span>
                        </button>
                      )}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>

        <div className="px-4 py-3 border-t border-slate-800 flex items-center justify-between text-xs text-slate-400">
          <span>
            Showing page <strong className="text-white">{page}</strong> of <strong className="text-white">{totalPages}</strong> ({pageSize} per page)
          </span>
          <div className="flex items-center gap-2">
            <button
              onClick={() => loadData(Math.max(1, page - 1))}
              disabled={page <= 1}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 disabled:opacity-40"
            >
              <ChevronLeft className="w-3.5 h-3.5" />
              <span>Prev</span>
            </button>
            <button
              onClick={() => loadData(Math.min(totalPages, page + 1))}
              disabled={page >= totalPages}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200 disabled:opacity-40"
            >
              <span>Next</span>
              <ChevronRight className="w-3.5 h-3.5" />
            </button>
          </div>
        </div>
      </div>

      {excludeTarget && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={submitExclusion} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold">
              <span>Exclude Rule {excludeTarget.rule_id} — {excludeTarget.domain}</span>
              <button type="button" onClick={() => setExcludeTarget(null)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Path Prefix (optional, e.g. /wp-admin/)</label>
              <input
                value={excludePath}
                onChange={(e) => setExcludePath(e.target.value)}
                placeholder="Leave blank for entire site"
                className="w-full p-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Reason</label>
              <input
                value={excludeReason}
                onChange={(e) => setExcludeReason(e.target.value)}
                className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setExcludeTarget(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button type="submit" className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium">Add Exclusion</button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
