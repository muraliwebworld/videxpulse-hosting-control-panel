import React, { useEffect, useState } from 'react';
import {
  Activity,
  BookOpen,
  Bot,
  ChevronDown,
  ChevronRight,
  Clock,
  Code2,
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
  UserPlus,
  Users,
} from 'lucide-react';
import { apiFetch } from './lib/api';
import { LoginView } from './components/LoginView';
import { SitesView } from './components/SitesView';
import { StacksView } from './components/StacksView';
import { StackDetailView, type StackCategory } from './components/StackDetailView';
import { NativeAppsView } from './components/NativeAppsView';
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
import { FTPView } from './components/FTPView';
import { VisitorsView } from './components/VisitorsView';
import { ScannerView } from './components/ScannerView';
import { CronView } from './components/CronView';
import { ResourcesView } from './components/ResourcesView';
import { WebServerSettingsView } from './components/WebServerSettingsView';
import { AICopilotDrawer } from './components/AICopilotDrawer';

interface SystemInfo {
  version?: string;
  os: { id: string; family: string; pretty_name: string };
  cpu_arch: string;
  services: Record<string, string>;
}

export interface DeployJob {
  name: string;
  template: string;
  status: 'deploying' | 'running' | 'failed';
  message: string;
  compose_path: string;
  started_at: string;
  finished_at?: string;
}

type TabKey =
  | 'sites'
  | 'stacks'
  | 'stack:custom'
  | 'stack:wordpress'
  | 'stack:n8n'
  | 'stack:ollama'
  | 'stack:qdrant'
  | 'native-apps'
  | 'databases'
  | 'files'
  | 'ftp'
  | 'ssl'
  | 'visitors'
  | 'scanner'
  | 'backups'
  | 'cron'
  | 'events'
  | 'users'
  | 'profile'
  | 'settings:status'
  | 'settings:webserver'
  | 'settings:resources'
  | 'settings:firewall'
  | 'settings:banned'
  | 'settings:shield'
  | 'terminal'
  | 'help';

const TAB_TO_PATH: Record<TabKey, string> = {
  sites: '/sites',
  stacks: '/stacks',
  'stack:custom': '/stacks/custom',
  'stack:wordpress': '/stacks/wordpress',
  'stack:n8n': '/stacks/n8n',
  'stack:ollama': '/stacks/ollama',
  'stack:qdrant': '/stacks/qdrant',
  'native-apps': '/apps/native',
  databases: '/databases',
  files: '/files',
  ftp: '/ftp',
  ssl: '/ssl',
  visitors: '/visitors',
  scanner: '/scanner',
  backups: '/backups',
  cron: '/cron',
  events: '/events',
  users: '/users',
  profile: '/profile',
  'settings:status': '/settings/status',
  'settings:webserver': '/settings/webserver',
  'settings:resources': '/settings/resources',
  'settings:firewall': '/settings/firewall',
  'settings:banned': '/settings/banned',
  'settings:shield': '/settings/shield',
  terminal: '/terminal',
  help: '/help',
};

const PATH_TO_TAB: Record<string, TabKey> = Object.fromEntries(
  Object.entries(TAB_TO_PATH).map(([k, v]) => [v, k as TabKey])
);

function tabFromPath(pathname: string): TabKey {
  const clean = pathname.replace(/\/+$/, '') || '/';
  if (clean === '/') return 'sites';
  if (clean === '/resources') return 'settings:resources';
  return PATH_TO_TAB[clean] || 'sites';
}

export function App() {
  const [token, setToken] = useState<string | null>(() => localStorage.getItem('vxpanel_token'));
  const [tab, setTab] = useState<TabKey>(() => tabFromPath(window.location.pathname));
  const [stacksExpanded, setStacksExpanded] = useState(true);
  const [settingsExpanded, setSettingsExpanded] = useState(() => window.location.pathname.startsWith('/settings'));
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [copilotOpen, setCopilotOpen] = useState(false);
  const [deployJobs, setDeployJobs] = useState<DeployJob[]>([]);
  const [dismissedJobKeys, setDismissedJobKeys] = useState<Record<string, boolean>>(() => {
    try {
      const saved = localStorage.getItem('vxpanel_dismissed_jobs');
      return saved ? JSON.parse(saved) : {};
    } catch {
      return {};
    }
  });

  const dismissJob = async (j: DeployJob) => {
    const key = `${j.name}:${j.started_at}:${j.status}`;
    setDismissedJobKeys((prev) => {
      const next = { ...prev, [key]: true };
      try {
        localStorage.setItem('vxpanel_dismissed_jobs', JSON.stringify(next));
      } catch {
        // ignore storage quota errors
      }
      return next;
    });
    try {
      await apiFetch('/api/v1/jobs/dismiss', {
        method: 'POST',
        body: JSON.stringify({ name: j.name }),
      });
    } catch {
      // ignore transient error
    }
  };

  const navigate = (nextTab: TabKey, query = '') => {
    setTab(nextTab);
    const targetPath = (TAB_TO_PATH[nextTab] || '/sites') + query;
    if (window.location.pathname + window.location.search !== targetPath) {
      window.history.pushState({ tab: nextTab }, '', targetPath);
    }
    if (nextTab.startsWith('stack:')) setStacksExpanded(true);
    if (nextTab.startsWith('settings:')) setSettingsExpanded(true);
  };

  useEffect(() => {
    const onPopState = () => {
      const next = tabFromPath(window.location.pathname);
      setTab(next);
      if (next.startsWith('stack:')) setStacksExpanded(true);
      if (next.startsWith('settings:')) setSettingsExpanded(true);
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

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

  const fetchJobs = async () => {
    if (!token) return;
    try {
      const res = await apiFetch('/api/v1/jobs');
      if (res.ok) {
        const data = await res.json();
        setDeployJobs(data.jobs || []);
      }
    } catch {
      // ignore transient error
    }
  };

  useEffect(() => {
    if (!token) return;
    fetchSystem();
    fetchJobs();
    const hasActive = deployJobs.some((j) => j.status === 'deploying');
    const sysTimer = setInterval(fetchSystem, 10000);
    const jobTimer = setInterval(fetchJobs, hasActive ? 2500 : 10000);
    return () => {
      clearInterval(sysTimer);
      clearInterval(jobTimer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, deployJobs.some((j) => j.status === 'deploying')]);

  if (!token) {
    return <LoginView onSuccess={(newToken) => setToken(newToken)} />;
  }

  const logout = async () => {
    try {
      await apiFetch('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore transient error
    }
    localStorage.removeItem('vxpanel_token');
    setToken(null);
  };

  const selectStackCategory = (cat: StackCategory) => {
    navigate(`stack:${cat}` as TabKey);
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
              {sysInfo
                ? `${sysInfo.os.pretty_name} • ${sysInfo.cpu_arch}${sysInfo.version ? ` • ${sysInfo.version}` : ''}`
                : 'Connecting to daemon...'}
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
            <span>VidexPulse AI-Pilot</span>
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

      {/* Global Async Stack Deployment Progress Bar (visible across all menus/pages) */}
      {deployJobs
        .filter((j) => !dismissedJobKeys[`${j.name}:${j.started_at}:${j.status}`])
        .map((j) => (
          <div
            key={`${j.name}:${j.started_at}`}
            className={`border-b px-6 py-2.5 text-xs ${
              j.status === 'deploying'
                ? 'bg-indigo-950/60 border-indigo-500/40 text-indigo-100'
                : j.status === 'running'
                  ? 'bg-emerald-950/60 border-emerald-500/40 text-emerald-200'
                  : 'bg-rose-950/60 border-rose-500/40 text-rose-200'
            }`}
          >
            <div className="max-w-7xl mx-auto flex flex-wrap items-center justify-between gap-3">
              <div className="flex items-center gap-2.5 font-medium">
                {j.status === 'deploying' && (
                  <RefreshCw className="w-3.5 h-3.5 animate-spin text-indigo-400 shrink-0" />
                )}
                <span>{j.message}</span>
                {j.status === 'deploying' && (
                  <span className="text-[11px] text-indigo-300">
                    (Running in background — safe to switch pages)
                  </span>
                )}
              </div>
              {j.status !== 'deploying' && (
                <button
                  type="button"
                  onClick={() => dismissJob(j)}
                  className="text-[11px] underline opacity-80 hover:opacity-100"
                >
                  Dismiss
                </button>
              )}
            </div>
            {j.status === 'deploying' && (
              <div className="max-w-7xl mx-auto mt-1.5 w-full h-1.5 rounded-full bg-slate-900 overflow-hidden">
                <div className="h-full bg-indigo-500 rounded-full animate-pulse w-2/3" />
              </div>
            )}
          </div>
        ))}

      <div className="flex flex-1">
        <aside className="w-60 border-r border-slate-800 bg-slate-900/40 p-3 space-y-1">
          <NavBtn active={tab === 'sites'} href={TAB_TO_PATH['sites']} onClick={() => navigate('sites')} icon={<Globe className="w-4 h-4" />} label="Websites & Proxy" />

          {/* Expand/Collapse AI & App Stacks (Reordered) */}
          <div>
            <a
              href={TAB_TO_PATH['stacks']}
              onClick={(e) => {
                if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
                  e.preventDefault();
                  navigate('stacks');
                  setStacksExpanded((v) => !v);
                }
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
            </a>
            {stacksExpanded && (
              <div className="mt-1 ml-4 pl-2 border-l border-slate-800 space-y-0.5">
                <SubNavBtn active={tab === 'stack:custom'} href={TAB_TO_PATH['stack:custom']} onClick={() => navigate('stack:custom')} label="Custom Docker Apps" />
                <SubNavBtn active={tab === 'stack:wordpress'} href={TAB_TO_PATH['stack:wordpress']} onClick={() => navigate('stack:wordpress')} label="WordPress + Redis" />
                <SubNavBtn active={tab === 'stack:n8n'} href={TAB_TO_PATH['stack:n8n']} onClick={() => navigate('stack:n8n')} label="n8n Automation" />
                <SubNavBtn active={tab === 'stack:ollama'} href={TAB_TO_PATH['stack:ollama']} onClick={() => navigate('stack:ollama')} label="Ollama Local AI" />
                <SubNavBtn active={tab === 'stack:qdrant'} href={TAB_TO_PATH['stack:qdrant']} onClick={() => navigate('stack:qdrant')} label="Qdrant Vector DB" />
              </div>
            )}
          </div>

          <NavBtn active={tab === 'native-apps'} href={TAB_TO_PATH['native-apps']} onClick={() => navigate('native-apps')} icon={<Code2 className="w-4 h-4" />} label="Native Apps (No Docker)" />
          <NavBtn active={tab === 'databases'} href={TAB_TO_PATH['databases']} onClick={() => navigate('databases')} icon={<Database className="w-4 h-4" />} label="Databases" />
          <NavBtn active={tab === 'files'} href={TAB_TO_PATH['files']} onClick={() => navigate('files')} icon={<FolderOpen className="w-4 h-4" />} label="File Manager" />
          <NavBtn active={tab === 'ftp'} href={TAB_TO_PATH['ftp']} onClick={() => navigate('ftp')} icon={<UserPlus className="w-4 h-4" />} label="FTP Users" />
          <NavBtn active={tab === 'ssl'} href={TAB_TO_PATH['ssl']} onClick={() => navigate('ssl')} icon={<Lock className="w-4 h-4" />} label="SSL Monitor" />
          <NavBtn active={tab === 'visitors'} href={TAB_TO_PATH['visitors']} onClick={() => navigate('visitors')} icon={<Eye className="w-4 h-4" />} label="Visitors (10d)" />
          <NavBtn active={tab === 'scanner'} href={TAB_TO_PATH['scanner']} onClick={() => navigate('scanner')} icon={<ScanSearch className="w-4 h-4" />} label="Vuln Scanner" />

          {/* Expand/Collapse System settings */}
          <div>
            <a
              href={TAB_TO_PATH['settings:status']}
              onClick={(e) => {
                if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
                  e.preventDefault();
                  setSettingsExpanded((v) => !v);
                  if (!tab.startsWith('settings:')) navigate('settings:status');
                }
              }}
              className={`w-full flex items-center justify-between px-3 py-2 rounded-lg text-sm font-medium transition ${
                tab.startsWith('settings:')
                  ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
                  : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
              }`}
            >
              <span className="flex items-center gap-2.5">
                <Settings className="w-4 h-4" />
                <span>System settings</span>
              </span>
              {settingsExpanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
            </a>
            {settingsExpanded && (
              <div className="mt-1 ml-4 pl-2 border-l border-slate-800 space-y-0.5">
                <SubNavBtn active={tab === 'settings:status'} href={TAB_TO_PATH['settings:status']} onClick={() => navigate('settings:status')} label="Server Status" />
                <SubNavBtn active={tab === 'settings:webserver'} href={TAB_TO_PATH['settings:webserver']} onClick={() => navigate('settings:webserver')} label="Web Server & PHP" />
                <SubNavBtn active={tab === 'settings:resources'} href={TAB_TO_PATH['settings:resources']} onClick={() => navigate('settings:resources')} label="System & Storage" />
                <SubNavBtn active={tab === 'settings:firewall'} href={TAB_TO_PATH['settings:firewall']} onClick={() => navigate('settings:firewall')} label="Firewall Rules" />
                <SubNavBtn active={tab === 'settings:banned'} href={TAB_TO_PATH['settings:banned']} onClick={() => navigate('settings:banned')} label="Banned IPs" />
                <SubNavBtn active={tab === 'settings:shield'} href={TAB_TO_PATH['settings:shield']} onClick={() => navigate('settings:shield')} label="Security Shield" />
              </div>
            )}
          </div>

          <NavBtn active={tab === 'backups'} href={TAB_TO_PATH['backups']} onClick={() => navigate('backups')} icon={<HardDriveUpload className="w-4 h-4" />} label="Backups" />
          <NavBtn active={tab === 'cron'} href={TAB_TO_PATH['cron']} onClick={() => navigate('cron')} icon={<Clock className="w-4 h-4" />} label="Cron Jobs" />
          <NavBtn active={tab === 'events'} href={TAB_TO_PATH['events']} onClick={() => navigate('events')} icon={<Activity className="w-4 h-4" />} label="Events & n8n" />
          <NavBtn active={tab === 'terminal'} href={TAB_TO_PATH['terminal']} onClick={() => navigate('terminal')} icon={<Terminal className="w-4 h-4" />} label="Browser Terminal" />
          <NavBtn active={tab === 'users'} href={TAB_TO_PATH['users']} onClick={() => navigate('users')} icon={<Users className="w-4 h-4" />} label="Users" />
          <NavBtn active={tab === 'profile'} href={TAB_TO_PATH['profile']} onClick={() => navigate('profile')} icon={<UserCircle className="w-4 h-4" />} label="My Profile" />
          <NavBtn active={tab === 'help'} href={TAB_TO_PATH['help']} onClick={() => navigate('help')} icon={<BookOpen className="w-4 h-4" />} label="Help & Docs" />
        </aside>

        <main className="flex-1 p-6 max-w-6xl min-w-0">
          {tab === 'sites' && <SitesView />}
          {tab === 'stacks' && <StacksView onSelectCategory={selectStackCategory} />}
          {tab.startsWith('stack:') && (
            <StackDetailView
              category={tab.replace('stack:', '') as StackCategory}
              onNavigate={(t, q) => navigate(t as TabKey, q)}
              onDeployStarted={fetchJobs}
              activeJobs={deployJobs}
            />
          )}
          {tab === 'native-apps' && <NativeAppsView onJobStarted={fetchJobs} />}
          {tab === 'databases' && (
            <DatabasesView
              onNavigate={(t) => navigate(t as TabKey)}
              onDeployStarted={fetchJobs}
            />
          )}
          {tab === 'files' && <FileManagerView />}
          {tab === 'ftp' && <FTPView onOpenFiles={(p) => navigate('files', `?path=${encodeURIComponent(p)}`)} />}
          {tab === 'ssl' && <SSLStatusView />}
          {tab === 'visitors' && <VisitorsView />}
          {tab === 'scanner' && <ScannerView onJobStarted={fetchJobs} />}
          {tab === 'backups' && <BackupsView />}
          {tab === 'cron' && <CronView onJobStarted={fetchJobs} />}
          {tab === 'events' && <EventsView />}
          {tab === 'users' && <UsersView />}
          {tab === 'profile' && <ProfileView />}
          {tab === 'settings:webserver' && <WebServerSettingsView />}
          {tab === 'settings:resources' && <ResourcesView onJobStarted={fetchJobs} />}
          {tab.startsWith('settings:') && tab !== 'settings:webserver' && tab !== 'settings:resources' && (
            <SettingsView subPage={tab.replace('settings:', '') as SettingsSubPage} />
          )}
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
  href,
  onClick,
  icon,
  label,
}: {
  active: boolean;
  href: string;
  onClick: () => void;
  icon: React.ReactNode;
  label: string;
}) {
  return (
    <a
      href={href}
      onClick={(e) => {
        if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
          e.preventDefault();
          onClick();
        }
      }}
      className={`w-full flex items-center gap-2.5 px-3 py-2 rounded-lg text-sm font-medium transition ${
        active
          ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
          : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
      }`}
    >
      {icon}
      <span>{label}</span>
    </a>
  );
}

function SubNavBtn({ active, href, onClick, label }: { active: boolean; href: string; onClick: () => void; label: string }) {
  return (
    <a
      href={href}
      onClick={(e) => {
        if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
          e.preventDefault();
          onClick();
        }
      }}
      className={`block w-full text-left px-2.5 py-1.5 rounded-md text-xs transition ${
        active ? 'bg-indigo-600/20 text-indigo-300 font-medium' : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/50'
      }`}
    >
      {label}
    </a>
  );
}
