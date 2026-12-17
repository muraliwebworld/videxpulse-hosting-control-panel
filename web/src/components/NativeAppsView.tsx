import React, { useEffect, useState } from 'react';
import { Code2, Download, FileText, Play, RefreshCw, RotateCw, Square, Trash2, X } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface NativeApp {
  id: number;
  name: string;
  runtime: string;
  runtime_version?: string;
  root_dir: string;
  port: number;
  start_cmd: string;
  status: string;
}

interface RuntimeInfo {
  language: 'php' | 'nodejs';
  version: string;
  latest_patch: string;
  installed_version?: string;
  upgrade_available?: boolean;
  installed: boolean;
  active: boolean;
}

export function NativeAppsView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [apps, setApps] = useState<NativeApp[]>([]);
  const [runtimes, setRuntimes] = useState<RuntimeInfo[]>([]);
  const [name, setName] = useState('');
  const [runtime, setRuntime] = useState<'nodejs' | 'php' | 'joomla' | 'static'>('nodejs');
  const [runtimeVersion, setRuntimeVersion] = useState('');
  const [port, setPort] = useState(3100);
  const [repoUrl, setRepoUrl] = useState('');
  const [startCmd, setStartCmd] = useState('');
  const [installDeps, setInstallDeps] = useState(true);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState('');
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logText, setLogText] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<string | null>(null);
  const [deleting, setDeleting] = useState(false);

  const loadApps = async () => {
    const [aRes, rRes] = await Promise.all([
      apiFetch('/api/v1/native-apps'),
      apiFetch('/api/v1/native-apps/runtimes'),
    ]);
    if (aRes.ok) {
      const data = await aRes.json();
      setApps(data.apps || []);
    }
    if (rRes.ok) {
      const rData = await rRes.json();
      setRuntimes(rData.runtimes || []);
    }
  };

  useEffect(() => {
    loadApps();
  }, []);

  const installRuntime = async (language: string, version: string) => {
    setMsg('');
    const res = await apiFetch('/api/v1/native-apps/runtimes/install', {
      method: 'POST',
      body: JSON.stringify({ language, version }),
    });
    if (res.ok) {
      onJobStarted?.();
      setMsg(`Installing ${language.toUpperCase()} ${version} in background...`);
      setTimeout(loadApps, 5000);
    }
  };

  const uninstallRuntime = async (language: string, version: string) => {
    if (!window.confirm(`Uninstall ${language.toUpperCase()} ${version} from this server?`)) return;
    setMsg('');
    const res = await apiFetch('/api/v1/native-apps/runtimes/uninstall', {
      method: 'POST',
      body: JSON.stringify({ language, version }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      onJobStarted?.();
      setMsg(`Uninstalling ${language.toUpperCase()} ${version} in background...`);
      setTimeout(loadApps, 4000);
    } else {
      setMsg(`Error: ${data.error || res.statusText}`);
    }
  };

  const handleDeploy = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/native-apps', {
        method: 'POST',
        body: JSON.stringify({
          name,
          runtime,
          runtime_version: runtimeVersion,
          port: Number(port),
          repo_url: repoUrl,
          start_cmd: startCmd,
          install_deps: installDeps,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        setMsg(`Deployed '${data.app.name}' (${data.app.runtime}) on 127.0.0.1:${data.app.port}. Route a domain to it in Websites & Proxy.`);
        setName('');
        setRepoUrl('');
        setStartCmd('');
        await loadApps();
      } else {
        setMsg(`Error: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const control = async (appName: string, action: string) => {
    const res = await apiFetch(`/api/v1/native-apps/${encodeURIComponent(appName)}/${action}`, { method: 'POST' });
    if (res.ok) {
      setMsg(`App '${appName}' ${action} executed.`);
      await loadApps();
    }
  };

  const changeAppRuntime = async (appName: string, runtimeVersion: string) => {
    setMsg('');
    const res = await apiFetch(`/api/v1/native-apps/${encodeURIComponent(appName)}/runtime`, {
      method: 'POST',
      body: JSON.stringify({ runtime_version: runtimeVersion }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setMsg(`Updated '${appName}' runtime to ${runtimeVersion || 'System Default'} and restarted service.`);
      await loadApps();
    } else {
      setMsg(`Error: ${data.error || res.statusText}`);
    }
  };

  const confirmDeleteApp = async () => {
    if (!deleteTarget) return;
    setDeleting(true);
    try {
      const res = await apiFetch(`/api/v1/native-apps/${encodeURIComponent(deleteTarget)}`, { method: 'DELETE' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setMsg(`Deleted native app '${deleteTarget}' and its systemd service & files.`);
        setDeleteTarget(null);
        await loadApps();
      } else {
        setMsg(`Error: ${data.error || 'Failed to delete native app'}`);
        setDeleteTarget(null);
      }
    } finally {
      setDeleting(false);
    }
  };

  const openLogs = async (appName: string) => {
    setLogTarget(appName);
    setLogText('Loading logs...');
    const res = await apiFetch(`/api/v1/native-apps/${encodeURIComponent(appName)}/logs?lines=120`);
    const data = await res.json();
    setLogText(res.ok ? data.logs || '(no logs yet)' : `Error: ${data.error}`);
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <Code2 className="w-5 h-5 text-indigo-400" />
          <span>Native Web Apps (No Docker)</span>
        </h2>
        <p className="text-xs text-slate-400">
          Deploy Node.js, PHP, Joomla, or Static websites directly on the host OS under <code className="text-indigo-400">/var/www/&lt;name&gt;</code> managed by systemd.
        </p>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 className="text-sm font-semibold text-white">Runtime Versions (PHP 8.3–Latest &amp; Node.js up to Latest)</h3>
            <p className="text-[11px] text-slate-400">
              Install multiple PHP and Node.js versions directly on the host for Native Apps.
            </p>
          </div>
          <button
            type="button"
            onClick={loadApps}
            className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
          >
            <RefreshCw className="w-3 h-3" />
            <span>Refresh</span>
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 text-xs">
          {(['php', 'nodejs'] as const).map((lang) => (
            <div key={lang} className="bg-slate-950 border border-slate-800 rounded-lg p-3 space-y-2">
              <div className="font-semibold text-slate-200 uppercase">
                {lang === 'php' ? 'PHP Versions' : 'Node.js Versions'}
              </div>
              <div className="flex flex-wrap gap-2">
                {runtimes
                  .filter((r) => r.language === lang)
                  .map((r) => (
                    <div
                      key={`${r.language}-${r.version}`}
                      className={`flex items-center gap-2 px-2.5 py-1.5 rounded-lg border ${
                        r.installed
                          ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
                          : 'bg-slate-900 border-slate-800 text-slate-300'
                      }`}
                    >
                      <span className="font-mono font-medium">
                        {lang === 'php'
                          ? `PHP ${r.installed && r.installed_version ? r.installed_version : r.latest_patch || r.version}`
                          : `v${r.installed && r.installed_version ? r.installed_version : r.latest_patch || r.version}`}
                      </span>
                      {r.installed ? (
                        <>
                          <span className="text-[10px] text-emerald-400">
                            {r.active ? 'Active' : 'Installed'}
                          </span>
                          {r.upgrade_available && (
                            <button
                              type="button"
                              onClick={() => installRuntime(r.language, r.version)}
                              className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-amber-500/20 hover:bg-amber-500/40 border border-amber-500/40 text-amber-300 text-[10px]"
                              title={`Upgrade ${r.language.toUpperCase()} ${r.installed_version} to latest ${r.latest_patch}`}
                            >
                              <Download className="w-2.5 h-2.5" />
                              <span>Upgrade → {r.latest_patch}</span>
                            </button>
                          )}
                          <button
                            type="button"
                            onClick={() => uninstallRuntime(r.language, r.version)}
                            className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-rose-600/20 hover:bg-rose-600/40 text-rose-300 text-[10px]"
                            title={`Uninstall ${r.language} ${r.version}`}
                          >
                            <Trash2 className="w-2.5 h-2.5" />
                            <span>Uninstall</span>
                          </button>
                        </>
                      ) : (
                        <button
                          type="button"
                          onClick={() => installRuntime(r.language, r.version)}
                          className="inline-flex items-center gap-1 px-1.5 py-0.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white text-[10px]"
                        >
                          <Download className="w-2.5 h-2.5" />
                          <span>Install</span>
                        </button>
                      )}
                    </div>
                  ))}
              </div>
            </div>
          ))}
        </div>
      </div>

      <form onSubmit={handleDeploy} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <div>
            <label className="block text-slate-400 mb-1">App Name</label>
            <input
              type="text"
              required
              placeholder="my-joomla-site"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Runtime / CMS</label>
            <select
              value={runtime}
              onChange={(e) => {
                setRuntime(e.target.value as 'nodejs' | 'php' | 'joomla' | 'static');
                setRuntimeVersion('');
              }}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            >
              <option value="nodejs">Node.js (systemd)</option>
              <option value="joomla">Joomla 5 (PHP + Auto-Download)</option>
              <option value="php">PHP App (Laravel / Custom PHP)</option>
              <option value="static">Static HTML / SPA</option>
            </select>
          </div>
          {runtime !== 'static' && (
            <div>
              <label className="block text-slate-400 mb-1">Version (optional)</label>
              <select
                value={runtimeVersion}
                onChange={(e) => setRuntimeVersion(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
              >
                <option value="">System Default</option>
                {runtimes
                  .filter((r) => r.installed && r.language === (runtime === 'nodejs' ? 'nodejs' : 'php'))
                  .map((r) => (
                    <option key={r.version} value={r.version}>
                      {r.language === 'php' ? `PHP ${r.latest_patch}` : `Node v${r.latest_patch}`}
                    </option>
                  ))}
              </select>
            </div>
          )}
          <div>
            <label className="block text-slate-400 mb-1">Localhost Port (127.0.0.1)</label>
            <input
              type="number"
              required
              value={port}
              onChange={(e) => setPort(Number(e.target.value))}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Git Repo URL (optional)</label>
            <input
              type="text"
              placeholder="https://github.com/..."
              value={repoUrl}
              onChange={(e) => setRepoUrl(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-3 items-center">
          <div>
            <label className="block text-slate-400 mb-1">Start Command Override (optional)</label>
            <input
              type="text"
              placeholder="e.g. npm start or node dist/index.js"
              value={startCmd}
              onChange={(e) => setStartCmd(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <label className="flex items-center gap-2 text-slate-300 pt-4 cursor-pointer">
            <input type="checkbox" checked={installDeps} onChange={(e) => setInstallDeps(e.target.checked)} />
            <span>Auto-install runtime packages (Node.js / PHP) if missing</span>
          </label>
        </div>

        <button
          type="submit"
          disabled={busy}
          className="flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium disabled:opacity-50"
        >
          <Play className="w-3.5 h-3.5" />
          <span>{busy ? 'Deploying Native App...' : 'Deploy Native App'}</span>
        </button>
      </form>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 text-xs font-semibold text-slate-300">
          Deployed Native Apps
        </div>
        <div className="divide-y divide-slate-800/70 text-xs">
          {apps.length === 0 ? (
            <div className="p-6 text-center text-slate-500">No native apps deployed yet.</div>
          ) : (
            apps.map((a) => (
              <div key={a.id} className="px-4 py-3 flex flex-wrap items-center justify-between gap-3">
                <div className="flex items-center gap-3">
                  <span className="font-mono text-white font-medium">{a.name}</span>
                  <span className="px-2 py-0.5 rounded-full bg-slate-800 text-indigo-300 uppercase text-[10px]">
                    {a.runtime}
                  </span>
                  {a.runtime !== 'static' && (
                    <select
                      value={a.runtime_version || ''}
                      onChange={(e) => changeAppRuntime(a.name, e.target.value)}
                      title="Select compatible runtime version for this website"
                      className="px-2 py-0.5 rounded bg-slate-950 border border-slate-700 text-slate-200 text-[11px]"
                    >
                      <option value="">System Default</option>
                      {runtimes
                        .filter((r) => r.installed && r.language === (a.runtime === 'nodejs' ? 'nodejs' : 'php'))
                        .map((r) => (
                          <option key={r.version} value={r.version}>
                            {r.language === 'php' ? `PHP ${r.latest_patch}` : `Node v${r.latest_patch}`}
                          </option>
                        ))}
                    </select>
                  )}
                  <span className="font-mono text-slate-400">127.0.0.1:{a.port}</span>
                  <span className="text-slate-500 font-mono">{a.root_dir}</span>
                  <span
                    className={`px-2 py-0.5 rounded-full ${
                      a.status === 'running' ? 'bg-emerald-500/10 text-emerald-400' : 'bg-slate-800 text-slate-300'
                    }`}
                  >
                    {a.status}
                  </span>
                </div>
                <div className="flex items-center gap-2">
                  <button
                    onClick={() => openLogs(a.name)}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                  >
                    <FileText className="w-3 h-3" />
                    <span>Logs</span>
                  </button>
                  <button
                    onClick={() => control(a.name, 'start')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-emerald-600/30 text-slate-200"
                  >
                    <Play className="w-3 h-3" />
                    <span>Start</span>
                  </button>
                  <button
                    onClick={() => control(a.name, 'restart')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                  >
                    <RotateCw className="w-3 h-3" />
                    <span>Restart</span>
                  </button>
                  <button
                    onClick={() => control(a.name, 'stop')}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-rose-600/30 text-slate-200"
                  >
                    <Square className="w-3 h-3" />
                    <span>Stop</span>
                  </button>
                  <button
                    onClick={() => setDeleteTarget(a.name)}
                    className="flex items-center gap-1 px-2.5 py-1 rounded bg-rose-950/60 hover:bg-rose-900/60 border border-rose-500/30 text-rose-300"
                  >
                    <Trash2 className="w-3 h-3" />
                    <span>Delete</span>
                  </button>
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {deleteTarget && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold text-sm">
              <span className="flex items-center gap-2">
                <Trash2 className="w-4 h-4 text-rose-400" />
                <span>Delete Native App — {deleteTarget}</span>
              </span>
              <button onClick={() => setDeleteTarget(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <p className="text-slate-300 leading-relaxed">
              This will stop and remove the <code className="text-indigo-300">videxpulse-app-{deleteTarget}.service</code> systemd unit, clear its logs, and permanently delete <code className="text-rose-300">/var/www/{deleteTarget}</code>.
            </p>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setDeleteTarget(null)}
                className="px-3 py-1.5 rounded bg-slate-800 text-slate-200"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={deleting}
                onClick={confirmDeleteApp}
                className="px-4 py-1.5 rounded bg-rose-600 hover:bg-rose-500 disabled:opacity-50 text-white font-medium"
              >
                {deleting ? 'Deleting...' : 'Delete App & Files'}
              </button>
            </div>
          </div>
        </div>
      )}

      {logTarget && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl flex flex-col max-h-[80vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">App Logs: {logTarget}</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={async () => {
                    if (!window.confirm(`Permanently clear logs for '${logTarget}'?`)) return;
                    const res = await apiFetch(`/api/v1/native-apps/${encodeURIComponent(logTarget)}/logs`, { method: 'DELETE' });
                    if (res.ok) setLogText('(logs cleared)');
                  }}
                  className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-rose-600/20 hover:bg-rose-600/40 text-rose-300 text-xs"
                >
                  <Trash2 className="w-3 h-3" />
                  <span>Clear Log</span>
                </button>
                <button onClick={() => setLogTarget(null)} className="text-slate-400 hover:text-white">
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {logText}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
