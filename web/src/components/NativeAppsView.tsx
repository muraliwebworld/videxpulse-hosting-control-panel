import React, { useEffect, useState } from 'react';
import { Code2, FileText, Play, RotateCw, Square, X } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface NativeApp {
  id: number;
  name: string;
  runtime: string;
  root_dir: string;
  port: number;
  start_cmd: string;
  status: string;
}

export function NativeAppsView() {
  const [apps, setApps] = useState<NativeApp[]>([]);
  const [name, setName] = useState('');
  const [runtime, setRuntime] = useState<'nodejs' | 'php' | 'joomla' | 'static'>('nodejs');
  const [port, setPort] = useState(3100);
  const [repoUrl, setRepoUrl] = useState('');
  const [startCmd, setStartCmd] = useState('');
  const [installDeps, setInstallDeps] = useState(true);
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState('');
  const [logTarget, setLogTarget] = useState<string | null>(null);
  const [logText, setLogText] = useState('');

  const loadApps = async () => {
    const res = await apiFetch('/api/v1/native-apps');
    if (res.ok) {
      const data = await res.json();
      setApps(data.apps || []);
    }
  };

  useEffect(() => {
    loadApps();
  }, []);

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
              onChange={(e) => setRuntime(e.target.value as 'nodejs' | 'php' | 'joomla' | 'static')}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            >
              <option value="nodejs">Node.js (systemd)</option>
              <option value="joomla">Joomla 5 (PHP + Auto-Download)</option>
              <option value="php">PHP App (Laravel / Custom PHP)</option>
              <option value="static">Static HTML / SPA</option>
            </select>
          </div>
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
                </div>
              </div>
            ))
          )}
        </div>
      </div>

      {logTarget && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl flex flex-col max-h-[80vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">App Logs: {logTarget}</span>
              <button onClick={() => setLogTarget(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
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
