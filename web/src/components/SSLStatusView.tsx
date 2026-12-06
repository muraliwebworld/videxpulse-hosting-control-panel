import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Lock,
  RefreshCw,
  ShieldX,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

interface CertStatus {
  domain: string;
  valid: boolean;
  issuer: string;
  not_before: string;
  not_after: string;
  days_left: number;
  error?: string;
  checked_at: string;
}

export function SSLStatusView() {
  const [certs, setCerts] = useState<CertStatus[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  const runProbe = async () => {
    setLoading(true);
    setError(null);
    try {
      const res = await apiFetch('/api/v1/ssl/status');
      const data = await res.json();
      if (!res.ok) {
        setError(data.error || 'Failed to probe SSL certificates');
        return;
      }
      setCerts(data.certificates || []);
    } catch {
      setError('Unable to reach VXPanel SSL monitor.');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    runProbe();
  }, []);

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-xl font-semibold text-white">SSL / TLS Certificate Monitor</h2>
          <p className="text-xs text-slate-400">
            Live TLS 1.2+ handshake verification across all SSL-enabled domains. Alerts n8n below 14 days.
          </p>
        </div>

        <button
          onClick={runProbe}
          disabled={loading}
          className="flex items-center gap-2 px-3.5 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-xs font-medium text-white"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          <span>{loading ? 'Probing TLS...' : 'Probe Now'}</span>
        </button>
      </div>

      {error && (
        <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-lg px-4 py-2.5">
          {error}
        </div>
      )}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-slate-800 bg-slate-950/60 text-[11px] uppercase tracking-wider text-slate-400">
                <th className="py-3 px-4">Domain</th>
                <th className="py-3 px-4">Status</th>
                <th className="py-3 px-4">Issuer</th>
                <th className="py-3 px-4">Expires</th>
                <th className="py-3 px-4 text-right">Remaining</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70 text-xs">
              {loading && certs.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-8 text-center text-slate-500">
                    Running live TLS probes...
                  </td>
                </tr>
              ) : certs.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-8 text-center text-slate-500">
                    No SSL-enabled domains configured yet. Add a domain in Websites &amp; Proxy first.
                  </td>
                </tr>
              ) : (
                certs.map((c) => (
                  <tr key={c.domain} className="hover:bg-slate-800/40 transition">
                    <td className="py-3.5 px-4 font-mono text-slate-100 flex items-center gap-2">
                      <Lock className="w-3.5 h-3.5 text-indigo-400 shrink-0" />
                      <span>{c.domain}</span>
                    </td>

                    <td className="py-3.5 px-4">
                      {c.valid ? (
                        <span className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-emerald-500/10 text-emerald-400 border border-emerald-500/30">
                          <CheckCircle2 className="w-3 h-3" />
                          Valid
                        </span>
                      ) : (
                        <span
                          title={c.error}
                          className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-rose-500/10 text-rose-400 border border-rose-500/30"
                        >
                          <ShieldX className="w-3 h-3" />
                          {c.error ? 'Handshake Error' : 'Expired'}
                        </span>
                      )}
                    </td>

                    <td className="py-3.5 px-4 text-slate-300">
                      {c.valid ? c.issuer || 'Unknown CA' : <span className="text-rose-400">{c.error}</span>}
                    </td>

                    <td className="py-3.5 px-4 text-slate-400 font-mono">
                      {c.valid ? new Date(c.not_after).toLocaleDateString() : '—'}
                    </td>

                    <td className="py-3.5 px-4 text-right">
                      {!c.valid ? (
                        <span className="text-rose-400 font-medium">0 days</span>
                      ) : c.days_left <= 14 ? (
                        <span className="inline-flex items-center gap-1 text-amber-400 font-medium">
                          <AlertTriangle className="w-3.5 h-3.5" />
                          {c.days_left} days
                        </span>
                      ) : (
                        <span className="text-emerald-400 font-medium">{c.days_left} days</span>
                      )}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
