import React, { useEffect, useState } from 'react';
import {
  Activity,
  Ban,
  Cpu,
  Flame,
  HardDrive,
  RefreshCw,
  ShieldCheck,
  Unlock,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

export type SettingsSubPage = 'status' | 'firewall' | 'banned' | 'shield';

interface SystemInfo {
  os: { id: string; family: string; pretty_name: string };
  cpu_arch: string;
  metrics?: {
    mem_total_mb: number;
    mem_used_mb: number;
    mem_used_percent: number;
    disk_total_gb: number;
    disk_free_gb: number;
    disk_used_percent: number;
    load_avg_1m: string;
    cpu_cores: number;
    uptime: string;
  };
  services: Record<string, string>;
}

interface Decision {
  id: number;
  origin: string;
  type: string;
  value: string;
  duration: string;
  scenario: string;
}

export function SettingsView({ subPage }: { subPage: SettingsSubPage }) {
  if (subPage === 'status') return <ServerStatusPanel />;
  if (subPage === 'firewall') return <FirewallPanel />;
  if (subPage === 'banned') return <BannedIPsPanel />;
  return <SecurityShieldPanel />;
}

function ServerStatusPanel() {
  const [info, setInfo] = useState<SystemInfo | null>(null);

  const load = async () => {
    const res = await apiFetch('/api/v1/system/info');
    if (res.ok) setInfo(await res.json());
  };

  useEffect(() => {
    load();
  }, []);

  const m = info?.metrics;

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-xl font-semibold text-white">Server Status</h2>
          <p className="text-xs text-slate-400">
            {info ? `${info.os.pretty_name} (${info.cpu_arch}) • Uptime: ${m?.uptime || '—'}` : 'Loading host telemetry...'}
          </p>
        </div>
        <button
          onClick={load}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          <span>Refresh</span>
        </button>
      </div>

      <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2">
          <div className="flex items-center gap-2 text-indigo-400 text-xs font-medium">
            <Cpu className="w-4 h-4" />
            <span>Memory (RAM)</span>
          </div>
          <div className="text-2xl font-bold text-white">
            {m ? `${m.mem_used_mb} / ${m.mem_total_mb} MB` : '—'}
          </div>
          <div className="w-full h-2 bg-slate-800 rounded-full overflow-hidden">
            <div className="h-full bg-indigo-500" style={{ width: `${Math.min(100, m?.mem_used_percent || 0)}%` }} />
          </div>
          <p className="text-xs text-slate-400">{m ? `${m.mem_used_percent}% used` : ''}</p>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2">
          <div className="flex items-center gap-2 text-emerald-400 text-xs font-medium">
            <HardDrive className="w-4 h-4" />
            <span>Storage (Root /)</span>
          </div>
          <div className="text-2xl font-bold text-white">
            {m ? `${m.disk_free_gb} GB free` : '—'}
          </div>
          <div className="w-full h-2 bg-slate-800 rounded-full overflow-hidden">
            <div className="h-full bg-emerald-500" style={{ width: `${Math.min(100, m?.disk_used_percent || 0)}%` }} />
          </div>
          <p className="text-xs text-slate-400">
            {m ? `${m.disk_used_percent}% used of ${m.disk_total_gb} GB` : ''}
          </p>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2">
          <div className="flex items-center gap-2 text-amber-400 text-xs font-medium">
            <Activity className="w-4 h-4" />
            <span>CPU &amp; Load</span>
          </div>
          <div className="text-2xl font-bold text-white">{m ? `Load ${m.load_avg_1m}` : '—'}</div>
          <p className="text-xs text-slate-400">{m ? `${m.cpu_cores} vCPUs • Uptime ${m.uptime}` : ''}</p>
        </div>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-3">
        <h3 className="text-sm font-semibold text-white">System Services</h3>
        <div className="grid grid-cols-2 md:grid-cols-4 gap-3 text-xs">
          {info &&
            Object.entries(info.services).map(([svc, st]) => (
              <div key={svc} className="bg-slate-950 border border-slate-800 rounded-lg p-3 flex items-center justify-between">
                <span className="font-mono text-slate-200">{svc}</span>
                <span className={st === 'active' ? 'text-emerald-400 font-medium' : 'text-slate-500'}>{st}</span>
              </div>
            ))}
        </div>
      </div>
    </div>
  );
}

function FirewallPanel() {
  const [rules, setRules] = useState('');
  const [port, setPort] = useState('');
  const [proto, setProto] = useState('tcp');
  const [msg, setMsg] = useState('');

  const loadRules = async () => {
    const res = await apiFetch('/api/v1/firewall/rules');
    if (res.ok) {
      const data = await res.json();
      setRules(data.rules || '');
    }
  };

  useEffect(() => {
    loadRules();
  }, []);

  const handleRule = async (action: 'allow' | 'deny') => {
    if (!port) return;
    const res = await apiFetch(`/api/v1/firewall/${action}`, {
      method: 'POST',
      body: JSON.stringify({ port: Number(port), proto }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Port ${port}/${proto} ${action}ed.` : `Error: ${data.error}`);
    if (res.ok) {
      setPort('');
      await loadRules();
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <Flame className="w-5 h-5 text-amber-400" />
          <span>Firewall Configuration</span>
        </h2>
        <p className="text-xs text-slate-400">Manage host UFW (Ubuntu) or Firewalld (AlmaLinux) port rules.</p>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap gap-3 items-end text-xs">
        <div>
          <label className="block text-slate-400 mb-1">Port</label>
          <input
            type="number"
            placeholder="8080"
            value={port}
            onChange={(e) => setPort(e.target.value)}
            className="w-32 px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div>
          <label className="block text-slate-400 mb-1">Protocol</label>
          <select
            value={proto}
            onChange={(e) => setProto(e.target.value)}
            className="px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          >
            <option value="tcp">TCP</option>
            <option value="udp">UDP</option>
          </select>
        </div>
        <button
          onClick={() => handleRule('allow')}
          className="px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white font-medium"
        >
          Allow Port
        </button>
        <button
          onClick={() => handleRule('deny')}
          className="px-4 py-2 rounded-lg bg-rose-600 hover:bg-rose-500 text-white font-medium"
        >
          Remove Port
        </button>
      </div>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-3 text-xs">
        <div>
          <h3 className="text-sm font-semibold text-white">Cloud Firewall &amp; Lightsail / EC2 Networking (Sample Rules)</h3>
          <p className="text-slate-400 mt-0.5">
            In addition to host UFW/Firewalld rules below, open these ports in your cloud provider&apos;s security group
            (e.g. <span className="text-indigo-300">AWS Lightsail → Instance → Networking → IPv4/IPv6 Firewall → + Add rule → Custom</span>):
          </p>
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left border-collapse">
            <thead>
              <tr className="border-b border-slate-800 text-slate-400">
                <th className="py-1.5 pr-4 font-medium">Application</th>
                <th className="py-1.5 pr-4 font-medium">Protocol</th>
                <th className="py-1.5 pr-4 font-medium">Port / Range</th>
                <th className="py-1.5 font-medium">Purpose</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/60 font-mono text-[11px] text-slate-200">
              <tr>
                <td className="py-1.5 pr-4 font-sans">SSH</td>
                <td className="py-1.5 pr-4">TCP</td>
                <td className="py-1.5 pr-4 text-emerald-300">22</td>
                <td className="py-1.5 font-sans text-slate-400">Server SSH access (restrict to your IP if possible)</td>
              </tr>
              <tr>
                <td className="py-1.5 pr-4 font-sans">HTTP</td>
                <td className="py-1.5 pr-4">TCP</td>
                <td className="py-1.5 pr-4 text-emerald-300">80</td>
                <td className="py-1.5 font-sans text-slate-400">Web traffic &amp; Let&apos;s Encrypt / ACME SSL verification</td>
              </tr>
              <tr>
                <td className="py-1.5 pr-4 font-sans">HTTPS</td>
                <td className="py-1.5 pr-4">TCP / UDP</td>
                <td className="py-1.5 pr-4 text-emerald-300">443</td>
                <td className="py-1.5 font-sans text-slate-400">HTTPS &amp; HTTP/3 (Caddy / Nginx)</td>
              </tr>
              <tr>
                <td className="py-1.5 pr-4 font-sans">Custom (VXPanel)</td>
                <td className="py-1.5 pr-4">TCP</td>
                <td className="py-1.5 pr-4 text-amber-300">8443</td>
                <td className="py-1.5 font-sans text-slate-400">First-time setup (<code className="text-indigo-300">https://&lt;IP&gt;:8443</code>); close after mapping domain to <code className="text-indigo-300">443</code></td>
              </tr>
              <tr>
                <td className="py-1.5 pr-4 font-sans">Custom (FTP)</td>
                <td className="py-1.5 pr-4">TCP</td>
                <td className="py-1.5 pr-4 text-slate-300">21, 40000-40100</td>
                <td className="py-1.5 font-sans text-slate-400">Optional — only needed if you use FTP Users</td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <pre className="p-4 rounded-xl bg-slate-950 border border-slate-800 font-mono text-xs text-slate-200 overflow-x-auto whitespace-pre-wrap">
        {rules || 'Loading firewall rules...'}
      </pre>
    </div>
  );
}

function BannedIPsPanel() {
  const [decisions, setDecisions] = useState<Decision[]>([]);
  const [loading, setLoading] = useState(true);
  const [msg, setMsg] = useState('');
  const [f2b, setF2b] = useState<{ installed: boolean; active: boolean; status: string } | null>(null);
  const [f2bBusy, setF2bBusy] = useState(false);

  const loadFail2Ban = async () => {
    try {
      const res = await apiFetch('/api/v1/security/fail2ban');
      if (res.ok) setF2b(await res.json());
    } catch {
      // ignore
    }
  };

  const toggleFail2Ban = async (action: 'disable' | 'enable') => {
    setF2bBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/security/fail2ban', {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setMsg(action === 'disable' ? 'fail2ban-server stopped and disabled (saves ~170 MB RAM).' : 'fail2ban-server enabled and started.');
        await loadFail2Ban();
      } else {
        setMsg(data.error || `Failed to ${action} fail2ban-server.`);
      }
    } finally {
      setF2bBusy(false);
    }
  };

  const loadDecisions = async () => {
    setLoading(true);
    try {
      const res = await apiFetch('/api/v1/security/decisions');
      if (res.ok) {
        const data = await res.json();
        setDecisions(data.decisions || []);
      }
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadDecisions();
    loadFail2Ban();
  }, []);

  const unban = async (ip: string) => {
    const res = await apiFetch('/api/v1/security/unban', {
      method: 'POST',
      body: JSON.stringify({ ip }),
    });
    if (res.ok) {
      setMsg(`Unbanned ${ip}.`);
      await loadDecisions();
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <Ban className="w-5 h-5 text-rose-400" />
            <span>Banned IP Addresses (CrowdSec IPS)</span>
          </h2>
          <p className="text-xs text-slate-400">Active firewall &amp; bouncer bans (collaborative Fail2Ban replacement).</p>
        </div>
        <button
          onClick={loadDecisions}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          <span>Refresh</span>
        </button>
      </div>

      {msg && <p className="text-xs text-emerald-400">{msg}</p>}

      {f2b?.installed && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-3 text-xs">
          <div>
            <div className="text-white font-medium">
              Legacy Fail2Ban Service:{' '}
              <span className={f2b.active ? 'text-amber-300' : 'text-slate-400'}>
                {f2b.active ? 'Running alongside CrowdSec' : 'Disabled'}
              </span>
            </div>
            <p className="text-slate-400 mt-0.5">
              CrowdSec IPS already handles brute-force protection. Disabling <code className="text-indigo-300">fail2ban-server</code> frees ~170 MB RAM and avoids duplicate firewall rules or accidental internal Docker IP bans.
            </p>
          </div>
          {f2b.active ? (
            <button
              onClick={() => toggleFail2Ban('disable')}
              disabled={f2bBusy}
              className="px-3.5 py-1.5 rounded-lg bg-rose-600/80 hover:bg-rose-500 disabled:opacity-50 text-white font-medium"
            >
              {f2bBusy ? 'Disabling...' : 'Disable fail2ban'}
            </button>
          ) : (
            <button
              onClick={() => toggleFail2Ban('enable')}
              disabled={f2bBusy}
              className="px-3.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-slate-200 font-medium"
            >
              {f2bBusy ? 'Enabling...' : 'Enable fail2ban'}
            </button>
          )}
        </div>
      )}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-3 px-4">IP Address</th>
              <th className="py-3 px-4">Origin</th>
              <th className="py-3 px-4">Reason / Scenario</th>
              <th className="py-3 px-4">Duration</th>
              <th className="py-3 px-4 text-right">Action</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {loading ? (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-500">Loading active bans...</td>
              </tr>
            ) : decisions.length === 0 ? (
              <tr>
                <td colSpan={5} className="py-6 text-center text-slate-500">No IPs currently banned.</td>
              </tr>
            ) : (
              decisions.map((d) => (
                <tr key={d.id} className="hover:bg-slate-800/40">
                  <td className="py-3 px-4 font-mono text-rose-300">{d.value}</td>
                  <td className="py-3 px-4 text-slate-300">{d.origin}</td>
                  <td className="py-3 px-4 text-slate-400">{d.scenario}</td>
                  <td className="py-3 px-4 text-slate-400">{d.duration}</td>
                  <td className="py-3 px-4 text-right">
                    <button
                      onClick={() => unban(d.value)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-emerald-600/30 text-slate-200"
                    >
                      <Unlock className="w-3 h-3" />
                      <span>Unban</span>
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}

function SecurityShieldPanel() {
  const [ip, setIp] = useState('');
  const [reason, setReason] = useState('Manual block from VXPanel');
  const [msg, setMsg] = useState('');

  const blockIP = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch('/api/v1/firewall/block-ip', {
      method: 'POST',
      body: JSON.stringify({ ip, reason }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Blocked ${ip} via CrowdSec / Host Firewall.` : data.error);
    setIp('');
  };

  return (
    <div className="bg-slate-900 border border-slate-800 rounded-xl p-6 max-w-xl space-y-4">
      <div className="flex items-center gap-2 text-emerald-400">
        <ShieldCheck className="w-5 h-5" />
        <h2 className="text-lg font-semibold text-white">CrowdSec &amp; Host Firewall Shield</h2>
      </div>
      <p className="text-sm text-slate-400">
        Immediately ban abusive IPs across UFW / Firewalld and CrowdSec bouncers.
      </p>
      <form onSubmit={blockIP} className="space-y-3">
        <input
          type="text"
          required
          placeholder="e.g. 203.0.113.42"
          value={ip}
          onChange={(e) => setIp(e.target.value)}
          className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
        />
        <input
          type="text"
          value={reason}
          onChange={(e) => setReason(e.target.value)}
          className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white"
        />
        <button className="px-4 py-2 rounded-lg bg-rose-600 hover:bg-rose-500 text-sm font-medium text-white">
          Ban IP Immediately
        </button>
      </form>
      {msg && <p className="text-xs text-emerald-400">{msg}</p>}
    </div>
  );
}
