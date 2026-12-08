import React, { useEffect, useState } from 'react';
import { Eye, Globe, RefreshCw, ShieldAlert, UserCheck } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface LoginVisitor {
  username: string;
  ip: string;
  user_agent: string;
  success: boolean;
  reason: string;
  created_at: string;
}

interface PageViewStat {
  ip: string;
  domain: string;
  path: string;
  status: string;
  hits: number;
  last_seen: string;
}

interface VisitorReport {
  days: number;
  logins: LoginVisitor[];
  page_views: PageViewStat[];
  unique_ips: number;
  total_views: number;
  failed_logins: number;
}

export function VisitorsView() {
  const [report, setReport] = useState<VisitorReport | null>(null);
  const [loading, setLoading] = useState(true);

  const load = async () => {
    setLoading(true);
    try {
      const res = await apiFetch('/api/v1/visitors?days=10');
      if (res.ok) setReport(await res.json());
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load();
  }, []);

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <Eye className="w-5 h-5 text-indigo-400" />
            <span>Visitor Tracker (Last 10 Days)</span>
          </h2>
          <p className="text-xs text-slate-400">
            Tracks panel login IPs and website page views from proxy access logs over the past 10 days.
          </p>
        </div>
        <button
          onClick={load}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          <span>Refresh</span>
        </button>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4 text-xs">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-slate-400 flex items-center gap-1.5">
            <Globe className="w-4 h-4 text-indigo-400" />
            <span>Unique Visitor IPs (10d)</span>
          </div>
          <div className="text-2xl font-bold text-white mt-1">{report?.unique_ips ?? 0}</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-slate-400 flex items-center gap-1.5">
            <UserCheck className="w-4 h-4 text-emerald-400" />
            <span>Website Page Views (10d)</span>
          </div>
          <div className="text-2xl font-bold text-white mt-1">{report?.total_views ?? 0}</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-slate-400 flex items-center gap-1.5">
            <ShieldAlert className="w-4 h-4 text-rose-400" />
            <span>Failed Panel Logins (10d)</span>
          </div>
          <div className="text-2xl font-bold text-white mt-1">{report?.failed_logins ?? 0}</div>
        </div>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
          Panel Login IPs (Last 10 Days)
        </div>
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-2.5 px-4">IP Address</th>
              <th className="py-2.5 px-4">Username</th>
              <th className="py-2.5 px-4">Status</th>
              <th className="py-2.5 px-4">Reason</th>
              <th className="py-2.5 px-4">Timestamp</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {!report?.logins?.length ? (
              <tr>
                <td colSpan={5} className="py-5 text-center text-slate-500">No login records in the last 10 days.</td>
              </tr>
            ) : (
              report.logins.map((l, idx) => (
                <tr key={idx} className="hover:bg-slate-800/40">
                  <td className="py-2.5 px-4 font-mono text-white">{l.ip}</td>
                  <td className="py-2.5 px-4 text-slate-300">{l.username}</td>
                  <td className="py-2.5 px-4">
                    <span className={l.success ? 'text-emerald-400' : 'text-rose-400'}>
                      {l.success ? 'Success' : 'Failed'}
                    </span>
                  </td>
                  <td className="py-2.5 px-4 text-slate-400">{l.reason}</td>
                  <td className="py-2.5 px-4 text-slate-400">{l.created_at}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
          Website Page Views (Last 10 Days)
        </div>
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-2.5 px-4">Visitor IP</th>
              <th className="py-2.5 px-4">Domain</th>
              <th className="py-2.5 px-4">Path</th>
              <th className="py-2.5 px-4">Status</th>
              <th className="py-2.5 px-4 text-right">Hits</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {!report?.page_views?.length ? (
              <tr>
                <td colSpan={5} className="py-5 text-center text-slate-500">
                  No Nginx access log page views recorded yet.
                </td>
              </tr>
            ) : (
              report.page_views.map((p, idx) => (
                <tr key={idx} className="hover:bg-slate-800/40">
                  <td className="py-2.5 px-4 font-mono text-white">{p.ip}</td>
                  <td className="py-2.5 px-4 text-indigo-300">{p.domain}</td>
                  <td className="py-2.5 px-4 font-mono text-slate-300">{p.path}</td>
                  <td className="py-2.5 px-4 text-slate-400">{p.status}</td>
                  <td className="py-2.5 px-4 text-right font-semibold text-white">{p.hits}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
