import React, { useEffect, useState } from 'react';
import { Clock, Play, Plus, Power, PowerOff, RefreshCw, Trash2 } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface CronJob {
  id: number;
  name: string;
  schedule: string;
  command: string;
  run_as: string;
  enabled: boolean;
  last_run_at: string;
  last_status: string;
  last_output: string;
}

const PRESETS = [
  { label: 'Every 5 minutes', value: '*/5 * * * *' },
  { label: 'Hourly', value: '0 * * * *' },
  { label: 'Daily at 02:00', value: '0 2 * * *' },
  { label: 'Weekly (Sunday 03:00)', value: '0 3 * * 0' },
];

export function CronView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [jobs, setJobs] = useState<CronJob[]>([]);
  const [name, setName] = useState('');
  const [schedule, setSchedule] = useState('0 2 * * *');
  const [command, setCommand] = useState('');
  const [runAs, setRunAs] = useState('root');
  const [msg, setMsg] = useState('');
  const [outputModal, setOutputModal] = useState<CronJob | null>(null);

  const loadJobs = async () => {
    const res = await apiFetch('/api/v1/cron');
    if (res.ok) {
      const data = await res.json();
      setJobs(data.jobs || []);
    }
  };

  useEffect(() => {
    loadJobs();
  }, []);

  const createJob = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg('');
    const res = await apiFetch('/api/v1/cron', {
      method: 'POST',
      body: JSON.stringify({ name, schedule, command, run_as: runAs }),
    });
    const data = await res.json();
    if (res.ok) {
      setName('');
      setCommand('');
      setMsg(`Cron job '${data.job?.name}' added and synced to /etc/cron.d/vxpanel-managed.`);
      await loadJobs();
    } else {
      setMsg(`Error: ${data.error}`);
    }
  };

  const toggleJob = async (j: CronJob) => {
    const res = await apiFetch(`/api/v1/cron/${j.id}`, {
      method: 'PUT',
      body: JSON.stringify({
        name: j.name,
        schedule: j.schedule,
        command: j.command,
        run_as: j.run_as,
        enabled: !j.enabled,
      }),
    });
    if (res.ok) await loadJobs();
  };

  const runNow = async (j: CronJob) => {
    setMsg('');
    const res = await apiFetch(`/api/v1/cron/${j.id}/run`, { method: 'POST' });
    if (res.ok) {
      onJobStarted?.();
      setMsg(`Triggered '${j.name}' in background.`);
      setTimeout(loadJobs, 2500);
    }
  };

  const deleteJob = async (id: number, jobName: string) => {
    if (!window.confirm(`Delete cron job '${jobName}'?`)) return;
    const res = await apiFetch(`/api/v1/cron/${id}`, { method: 'DELETE' });
    if (res.ok) await loadJobs();
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <Clock className="w-5 h-5 text-indigo-400" />
            <span>Scheduled Cron Jobs</span>
          </h2>
          <p className="text-xs text-slate-400">
            Manage recurring server tasks synced automatically to <code className="text-indigo-300">/etc/cron.d/vxpanel-managed</code>.
          </p>
        </div>
        <button
          onClick={loadJobs}
          className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          <span>Refresh</span>
        </button>
      </div>

      <form onSubmit={createJob} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <div>
            <label className="block text-slate-400 mb-1">Job Name</label>
            <input
              type="text"
              required
              placeholder="wp-cron-sync"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Preset Schedule</label>
            <select
              onChange={(e) => e.target.value && setSchedule(e.target.value)}
              defaultValue=""
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            >
              <option value="">Choose preset...</option>
              {PRESETS.map((p) => (
                <option key={p.value} value={p.value}>
                  {p.label} ({p.value})
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Cron Expression (5 fields)</label>
            <input
              type="text"
              required
              value={schedule}
              onChange={(e) => setSchedule(e.target.value)}
              placeholder="0 2 * * *"
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Run As User</label>
            <input
              type="text"
              value={runAs}
              onChange={(e) => setRunAs(e.target.value)}
              placeholder="root"
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
            />
          </div>
        </div>
        <div className="flex flex-wrap gap-3 items-end">
          <div className="flex-1 min-w-[260px]">
            <label className="block text-slate-400 mb-1">Shell Command</label>
            <input
              type="text"
              required
              placeholder="curl -fsS https://example.com/wp-cron.php > /dev/null"
              value={command}
              onChange={(e) => setCommand(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
            />
          </div>
          <button className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
            <Plus className="w-3.5 h-3.5" />
            <span>Add Cron Job</span>
          </button>
        </div>
      </form>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="space-y-2.5">
        {jobs.length === 0 ? (
          <div className="bg-slate-900 border border-slate-800 rounded-xl p-8 text-center text-xs text-slate-500">
            No scheduled cron jobs configured yet.
          </div>
        ) : (
          jobs.map((j) => (
            <div key={j.id} className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-3 text-xs">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <span className="font-semibold text-white">{j.name}</span>
                  <code className="px-2 py-0.5 rounded bg-slate-950 border border-slate-800 text-indigo-300">{j.schedule}</code>
                  <span className="text-slate-500">user: {j.run_as}</span>
                  <span className={`px-2 py-0.5 rounded-full text-[10px] ${j.enabled ? 'bg-emerald-500/10 text-emerald-400' : 'bg-slate-800 text-slate-400'}`}>
                    {j.enabled ? 'enabled' : 'disabled'}
                  </span>
                  {j.last_status && (
                    <span className={`px-2 py-0.5 rounded-full text-[10px] ${j.last_status === 'success' ? 'bg-emerald-500/10 text-emerald-300' : 'bg-rose-500/10 text-rose-300'}`}>
                      last: {j.last_status}
                    </span>
                  )}
                </div>
                <div className="font-mono text-[11px] text-slate-400">{j.command}</div>
              </div>
              <div className="flex items-center gap-1.5">
                <button
                  type="button"
                  onClick={() => runNow(j)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded bg-slate-800 hover:bg-indigo-600/30 text-slate-200"
                >
                  <Play className="w-3 h-3" />
                  <span>Run Now</span>
                </button>
                <button
                  type="button"
                  onClick={() => toggleJob(j)}
                  className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                >
                  {j.enabled ? <PowerOff className="w-3 h-3 text-amber-400" /> : <Power className="w-3 h-3 text-emerald-400" />}
                  <span>{j.enabled ? 'Disable' : 'Enable'}</span>
                </button>
                {j.last_output && (
                  <button
                    type="button"
                    onClick={() => setOutputModal(j)}
                    className="px-2.5 py-1.5 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300"
                  >
                    Output
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => deleteJob(j.id, j.name)}
                  className="p-1.5 rounded bg-slate-800 hover:bg-rose-600/40 text-rose-300"
                  title="Delete cron job"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                </button>
              </div>
            </div>
          ))
        )}
      </div>

      {outputModal && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-3xl max-h-[80vh] flex flex-col">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between text-xs text-white font-semibold">
              <span>{outputModal.name} — Last Output ({outputModal.last_run_at})</span>
              <button type="button" onClick={() => setOutputModal(null)} className="text-slate-400 hover:text-white">
                Close
              </button>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {outputModal.last_output || '(no output)'}
            </pre>
          </div>
        </div>
      )}
    </div>
  );
}
