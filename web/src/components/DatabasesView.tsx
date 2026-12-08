import React, { useEffect, useState } from 'react';
import { Database, ExternalLink, Play, Plus, RefreshCw } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface DBItem {
  container: string;
  database: string;
}

export function DatabasesView() {
  const [databases, setDatabases] = useState<DBItem[]>([]);
  const [pmaRunning, setPmaRunning] = useState(false);
  const [container, setContainer] = useState('');
  const [newDB, setNewDB] = useState('');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);

  const loadDatabases = async () => {
    const res = await apiFetch('/api/v1/databases');
    if (res.ok) {
      const data = await res.json();
      setDatabases(data.databases || []);
      setPmaRunning(!!data.phpmyadmin_running);
      if (!container && data.containers?.length > 0) {
        setContainer(data.containers[0]);
      }
    }
  };

  useEffect(() => {
    loadDatabases();
  }, []);

  const createDB = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newDB.trim()) return;
    const res = await apiFetch('/api/v1/databases', {
      method: 'POST',
      body: JSON.stringify({ container, database: newDB.trim() }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Database '${newDB}' created.` : `Error: ${data.error}`);
    if (res.ok) {
      setNewDB('');
      await loadDatabases();
    }
  };

  const launchPMA = async () => {
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({ name: 'phpmyadmin', template: 'phpmyadmin' }),
      });
      const data = await res.json();
      if (res.ok) {
        setPmaRunning(true);
        setMsg('phpMyAdmin deployed on 127.0.0.1:8088. Route a domain (e.g. pma.yourdomain.com -> 127.0.0.1:8088) in Websites & Proxy to access it over HTTPS.');
      } else {
        setMsg(`Failed to start phpMyAdmin: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <Database className="w-5 h-5 text-indigo-400" />
            <span>MariaDB Databases &amp; phpMyAdmin</span>
          </h2>
          <p className="text-xs text-slate-400">
            Inspect MariaDB/MySQL databases across running stacks and launch phpMyAdmin on <code className="text-indigo-400">videxpulse_net</code>.
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            onClick={loadDatabases}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh</span>
          </button>
          <button
            onClick={launchPMA}
            disabled={busy}
            className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
          >
            {pmaRunning ? <ExternalLink className="w-3.5 h-3.5" /> : <Play className="w-3.5 h-3.5" />}
            <span>{busy ? 'Starting...' : pmaRunning ? 'phpMyAdmin Running (:8088)' : 'Deploy phpMyAdmin'}</span>
          </button>
        </div>
      </div>

      <form onSubmit={createDB} className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap gap-3 items-end text-xs">
        <div>
          <label className="block text-slate-400 mb-1">MariaDB Container</label>
          <input
            type="text"
            value={container}
            onChange={(e) => setContainer(e.target.value)}
            placeholder="wordpress-db-1"
            className="px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div className="flex-1 min-w-[200px]">
          <label className="block text-slate-400 mb-1">New Database Name</label>
          <input
            type="text"
            required
            value={newDB}
            onChange={(e) => setNewDB(e.target.value)}
            placeholder="my_app_db"
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <button className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
          <Plus className="w-3.5 h-3.5" />
          <span>Create Database</span>
        </button>
      </form>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-3 px-4">MariaDB Container</th>
              <th className="py-3 px-4">Database Name</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {databases.length === 0 ? (
              <tr>
                <td colSpan={2} className="py-6 text-center text-slate-500">
                  No MariaDB/MySQL databases discovered yet.
                </td>
              </tr>
            ) : (
              databases.map((d, idx) => (
                <tr key={idx} className="hover:bg-slate-800/40">
                  <td className="py-3 px-4 font-mono text-slate-300">{d.container}</td>
                  <td className="py-3 px-4 font-mono text-white">{d.database}</td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>
    </div>
  );
}
