import React, { useEffect, useState } from 'react';
import {
  Activity,
  BookOpen,
  Bot,
  ChevronDown,
  ChevronRight,
  Database,
  Eye,
  FolderOpen,
  Globe,
  HardDriveUpload,
  Layers,
  Lock,
  LogOut,
  RefreshCw,
  ScanSearch,
  Settings,
  Terminal,
  UserCircle,
  Users,
} from 'lucide-react';
import { apiFetch } from './lib/api';
import { LoginView } from './components/LoginView';
import { SitesView } from './components/SitesView';
import { StacksView } from './components/StacksView';
import { StackDetailView, type StackCategory } from './components/StackDetailView';
import { FileManagerView } from './components/FileManagerView';
import { SSLStatusView } from './components/SSLStatusView';
import { TerminalView } from './components/TerminalView';
import { BackupsView } from './components/BackupsView';
import { EventsView } from './components/EventsView';
import { HelpView } from './components/HelpView';
import { SettingsView, type SettingsSubPage } from './components/SettingsView';
import { UsersView } from './components/UsersView';
import { ProfileView } from './components/ProfileView';
import { DatabasesView } from './components/DatabasesView';
import { VisitorsView } from './components/VisitorsView';
import { ScannerView } from './components/ScannerView';
import { AICopilotDrawer } from './components/AICopilotDrawer';

interface SystemInfo {
  os: { id: string; family: string; pretty_name: string };
  cpu_arch: string;
  services: Record<string, string>;
}

type TabKey =
  | 'sites'
  | 'stacks'
  | 'stack:n8n'
  | 'stack:ollama'
  | 'stack:qdrant'
  | 'stack:wordpress'
  | 'stack:custom'
  | 'databases'
  | 'files'
  | 'ssl'
  | 'visitors'
  | 'scanner'
  | 'backups'
  | 'events'
  | 'users'
  | 'profile'
  | 'settings:status'
  | 'settings:firewall'
  | 'settings:banned'
  | 'settings:shield'
  | 'terminal'
  | 'help';

export function App() {
  const [token, setToken] = useState<string | null>(() => localStorage.getItem('vxpanel_token'));
  const [tab, setTab] = useState<TabKey>('sites');
  const [stacksExpanded, setStacksExpanded] = useState(true);
  const [settingsExpanded, setSettingsExpanded] = useState(false);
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

  const selectStackCategory = (cat: StackCategory) => {
    setStacksExpanded(true);
    setTab(`stack:${cat}` as TabKey);
  };

  return (
    <div className="min-h-screen flex flex-col">
      <header className="border-b border-slate-800 bg-slate-900/80 backdrop-blur px-6 py-3 flex items-center justify-between">
        <div className="flex items-center gap-3">
          <div className="h-9 w-9 rounded-lg bg-indigo-600 flex items-center justify-center font-bold text-white">
            VP
          </div>
          <div>
            <h1 className="font-semibold text-base tracking-tight text-white">
              VidexPulse <span className="text-xs font-normal text-slate-400">Control Panel</span>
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
        <aside className="w-60 border-r border-slate-800 bg-slate-900/40 p-3 space-y-1">
          <NavBtn active={tab === 'sites'} onClick={() => setTab('sites')} icon={<Globe className="w-4 h-4" />} label="Websites & Proxy" />

          {/* Expand/Collapse AI & App Stacks */}
          <div>
            <button
              onClick={() => {
                setTab('stacks');
                setStacksExpanded((v) => !v);
              }}
              className={`w-full flex items-center justify-between px-3 py-2 rounded-lg text-sm font-medium transition ${
                tab === 'stacks' || tab.startsWith('stack:')
                  ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
                  : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
              }`}
            >
              <span className="flex items-center gap-2.5">
                <Layers className="w-4 h-4" />
                <span>AI &amp; App Stacks</span>
              </span>
              {stacksExpanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
            </button>
            {stacksExpanded && (
              <div className="mt-1 ml-4 pl-2 border-l border-slate-800 space-y-0.5">
                <SubNavBtn active={tab === 'stack:n8n'} onClick={() => setTab('stack:n8n')} label="n8n Automation" />
                <SubNavBtn active={tab === 'stack:ollama'} onClick={() => setTab('stack:ollama')} label="Ollama AI" />
                <SubNavBtn active={tab === 'stack:qdrant'} onClick={() => setTab('stack:qdrant')} label="Qdrant Vector DB" />
                <SubNavBtn active={tab === 'stack:wordpress'} onClick={() => setTab('stack:wordpress')} label="WordPress + Redis" />
                <SubNavBtn active={tab === 'stack:custom'} onClick={() => setTab('stack:custom')} label="Custom Docker Apps" />
              </div>
            )}
          </div>

          <NavBtn active={tab === 'databases'} onClick={() => setTab('databases')} icon={<Database className="w-4 h-4" />} label="Databases" />
          <NavBtn active={tab === 'files'} onClick={() => setTab('files')} icon={<FolderOpen className="w-4 h-4" />} label="File Manager" />
          <NavBtn active={tab === 'ssl'} onClick={() => setTab('ssl')} icon={<Lock className="w-4 h-4" />} label="SSL Monitor" />
          <NavBtn active={tab === 'visitors'} onClick={() => setTab('visitors')} icon={<Eye className="w-4 h-4" />} label="Visitors (10d)" />
          <NavBtn active={tab === 'scanner'} onClick={() => setTab('scanner')} icon={<ScanSearch className="w-4 h-4" />} label="Vuln Scanner" />
          <NavBtn active={tab === 'backups'} onClick={() => setTab('backups')} icon={<HardDriveUpload className="w-4 h-4" />} label="Backups" />
          <NavBtn active={tab === 'events'} onClick={() => setTab('events')} icon={<Activity className="w-4 h-4" />} label="Events & n8n" />
          <NavBtn active={tab === 'users'} onClick={() => setTab('users')} icon={<Users className="w-4 h-4" />} label="Users" />
          <NavBtn active={tab === 'profile'} onClick={() => setTab('profile')} icon={<UserCircle className="w-4 h-4" />} label="My Profile" />

          {/* Expand/Collapse Settings */}
          <div>
            <button
              onClick={() => {
                setSettingsExpanded((v) => !v);
                if (!tab.startsWith('settings:')) setTab('settings:status');
              }}
              className={`w-full flex items-center justify-between px-3 py-2 rounded-lg text-sm font-medium transition ${
                tab.startsWith('settings:')
                  ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
                  : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
              }`}
            >
              <span className="flex items-center gap-2.5">
                <Settings className="w-4 h-4" />
                <span>Settings</span>
              </span>
              {settingsExpanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
            </button>
            {settingsExpanded && (
              <div className="mt-1 ml-4 pl-2 border-l border-slate-800 space-y-0.5">
                <SubNavBtn active={tab === 'settings:status'} onClick={() => setTab('settings:status')} label="Server Status" />
                <SubNavBtn active={tab === 'settings:firewall'} onClick={() => setTab('settings:firewall')} label="Firewall Rules" />
                <SubNavBtn active={tab === 'settings:banned'} onClick={() => setTab('settings:banned')} label="Banned IPs" />
                <SubNavBtn active={tab === 'settings:shield'} onClick={() => setTab('settings:shield')} label="Security Shield" />
              </div>
            )}
          </div>

          <NavBtn active={tab === 'terminal'} onClick={() => setTab('terminal')} icon={<Terminal className="w-4 h-4" />} label="Browser Terminal" />
          <NavBtn active={tab === 'help'} onClick={() => setTab('help')} icon={<BookOpen className="w-4 h-4" />} label="Help & Docs" />
        </aside>

        <main className="flex-1 p-6 max-w-6xl">
          {tab === 'sites' && <SitesView />}
          {tab === 'stacks' && <StacksView onSelectCategory={selectStackCategory} />}
          {tab.startsWith('stack:') && <StackDetailView category={tab.replace('stack:', '') as StackCategory} />}
          {tab === 'databases' && <DatabasesView />}
          {tab === 'files' && <FileManagerView />}
          {tab === 'ssl' && <SSLStatusView />}
          {tab === 'visitors' && <VisitorsView />}
          {tab === 'scanner' && <ScannerView />}
          {tab === 'backups' && <BackupsView />}
          {tab === 'events' && <EventsView />}
          {tab === 'users' && <UsersView />}
          {tab === 'profile' && <ProfileView />}
          {tab.startsWith('settings:') && <SettingsView subPage={tab.replace('settings:', '') as SettingsSubPage} />}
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

function SubNavBtn({ active, onClick, label }: { active: boolean; onClick: () => void; label: string }) {
  return (
    <button
      onClick={onClick}
      className={`w-full text-left px-2.5 py-1.5 rounded-md text-xs transition ${
        active ? 'bg-indigo-600/20 text-indigo-300 font-medium' : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/50'
      }`}
    >
      {label}
    </button>
  );
}
