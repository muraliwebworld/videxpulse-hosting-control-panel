import React, { useEffect, useState } from 'react';
import { AlertTriangle, Cpu, HardDrive, RefreshCw, RotateCw, Sparkles, Trash2 } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface ContainerMem {
  name: string;
  usage: string;
  percent: string;
  cpu: string;
}

interface ProcessMem {
  pid: number;
  command: string;
  percent: number;
  rss_mb: number;
}

interface MemoryReport {
  total_mb: number;
  used_mb: number;
  swap_total_mb: number;
  swap_used_mb: number;
  containers: ContainerMem[];
  processes: ProcessMem[];
}

interface StackStorage {
  name: string;
  path: string;
  size_mb: number;
}

interface StorageReport {
  disk_total_gb: number;
  disk_used_gb: number;
  disk_free_gb: number;
  disk_percent: string;
  stacks: StackStorage[];
  docker_df: string;
}

export function ResourcesView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [mem, setMem] = useState<MemoryReport | null>(null);
  const [storage, setStorage] = useState<StorageReport | null>(null);
  const [clearLogs, setClearLogs] = useState(true);
  const [dockerPrune, setDockerPrune] = useState(true);
  const [pkgClean, setPkgClean] = useState(true);
  const [busy, setBusy] = useState(false);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState('');
  const [msg, setMsg] = useState('');

  const loadAll = async () => {
    setLoading(true);
    setError('');
    try {
      const [mRes, sRes] = await Promise.all([
        apiFetch('/api/v1/system/memory'),
        apiFetch('/api/v1/system/storage'),
      ]);
      if (!mRes.ok) {
        const d = await mRes.json().catch(() => ({}));
        setError(`Failed to load memory usage: ${d.error || mRes.statusText}`);
      } else {
        setMem(await mRes.json());
      }
      if (!sRes.ok) {
        const d = await sRes.json().catch(() => ({}));
        setError((prev) =>
          prev
            ? `${prev} • Storage error: ${d.error || sRes.statusText}`
            : `Failed to load storage statistics: ${d.error || sRes.statusText}`
        );
      } else {
        setStorage(await sRes.json());
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load system memory & storage statistics.');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadAll();
  }, []);

  const optimizeDisk = async () => {
    if (!window.confirm('Run disk optimization with the selected cleanup options?')) return;
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/system/optimize-disk', {
        method: 'POST',
        body: JSON.stringify({ clear_logs: clearLogs, docker_prune: dockerPrune, pkg_clean: pkgClean }),
      });
      if (res.ok) {
        onJobStarted?.();
        setMsg('Disk optimization started in background...');
        setTimeout(loadAll, 3000);
      }
    } finally {
      setBusy(false);
    }
  };

  const formatSize = (mb: number) => (mb >= 1024 ? `${(mb / 1024).toFixed(2)} GB` : `${mb.toFixed(1)} MB`);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <HardDrive className="w-5 h-5 text-indigo-400" />
            <span>Memory, Storage &amp; Disk Optimization</span>
          </h2>
          <p className="text-xs text-slate-400">
            Inspect per-stack and per-process RAM usage, stack storage statistics, and reclaim disk space by clearing logs &amp; unused caches.
          </p>
        </div>
        <button
          onClick={loadAll}
          disabled={loading}
          className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-xs text-white"
        >
          <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          <span>{loading ? 'Loading...' : 'Refresh'}</span>
        </button>
      </div>

      {loading && (
        <div className="bg-indigo-950/40 border border-indigo-500/40 rounded-xl p-4 space-y-2">
          <div className="flex items-center justify-between text-xs text-indigo-200 font-medium">
            <span className="flex items-center gap-2">
              <RotateCw className="w-4 h-4 animate-spin text-indigo-400" />
              <span>Scanning host memory, container stats, and stack storage...</span>
            </span>
            <span className="text-[11px] text-indigo-400">Please wait</span>
          </div>
          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div className="h-full bg-indigo-500 rounded-full animate-pulse w-2/3" />
          </div>
        </div>
      )}

      {error && (
        <div className="bg-rose-950/40 border border-rose-500/40 rounded-xl p-4 flex items-center gap-2.5 text-xs text-rose-200">
          <AlertTriangle className="w-4 h-4 text-rose-400 shrink-0" />
          <span>{error}</span>
        </div>
      )}

      {/* Disk Optimization Card */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3">
          <div>
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Sparkles className="w-4 h-4 text-amber-400" />
              <span>Disk Optimization &amp; Log Cleanup</span>
            </h3>
            <p className="text-xs text-slate-400">
              Safely free disk space without touching active stack databases or volumes.
            </p>
          </div>
          <button
            type="button"
            disabled={busy || (!clearLogs && !dockerPrune && !pkgClean)}
            onClick={optimizeDisk}
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-rose-600 hover:bg-rose-500 disabled:opacity-50 text-xs font-medium text-white"
          >
            <Trash2 className="w-3.5 h-3.5" />
            <span>{busy ? 'Optimizing...' : 'Run Disk Optimization'}</span>
          </button>
        </div>

        <div className="grid grid-cols-1 md:grid-cols-3 gap-3 text-xs">
          <label className="flex items-center gap-2.5 p-3 rounded-lg bg-slate-950 border border-slate-800 cursor-pointer">
            <input type="checkbox" checked={clearLogs} onChange={(e) => setClearLogs(e.target.checked)} className="accent-indigo-500" />
            <span className="text-slate-200">Clear All Logs (Nginx, Caddy, Docker, Journal)</span>
          </label>
          <label className="flex items-center gap-2.5 p-3 rounded-lg bg-slate-950 border border-slate-800 cursor-pointer">
            <input type="checkbox" checked={dockerPrune} onChange={(e) => setDockerPrune(e.target.checked)} className="accent-indigo-500" />
            <span className="text-slate-200">Prune Unused Docker Images &amp; Build Cache</span>
          </label>
          <label className="flex items-center gap-2.5 p-3 rounded-lg bg-slate-950 border border-slate-800 cursor-pointer">
            <input type="checkbox" checked={pkgClean} onChange={(e) => setPkgClean(e.target.checked)} className="accent-indigo-500" />
            <span className="text-slate-200">Clean OS Package Cache (apt / dnf)</span>
          </label>
        </div>
        {msg && <p className="text-xs text-indigo-300">{msg}</p>}
      </div>

      {/* Memory Breakdown */}
      <div className="grid grid-cols-1 lg:grid-cols-2 gap-6">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
          <div className="flex items-center justify-between">
            <h3 className="text-sm font-semibold text-white flex items-center gap-2">
              <Cpu className="w-4 h-4 text-emerald-400" />
              <span>Docker Stack / Container Memory</span>
            </h3>
            {mem && (
              <span className="text-xs text-slate-400">
                RAM: {mem.used_mb.toFixed(0)} / {mem.total_mb.toFixed(0)} MB • Swap: {mem.swap_used_mb.toFixed(0)} / {mem.swap_total_mb.toFixed(0)} MB
              </span>
            )}
          </div>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-slate-800 text-slate-400 text-[11px]">
                  <th className="py-2">Container</th>
                  <th className="py-2">Memory Usage</th>
                  <th className="py-2">Mem %</th>
                  <th className="py-2">CPU %</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/60">
                {!mem?.containers?.length ? (
                  <tr>
                    <td colSpan={4} className="py-4 text-slate-500">No running containers.</td>
                  </tr>
                ) : (
                  mem.containers.map((c) => (
                    <tr key={c.name}>
                      <td className="py-2 font-mono text-white">{c.name}</td>
                      <td className="py-2 text-indigo-300">{c.usage}</td>
                      <td className="py-2 text-slate-300">{c.percent}</td>
                      <td className="py-2 text-slate-400">{c.cpu}</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>

        <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
          <h3 className="text-sm font-semibold text-white">Top Host Processes by Memory</h3>
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead>
                <tr className="border-b border-slate-800 text-slate-400 text-[11px]">
                  <th className="py-2">PID</th>
                  <th className="py-2">Process</th>
                  <th className="py-2">RAM (MB)</th>
                  <th className="py-2">%</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/60">
                {!mem?.processes?.length ? (
                  <tr>
                    <td colSpan={4} className="py-4 text-slate-500">Loading processes...</td>
                  </tr>
                ) : (
                  mem.processes.map((p) => (
                    <tr key={p.pid}>
                      <td className="py-2 font-mono text-slate-400">{p.pid}</td>
                      <td className="py-2 font-mono text-white">{p.command}</td>
                      <td className="py-2 text-indigo-300">{p.rss_mb.toFixed(1)} MB</td>
                      <td className="py-2 text-slate-300">{p.percent.toFixed(1)}%</td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Storage Statistics */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h3 className="text-sm font-semibold text-white">Storage Statistics by Stack &amp; Directory</h3>
          {storage && (
            <span className="text-xs text-slate-300">
              Disk Used: <strong>{storage.disk_used_gb.toFixed(1)} GB</strong> / {storage.disk_total_gb.toFixed(1)} GB ({storage.disk_percent}) • Free: {storage.disk_free_gb.toFixed(1)} GB
            </span>
          )}
        </div>
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-slate-800 text-slate-400 text-[11px]">
                <th className="py-2">Stack / Directory</th>
                <th className="py-2">Path</th>
                <th className="py-2 text-right">Storage Used</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/60">
              {!storage?.stacks?.length ? (
                <tr>
                  <td colSpan={3} className="py-4 text-slate-500">No stack directories found.</td>
                </tr>
              ) : (
                storage.stacks.map((s) => (
                  <tr key={s.path}>
                    <td className="py-2 font-medium text-white">{s.name}</td>
                    <td className="py-2 font-mono text-slate-400">{s.path}</td>
                    <td className="py-2 text-right font-mono text-indigo-300">{formatSize(s.size_mb)}</td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
        {storage?.docker_df && (
          <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 text-[11px] font-mono text-slate-300 overflow-x-auto">
            {storage.docker_df}
          </pre>
        )}
      </div>
    </div>
  );
}
