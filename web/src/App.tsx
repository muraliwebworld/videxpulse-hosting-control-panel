import React, { useEffect, useState } from 'react';
import {
  Activity,
  BookOpen,
  Bot,
  FolderOpen,
  Globe,
  HardDriveUpload,
  Layers,
  Lock,
  LogOut,
  RefreshCw,
  ShieldCheck,
  Terminal,
} from 'lucide-react';
import { apiFetch } from './lib/api';
import { LoginView } from './components/LoginView';
import { SitesView } from './components/SitesView';
import { StacksView } from './components/StacksView';
import { FileManagerView } from './components/FileManagerView';
import { SSLStatusView } from './components/SSLStatusView';
import { TerminalView } from './components/TerminalView';
import { BackupsView } from './components/BackupsView';
import { EventsView } from './components/EventsView';
import { HelpView } from './components/HelpView';
import { AICopilotDrawer } from './components/AICopilotDrawer';

interface SystemInfo {
  os: { id: string; family: string; pretty_name: string };
  cpu_arch: string;
  services: Record<string, string>;
}

type TabKey = 'sites' | 'stacks' | 'files' | 'ssl' | 'security' | 'backups' | 'events' | 'terminal' | 'help';

export function App() {
  const [token, setToken] = useState<string | null>(() => localStorage.getItem('vxpanel_token'));
  const [tab, setTab] = useState<TabKey>('sites');
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [copilotOpen, setCopilotOpen] = useState(false);

  useEffect(() => {
    const onUnauth = () => setToken(null);
    window.addEventListener('vxpanel:unauthorized', onUnauth);
    return () => window.removeEventListener('vxpanel:unauthorized', onUnauth);
  }, []);

  const fetchSystem = async () => {
    if (!token) return;
    try {
      const res = await apiFetch('/api/v1/system/info');
      if (res.ok) setSysInfo(await res.json());
    } catch {
      // ignore offline dev transient error
    }
  };

  useEffect(() => {
    if (!token) return;
    fetchSystem();
    const timer = setInterval(fetchSystem, 10000);
    return () => clearInterval(timer);
  }, [token]);

  if (!token) {
    return <LoginView onSuccess={(newToken) => setToken(newToken)} />;
  }

  const logout = () => {
    localStorage.removeItem('vxpanel_token');
    setToken(null);
  };

  return (
    <div className="min-h-screen flex flex-col">
      <header className="border-b border-slate-800 bg-slate-900/80 backdrop-blur px-6 py-3 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <div className="h-9 w-9 rounded-lg bg-indigo-600 flex items-center justify-center font-bold text-white">
            VX
          </div>
          <div>
            <h1 className="font-semibold text-base tracking-tight text-white">
              VXPanel <span className="text-xs font-normal text-slate-400">Videxpulse</span>
            </h1>
            <p className="text-xs text-slate-400">
              {sysInfo ? `${sysInfo.os.pretty_name} • ${sysInfo.cpu_arch}` : 'Connecting to daemon...'}
            </p>
          </div>
        </div>

        <div className="hidden md:flex items-center gap-2">
          {sysInfo &&
            Object.entries(sysInfo.services).map(([name, status]) => (
              <span
                key={name}
                className={`px-2.5 py-1 rounded-full text-xs font-medium border flex items-center gap-1.5 ${
                  status === 'active'
                    ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/30'
                    : 'bg-slate-800 text-slate-400 border-slate-700'
                }`}
              >
                <span
                  className={`h-1.5 w-1.5 rounded-full ${
                    status === 'active' ? 'bg-emerald-400' : 'bg-slate-500'
                  }`}
                />
                {name}
              </span>
            ))}
          <button
            onClick={fetchSystem}
            title="Refresh telemetry"
            className="p-1.5 text-slate-400 hover:text-white rounded-lg hover:bg-slate-800"
          >
            <RefreshCw className="w-4 h-4" />
          </button>
        </div>

        <div className="flex items-center gap-2">
          <button
            onClick={() => setCopilotOpen(true)}
            className="flex items-center gap-2 px-3.5 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white"
          >
            <Bot className="w-4 h-4" />
            <span>AI Ops Co-Pilot</span>
          </button>
          <button
            onClick={logout}
            title="Sign out"
            className="p-2 text-slate-400 hover:text-white rounded-lg hover:bg-slate-800"
          >
            <LogOut className="w-4 h-4" />
          </button>
        </div>
      </header>

      <div className="flex flex-1">
        <aside className="w-56 border-r border-slate-800 bg-slate-900/40 p-4 space-y-1">
          <NavBtn active={tab === 'sites'} onClick={() => setTab('sites')} icon={<Globe className="w-4 h-4" />} label="Websites & Proxy" />
          <NavBtn active={tab === 'stacks'} onClick={() => setTab('stacks')} icon={<Layers className="w-4 h-4" />} label="AI & App Stacks" />
          <NavBtn active={tab === 'files'} onClick={() => setTab('files')} icon={<FolderOpen className="w-4 h-4" />} label="File Manager" />
          <NavBtn active={tab === 'ssl'} onClick={() => setTab('ssl')} icon={<Lock className="w-4 h-4" />} label="SSL Monitor" />
          <NavBtn active={tab === 'security'} onClick={() => setTab('security')} icon={<ShieldCheck className="w-4 h-4" />} label="Security Shield" />
          <NavBtn active={tab === 'backups'} onClick={() => setTab('backups')} icon={<HardDriveUpload className="w-4 h-4" />} label="Backups" />
          <NavBtn active={tab === 'events'} onClick={() => setTab('events')} icon={<Activity className="w-4 h-4" />} label="Events & n8n" />
          <NavBtn active={tab === 'terminal'} onClick={() => setTab('terminal')} icon={<Terminal className="w-4 h-4" />} label="Browser Terminal" />
          <NavBtn active={tab === 'help'} onClick={() => setTab('help')} icon={<BookOpen className="w-4 h-4" />} label="Help & Docs" />
        </aside>

        <main className="flex-1 p-6 max-w-6xl">
          {tab === 'sites' && <SitesView />}
          {tab === 'stacks' && <StacksView />}
          {tab === 'files' && <FileManagerView />}
          {tab === 'ssl' && <SSLStatusView />}
          {tab === 'security' && <SecurityQuickCard />}
          {tab === 'backups' && <BackupsView />}
          {tab === 'events' && <EventsView />}
          {tab === 'terminal' && <TerminalView />}
          {tab === 'help' && <HelpView />}
        </main>
      </div>

      <AICopilotDrawer open={copilotOpen} onClose={() => setCopilotOpen(false)} />
    </div>
  );
}

function NavBtn({
  active,
  onClick,
  icon,
  label,
}: {
  active: boolean;
  onClick: () => void;
  icon: React.ReactNode;
  label: string;
}) {
  return (
    <button
      onClick={onClick}
      className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition ${
        active
          ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
          : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
      }`}
    >
      {icon}
      <span>{label}</span>
    </button>
  );
}

function SecurityQuickCard() {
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
