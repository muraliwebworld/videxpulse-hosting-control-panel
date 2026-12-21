import React, { useEffect, useState } from 'react';
import {
  Activity,
  ArrowUpCircle,
  Ban,
  Bell,
  BookOpen,
  Bot,
  ChevronDown,
  ChevronRight,
  Clock,
  Code2,
  Database,
  Download,
  Eye,
  Flame,
  FolderOpen,
  Globe,
  HardDrive,
  HardDriveUpload,
  Layers,
  LifeBuoy,
  Lock,
  LogOut,
  Mail,
  MessageSquare,
  Palette,
  Power,
  RefreshCw,
  RotateCw,
  ScanSearch,
  Server,
  ServerCog,
  Settings,
  ShieldCheck,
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
import { ServerPowerView } from './components/ServerPowerView';
import { SelfUpgradeView } from './components/SelfUpgradeView';
import { UtilitiesSettingsView } from './components/UtilitiesSettingsView';
import { CustomBrandView, type BrandConfig } from './components/CustomBrandView';
import { WAFView } from './components/WAFView';
import { MailView } from './components/MailView';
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
  | 'mail'
  | 'ssl'
  | 'visitors'
  | 'scanner'
  | 'backups'
  | 'cron'
  | 'events'
  | 'users'
  | 'profile'
  | 'settings'
  | 'settings:status'
  | 'settings:webserver'
  | 'settings:resources'
  | 'settings:restart'
  | 'settings:stop'
  | 'settings:upgrade'
  | 'settings:brand'
  | 'settings:firewall'
  | 'settings:banned'
  | 'settings:shield'
  | 'settings:waf'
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
  mail: '/mail',
  ssl: '/ssl',
  visitors: '/visitors',
  scanner: '/scanner',
  backups: '/backups',
  cron: '/cron',
  events: '/events',
  users: '/users',
  profile: '/profile',
  settings: '/settings',
  'settings:status': '/settings/status',
  'settings:webserver': '/settings/webserver',
  'settings:resources': '/settings/resources',
  'settings:restart': '/settings/restart',
  'settings:stop': '/settings/stop',
  'settings:upgrade': '/settings/upgrade',
  'settings:brand': '/settings/brand',
  'settings:firewall': '/settings/firewall',
  'settings:banned': '/settings/banned',
  'settings:shield': '/settings/shield',
  'settings:waf': '/settings/waf',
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
  const [token, setToken] = useState<string | null>(null);
  const [authChecked, setAuthChecked] = useState(false);
  const [tab, setTab] = useState<TabKey>(() => tabFromPath(window.location.pathname));
  const [stacksExpanded, setStacksExpanded] = useState(true);
  const [settingsExpanded, setSettingsExpanded] = useState(() => {
    const p = window.location.pathname;
    return p.startsWith('/settings') || ['/scanner', '/ssl', '/cron', '/events', '/backups'].includes(p);
  });
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [copilotOpen, setCopilotOpen] = useState(false);
  const [brand, setBrand] = useState<BrandConfig | null>(null);
  const [brandBust, setBrandBust] = useState(Date.now());
  const [notifOpen, setNotifOpen] = useState(false);
  const [updateInfo, setUpdateInfo] = useState<{
    current_version: string;
    latest_version: string;
    update_available: boolean;
    error?: string;
  } | null>(null);
  const [upgrading, setUpgrading] = useState(false);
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

  const checkForUpdates = async () => {
    if (!token) return;
    try {
      const res = await apiFetch('/api/v1/system/update-check');
      if (res.ok) setUpdateInfo(await res.json());
    } catch {
      // ignore transient error
    }
  };

  const triggerUpgrade = async () => {
    if (
      !window.confirm(
        `Upgrade VidexPulse Control Panel from ${updateInfo?.current_version} to ${updateInfo?.latest_version}? The panel will restart briefly (~3s).`
      )
    ) {
      return;
    }
    setUpgrading(true);
    setNotifOpen(false);
    try {
      const res = await apiFetch('/api/v1/system/upgrade', { method: 'POST' });
      if (res.ok) {
        await fetchJobs();
      }
    } finally {
      setUpgrading(false);
    }
  };

  const fetchBrand = async () => {
    try {
      const res = await fetch('/api/v1/brand');
      if (res.ok) {
        const data: BrandConfig = await res.json();
        setBrand(data);
        setBrandBust(Date.now());
        document.title = data.enabled && data.title ? data.title : 'VidexPulse — Web Hosting Control Panel';
        if (data.enabled && data.has_favicon) {
          let link = document.querySelector("link[rel='icon']") as HTMLLinkElement | null;
          if (!link) {
            link = document.createElement('link');
            link.rel = 'icon';
            document.head.appendChild(link);
          }
          link.href = `/api/v1/brand/favicon?t=${Date.now()}`;
        }
      }
    } catch {
      // ignore transient error
    }
  };

  useEffect(() => {
    fetchBrand();
  }, []);

  useEffect(() => {
    if (!token) return;
    fetchSystem();
    fetchJobs();
    checkForUpdates();
    const hasActive = deployJobs.some((j) => j.status === 'deploying');
    const sysTimer = setInterval(fetchSystem, 10000);
    const jobTimer = setInterval(fetchJobs, hasActive ? 2500 : 10000);
    return () => {
      clearInterval(sysTimer);
      clearInterval(jobTimer);
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [token, deployJobs.some((j) => j.status === 'deploying')]);

  useEffect(() => {
    localStorage.removeItem('vxpanel_token');
    localStorage.removeItem('vxpanel_openrouter_key');
    fetch('/api/v1/auth/me', { credentials: 'same-origin' })
      .then((r) => {
        if (r.ok) {
          setToken('cookie-session');
        } else {
          setToken(null);
        }
      })
      .catch(() => setToken(null))
      .finally(() => setAuthChecked(true));

    const onUnauth = () => setToken(null);
    window.addEventListener('vxpanel:unauthorized', onUnauth);
    return () => window.removeEventListener('vxpanel:unauthorized', onUnauth);
  }, []);

  if (!authChecked) {
    return (
      <div className="min-h-screen bg-slate-950 flex items-center justify-center text-slate-400 text-xs">
        Verifying session...
      </div>
    );
  }

  if (!token) {
    return <LoginView onSuccess={() => setToken('cookie-session')} brand={brand} />;
  }

  const logout = async () => {
    try {
      await apiFetch('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore transient error
    }
    setToken(null);
  };

  const selectStackCategory = (cat: StackCategory) => {
    navigate(`stack:${cat}` as TabKey);
  };

  return (
    <div className="min-h-screen flex flex-col">
      <header className="border-b border-slate-800 bg-slate-900/80 backdrop-blur px-6 py-3 flex items-center justify-between">
        <div className="flex items-center gap-3">
          {brand?.enabled && brand.has_logo ? (
            <img
              src={`/api/v1/brand/logo?t=${brandBust}`}
              alt={brand.title || 'Logo'}
              className="h-9 w-auto max-w-[160px] object-contain"
            />
          ) : (
            <div className="h-9 w-9 rounded-lg bg-indigo-600 flex items-center justify-center font-bold text-white">
              VP
            </div>
          )}
          <div>
            <h1 className="font-semibold text-base tracking-tight text-white">
              {brand?.enabled && brand.title ? (
                brand.title
              ) : (
                <>
                  VidexPulse <span className="text-xs font-normal text-slate-400">Control Panel</span>
                </>
              )}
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

        <div className="flex items-center gap-2 relative">
          <button
            type="button"
            onClick={() => {
              setNotifOpen((v) => !v);
              checkForUpdates();
            }}
            title="Notifications & Updates"
            className="relative p-2 text-slate-300 hover:text-white rounded-lg hover:bg-slate-800 border border-slate-800"
          >
            <Bell className="w-4 h-4" />
            {updateInfo?.update_available && (
              <span className="absolute -top-1 -right-1 px-1.5 py-0.2 rounded-full bg-amber-500 text-slate-950 text-[9px] font-bold uppercase leading-tight shadow">
                New
              </span>
            )}
          </button>

          {notifOpen && (
            <div className="absolute right-0 top-11 w-80 bg-slate-900 border border-slate-700 rounded-xl shadow-2xl p-4 z-50 space-y-3 text-xs">
              <div className="flex items-center justify-between border-b border-slate-800 pb-2">
                <span className="font-semibold text-white">Notifications</span>
                <button
                  type="button"
                  onClick={checkForUpdates}
                  className="text-[11px] text-indigo-400 hover:underline"
                >
                  Check Now
                </button>
              </div>
              {updateInfo?.update_available ? (
                <div className="bg-amber-500/10 border border-amber-500/30 rounded-lg p-3 space-y-2.5">
                  <div className="flex items-center justify-between">
                    <span className="font-semibold text-amber-300 flex items-center gap-1.5">
                      <ArrowUpCircle className="w-4 h-4" />
                      <span>Upgrade Available</span>
                    </span>
                    <span className="px-1.5 py-0.5 rounded bg-amber-500 text-slate-950 text-[10px] font-bold">
                      NEW
                    </span>
                  </div>
                  <p className="text-slate-300 text-[11px]">
                    Latest version <code className="text-amber-300">{updateInfo.latest_version}</code> is ready on videxpulse.com (Current: <code className="text-slate-200">{updateInfo.current_version}</code>).
                  </p>
                  <button
                    type="button"
                    disabled={upgrading}
                    onClick={triggerUpgrade}
                    className="w-full flex items-center justify-center gap-1.5 px-3 py-1.5 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold disabled:opacity-50"
                  >
                    <ArrowUpCircle className="w-3.5 h-3.5" />
                    <span>{upgrading ? 'Upgrading...' : `Upgrade to ${updateInfo.latest_version}`}</span>
                  </button>
                </div>
              ) : (
                <div className="text-slate-400 py-2">
                  You are running the latest version ({updateInfo?.current_version || sysInfo?.version || 'v1.0.5'}).
                </div>
              )}
            </div>
          )}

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
          <NavBtn active={tab === 'mail'} href={TAB_TO_PATH['mail']} onClick={() => navigate('mail')} icon={<Mail className="w-4 h-4" />} label="Email & Webmail" />

          {/* Expand/Collapse Utilities & Settings */}
          <div>
            <a
              href={TAB_TO_PATH['settings']}
              onClick={(e) => {
                if (!e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
                  e.preventDefault();
                  navigate('settings');
                  setSettingsExpanded((v) => !v);
                }
              }}
              className={`w-full flex items-center justify-between px-3 py-2 rounded-lg text-sm font-medium transition ${
                tab === 'settings' || tab.startsWith('settings:') || ['scanner', 'ssl', 'cron', 'events', 'backups'].includes(tab)
                  ? 'bg-indigo-600/15 text-indigo-300 border border-indigo-500/30'
                  : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/60'
              }`}
            >
              <span className="flex items-center gap-2.5">
                <Settings className="w-4 h-4" />
                <span>Utilities &amp; Settings</span>
              </span>
              {settingsExpanded ? <ChevronDown className="w-3.5 h-3.5" /> : <ChevronRight className="w-3.5 h-3.5" />}
            </a>
            {settingsExpanded && (
              <div className="mt-1.5 ml-3 pl-2.5 border-l border-slate-800 space-y-3">
                {/* 1.a Server settings */}
                <div className="space-y-0.5">
                  <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                    Server settings
                  </div>
                  <SubNavBtn active={tab === 'settings:status'} href={TAB_TO_PATH['settings:status']} onClick={() => navigate('settings:status')} icon={<Server className="w-3.5 h-3.5 text-indigo-400" />} label="Server Status" />
                  <SubNavBtn active={tab === 'settings:resources'} href={TAB_TO_PATH['settings:resources']} onClick={() => navigate('settings:resources')} icon={<HardDrive className="w-3.5 h-3.5 text-sky-400" />} label="System & Storage" />
                  <SubNavBtn active={tab === 'settings:restart'} href={TAB_TO_PATH['settings:restart']} onClick={() => navigate('settings:restart')} icon={<RotateCw className="w-3.5 h-3.5 text-amber-400" />} label="Restart Server" />
                  <SubNavBtn active={tab === 'settings:stop'} href={TAB_TO_PATH['settings:stop']} onClick={() => navigate('settings:stop')} icon={<Power className="w-3.5 h-3.5 text-rose-400" />} label="Stop Server" />
                </div>

                {/* 1.b Security */}
                <div className="space-y-0.5">
                  <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                    Security
                  </div>
                  <SubNavBtn active={tab === 'settings:firewall'} href={TAB_TO_PATH['settings:firewall']} onClick={() => navigate('settings:firewall')} icon={<Flame className="w-3.5 h-3.5 text-orange-400" />} label="Firewall Rules" />
                  <SubNavBtn active={tab === 'settings:banned'} href={TAB_TO_PATH['settings:banned']} onClick={() => navigate('settings:banned')} icon={<Ban className="w-3.5 h-3.5 text-rose-400" />} label="Banned IPs" />
                  <SubNavBtn active={tab === 'settings:shield'} href={TAB_TO_PATH['settings:shield']} onClick={() => navigate('settings:shield')} icon={<ShieldCheck className="w-3.5 h-3.5 text-emerald-400" />} label="Security Shield" />
                  <SubNavBtn active={tab === 'settings:waf'} href={TAB_TO_PATH['settings:waf']} onClick={() => navigate('settings:waf')} icon={<ShieldCheck className="w-3.5 h-3.5 text-indigo-400" />} label="Web Firewall (WAF)" />
                  <SubNavBtn active={tab === 'scanner'} href={TAB_TO_PATH['scanner']} onClick={() => navigate('scanner')} icon={<ScanSearch className="w-3.5 h-3.5 text-indigo-400" />} label="Vuln Scanner" />
                </div>

                {/* 1.c Utilities */}
                <div className="space-y-0.5">
                  <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                    Utilities
                  </div>
                  <SubNavBtn active={tab === 'settings:webserver'} href={TAB_TO_PATH['settings:webserver']} onClick={() => navigate('settings:webserver')} icon={<ServerCog className="w-3.5 h-3.5 text-indigo-400" />} label="Web Server & PHP" />
                  <SubNavBtn active={tab === 'ssl'} href={TAB_TO_PATH['ssl']} onClick={() => navigate('ssl')} icon={<Lock className="w-3.5 h-3.5 text-emerald-400" />} label="SSL Monitor" />
                  <SubNavBtn active={tab === 'cron'} href={TAB_TO_PATH['cron']} onClick={() => navigate('cron')} icon={<Clock className="w-3.5 h-3.5 text-sky-400" />} label="Cron Jobs" />
                  <SubNavBtn active={tab === 'events'} href={TAB_TO_PATH['events']} onClick={() => navigate('events')} icon={<Activity className="w-3.5 h-3.5 text-amber-400" />} label="Events & n8n" />
                  <SubNavBtn active={tab === 'backups'} href={TAB_TO_PATH['backups']} onClick={() => navigate('backups')} icon={<HardDriveUpload className="w-3.5 h-3.5 text-indigo-400" />} label="Backups" />
                  <SubNavBtn
                    active={tab === 'settings:upgrade'}
                    href={TAB_TO_PATH['settings:upgrade']}
                    onClick={() => navigate('settings:upgrade')}
                    icon={<ArrowUpCircle className="w-3.5 h-3.5 text-amber-400" />}
                    label="Self Upgrade Notification"
                    badge={updateInfo?.update_available ? 'NEW' : undefined}
                  />
                </div>

                {/* 1.d Custom Brand */}
                <div className="space-y-0.5">
                  <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                    Custom Brand
                  </div>
                  <SubNavBtn active={tab === 'settings:brand'} href={TAB_TO_PATH['settings:brand']} onClick={() => navigate('settings:brand')} icon={<Palette className="w-3.5 h-3.5 text-indigo-400" />} label="Custom Brand" />
                </div>

                {/* 1.e Help and Support */}
                <div className="space-y-0.5">
                  <div className="px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wider text-slate-500">
                    Help and Support
                  </div>
                  <SubNavBtn active={false} href="https://www.videxpulse.com/community" external icon={<MessageSquare className="w-3.5 h-3.5 text-sky-400" />} label="Forum" />
                  <SubNavBtn active={false} href="https://www.videxpulse.com/support" external icon={<LifeBuoy className="w-3.5 h-3.5 text-emerald-400" />} label="Support" />
                  <SubNavBtn active={false} href="https://www.videxpulse.com/products/control-panel/docs" external icon={<BookOpen className="w-3.5 h-3.5 text-indigo-400" />} label="Documentation" />
                  <SubNavBtn active={false} href="https://www.videxpulse.com/products/control-panel" external icon={<Download className="w-3.5 h-3.5 text-amber-400" />} label="Installation instructions" />
                </div>
              </div>
            )}
          </div>

          <NavBtn active={tab === 'visitors'} href={TAB_TO_PATH['visitors']} onClick={() => navigate('visitors')} icon={<Eye className="w-4 h-4" />} label="Visitors (10d)" />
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
          {tab === 'ftp' && <FTPView onOpenFiles={(p) => navigate('files', `?path=${encodeURIComponent(p)}`)} onDeployStarted={fetchJobs} />}
          {tab === 'mail' && <MailView onJobStarted={fetchJobs} />}
          {tab === 'ssl' && <SSLStatusView />}
          {tab === 'visitors' && <VisitorsView />}
          {tab === 'scanner' && <ScannerView onJobStarted={fetchJobs} />}
          {tab === 'backups' && <BackupsView />}
          {tab === 'cron' && <CronView onJobStarted={fetchJobs} />}
          {tab === 'events' && <EventsView />}
          {tab === 'users' && <UsersView />}
          {tab === 'profile' && <ProfileView />}
          {tab === 'settings' && (
            <UtilitiesSettingsView
              onNavigate={(t) => navigate(t as TabKey)}
              updateAvailable={updateInfo?.update_available}
            />
          )}
          {tab === 'settings:brand' && <CustomBrandView onBrandUpdated={fetchBrand} />}
          {tab === 'settings:waf' && <WAFView onJobStarted={fetchJobs} />}
          {tab === 'settings:webserver' && <WebServerSettingsView />}
          {tab === 'settings:resources' && <ResourcesView onJobStarted={fetchJobs} />}
          {tab === 'settings:restart' && <ServerPowerView mode="restart" />}
          {tab === 'settings:stop' && <ServerPowerView mode="stop" />}
          {tab === 'settings:upgrade' && (
            <SelfUpgradeView
              updateInfo={updateInfo}
              upgrading={upgrading}
              onCheck={checkForUpdates}
              onUpgrade={triggerUpgrade}
            />
          )}
          {tab.startsWith('settings:') &&
            !['settings:webserver', 'settings:resources', 'settings:restart', 'settings:stop', 'settings:upgrade', 'settings:brand', 'settings:waf'].includes(tab) && (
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

function SubNavBtn({
  active,
  href,
  onClick,
  icon,
  label,
  badge,
  external,
}: {
  active: boolean;
  href: string;
  onClick?: () => void;
  icon?: React.ReactNode;
  label: string;
  badge?: string;
  external?: boolean;
}) {
  return (
    <a
      href={href}
      target={external ? '_blank' : undefined}
      rel={external ? 'noopener noreferrer' : undefined}
      onClick={(e) => {
        if (!external && onClick && !e.metaKey && !e.ctrlKey && !e.shiftKey && !e.altKey && e.button === 0) {
          e.preventDefault();
          onClick();
        }
      }}
      className={`flex items-center justify-between gap-2 w-full text-left px-2.5 py-1.5 rounded-md text-xs transition ${
        active ? 'bg-indigo-600/20 text-indigo-300 font-medium' : 'text-slate-400 hover:text-slate-200 hover:bg-slate-800/50'
      }`}
    >
      <span className="flex items-center gap-2 min-w-0">
        {icon && <span className="shrink-0">{icon}</span>}
        <span className="truncate">{label}</span>
      </span>
      {badge && (
        <span className="px-1.5 py-0.5 rounded bg-amber-500 text-slate-950 text-[9px] font-bold shrink-0">
          {badge}
        </span>
      )}
    </a>
  );
}
