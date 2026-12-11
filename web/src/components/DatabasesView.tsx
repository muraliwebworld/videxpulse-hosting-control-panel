import React, { useEffect, useState } from 'react';
import {
  Database,
  ExternalLink,
  Info,
  KeyRound,
  Link2,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

interface DBItem {
  container: string;
  database: string;
  db_user?: string;
  stack_name?: string;
}

export function DatabasesView({
  onNavigate,
  onDeployStarted,
}: {
  onNavigate?: (tab: string) => void;
  onDeployStarted?: () => void;
}) {
  const [databases, setDatabases] = useState<DBItem[]>([]);
  const [pmaRunning, setPmaRunning] = useState(false);
  const [pmaDomain, setPmaDomain] = useState('');
  const [container, setContainer] = useState('');
  const [newDB, setNewDB] = useState('');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const [infoKey, setInfoKey] = useState<string | null>(null);

  const loadDatabases = async () => {
    const res = await apiFetch('/api/v1/databases');
    if (res.ok) {
      const data = await res.json();
      setDatabases(data.databases || []);
      setPmaRunning(!!data.phpmyadmin_running);
      setPmaDomain(data.phpmyadmin_domain || '');
      if (!container && data.containers?.length > 0) {
        setContainer(data.containers[0]);
      }
    }
  };

  useEffect(() => {
    loadDatabases();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const createDB = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newDB.trim()) return;
    const res = await apiFetch('/api/v1/databases', {
      method: 'POST',
      body: JSON.stringify({ container, database: newDB.trim() }),
    });
    const data = await res.json();
    if (res.status === 202 || data.status === 'creating') {
      setMsg(`Creating database '${newDB}' in background...`);
      setNewDB('');
      onDeployStarted?.();
      setTimeout(() => {
        loadDatabases();
      }, 2500);
      return;
    }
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
        onDeployStarted?.();
        setMsg(
          'phpMyAdmin deployment started in background (127.0.0.1:8088). Map a domain (e.g. pma.yourdomain.com → 127.0.0.1:8088) in Websites & Proxy to open it directly over HTTPS.'
        );
        await loadDatabases();
      } else {
        setMsg(`Failed to start phpMyAdmin: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const editPassword = async (dbContainer: string, dbUser: string) => {
    const nextPass = window.prompt(
      `Enter new password for MariaDB user '${dbUser}' in '${dbContainer}' (min 6 chars):`
    );
    if (!nextPass) return;
    const res = await apiFetch('/api/v1/databases/password', {
      method: 'POST',
      body: JSON.stringify({
        container: dbContainer,
        username: dbUser,
        password: nextPass,
      }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Password updated for '${dbUser}' in ${dbContainer}.` : `Error: ${data.error}`);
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
            Manage databases, reset DB user passwords, inspect connection settings, and open phpMyAdmin on <code className="text-indigo-400">videxpulse_net</code>.
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          <button
            onClick={loadDatabases}
            className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh</span>
          </button>

          {pmaRunning && pmaDomain ? (
            <a
              href={`https://${pmaDomain}`}
              target="_blank"
              rel="noopener noreferrer"
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-xs font-medium text-white"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span>Open phpMyAdmin ({pmaDomain})</span>
            </a>
          ) : pmaRunning && onNavigate ? (
            <button
              type="button"
              onClick={() => onNavigate('sites')}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-amber-600/20 border border-amber-500/40 hover:bg-amber-600/30 text-xs font-medium text-amber-200"
            >
              <Link2 className="w-3.5 h-3.5" />
              <span>phpMyAdmin Running (:8088) — Map Domain</span>
            </button>
          ) : (
            <button
              onClick={launchPMA}
              disabled={busy}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-xs font-medium text-white disabled:opacity-50"
            >
              <Play className="w-3.5 h-3.5" />
              <span>{busy ? 'Deploying phpMyAdmin...' : 'Deploy phpMyAdmin'}</span>
            </button>
          )}
        </div>
      </div>

      {/* Progress Bar while deploying phpMyAdmin */}
      {busy && (
        <div className="bg-indigo-950/40 border border-indigo-500/40 rounded-xl p-4 space-y-2">
          <div className="flex items-center justify-between text-xs text-indigo-200 font-medium">
            <span className="flex items-center gap-2">
              <RotateCw className="w-4 h-4 animate-spin text-indigo-400" />
              <span>Pulling &amp; starting phpMyAdmin on 127.0.0.1:8088...</span>
            </span>
            <span className="text-[11px] text-indigo-400">Docker Compose</span>
          </div>
          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div className="h-full bg-indigo-500 rounded-full animate-pulse w-2/3" />
          </div>
        </div>
      )}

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

      {/* Database Cards */}
      <div className="space-y-3">
        {databases.length === 0 ? (
          <div className="bg-slate-900 border border-slate-800 rounded-xl p-8 text-center text-xs text-slate-500">
            No MariaDB containers running yet. Deploy WordPress + Redis to spin up a managed MariaDB instance.
          </div>
        ) : (
          databases.map((d) => {
            const key = `${d.container}:${d.database}`;
            const dbUser = d.db_user || 'root';
            const showInfo = infoKey === key;

            return (
              <div key={key} className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-3 text-xs">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <div className="flex flex-wrap items-center gap-2.5">
                    <Database className="w-4 h-4 text-indigo-400" />
                    <span className="font-mono text-sm font-semibold text-white">{d.database}</span>
                    <span className="px-2 py-0.5 rounded bg-slate-950 border border-slate-800 font-mono text-indigo-300">
                      {d.container}
                    </span>
                    {d.stack_name && (
                      <span className="px-2 py-0.5 rounded-full bg-slate-800 text-slate-300">
                        Stack: {d.stack_name}
                      </span>
                    )}
                    <span className="text-slate-400">
                      User: <code className="text-slate-200">{dbUser}</code>
                    </span>
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {pmaRunning && pmaDomain ? (
                      <a
                        href={`https://${pmaDomain}`}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-emerald-600/20 border border-emerald-500/30 text-emerald-300 hover:bg-emerald-600/30 font-medium"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        <span>phpMyAdmin</span>
                      </a>
                    ) : pmaRunning && onNavigate ? (
                      <button
                        type="button"
                        onClick={() => onNavigate('sites')}
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-amber-300"
                      >
                        <Link2 className="w-3.5 h-3.5" />
                        <span>Map phpMyAdmin Domain</span>
                      </button>
                    ) : (
                      <button
                        type="button"
                        onClick={launchPMA}
                        disabled={busy}
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-indigo-600/20 border border-indigo-500/30 text-indigo-300 hover:bg-indigo-600/30"
                      >
                        <Play className="w-3.5 h-3.5" />
                        <span>Install phpMyAdmin</span>
                      </button>
                    )}

                    <button
                      type="button"
                      onClick={() => editPassword(d.container, dbUser)}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200"
                    >
                      <KeyRound className="w-3.5 h-3.5" />
                      <span>Edit Password</span>
                    </button>

                    <button
                      type="button"
                      onClick={() => setInfoKey(showInfo ? null : key)}
                      className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200"
                    >
                      <Info className="w-3.5 h-3.5" />
                      <span>Connection Info</span>
                    </button>
                  </div>
                </div>

                {showInfo && (
                  <div className="bg-slate-950 border border-slate-800 rounded-lg p-3 grid grid-cols-1 sm:grid-cols-4 gap-3 text-[11px]">
                    <div>
                      <span className="text-slate-500 block">Host (Docker Network)</span>
                      <code className="text-indigo-300">{d.container} (or db)</code>
                    </div>
                    <div>
                      <span className="text-slate-500 block">Port</span>
                      <code className="text-slate-200">3306</code>
                    </div>
                    <div>
                      <span className="text-slate-500 block">Database</span>
                      <code className="text-slate-200">{d.database}</code>
                    </div>
                    <div>
                      <span className="text-slate-500 block">Username</span>
                      <code className="text-slate-200">{dbUser}</code>
                    </div>
                  </div>
                )}
              </div>
            );
          })
        )}
      </div>
    </div>
  );
}
