import React, { useEffect, useState } from 'react';
import {
  ChevronDown,
  ChevronRight,
  Copy,
  Database,
  ExternalLink,
  FileText,
  Info,
  KeyRound,
  Play,
  Plus,
  RefreshCw,
  RotateCw,
  Square,
  Terminal,
  Trash2,
  X,
} from 'lucide-react';
import { apiFetch } from '../lib/api';
import { validatePasswordInput } from '../lib/validate';

interface DBItem {
  container: string;
  database: string;
  db_user?: string;
  stack_name?: string;
}

export function DatabasesView({
  onDeployStarted,
}: {
  onNavigate?: (tab: string) => void;
  onDeployStarted?: () => void;
}) {
  const [databases, setDatabases] = useState<DBItem[]>([]);
  const [containers, setContainers] = useState<string[]>([]);
  const [pmaRunning, setPmaRunning] = useState(false);
  const [container, setContainer] = useState('');
  const [newDB, setNewDB] = useState('');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const [infoKey, setInfoKey] = useState<string | null>(null);
  const [pmaLogsOpen, setPmaLogsOpen] = useState(false);
  const [pmaLogs, setPmaLogs] = useState('');
  const [pmaLogsLoading, setPmaLogsLoading] = useState(false);
  const [pwModal, setPwModal] = useState<{ container: string; user: string } | null>(null);
  const [pwInput, setPwInput] = useState('');
  const [pwError, setPwError] = useState('');
  const [cliTipOpen, setCliTipOpen] = useState(false);
  const [copiedCmd, setCopiedCmd] = useState<string | null>(null);

  const copyCmd = (key: string, text: string) => {
    navigator.clipboard?.writeText(text);
    setCopiedCmd(key);
    setTimeout(() => setCopiedCmd(null), 1500);
  };

  const pmaLimitCmd = `STACK_DIR="/var/lib/vxpanel/stacks/phpmyadmin"
sudo sed -i 's/UPLOAD_LIMIT: "[^"]*"/UPLOAD_LIMIT: "32M"/' "\${STACK_DIR}/docker-compose.yml"
if [ -f "\${STACK_DIR}/uploads.ini" ]; then
  sudo sed -i -E 's/^upload_max_filesize.*/upload_max_filesize = 32M/; s/^post_max_size.*/post_max_size = 48M/' "\${STACK_DIR}/uploads.ini"
fi
cd "\${STACK_DIR}" && sudo docker compose up -d --force-recreate
sudo docker exec vxpanel_phpmyadmin php -r 'echo "upload_max_filesize=".ini_get("upload_max_filesize")." post_max_size=".ini_get("post_max_size")."\\n";'`;

  const cliImportCmd = `# Plain .sql backup
sudo docker exec -i <DB_CONTAINER> mariadb -u<DB_USER> -p'<DB_PASS>' <DB_NAME> < /path/to/backup.sql

# Gzipped .sql.gz backup
gunzip -c /path/to/backup.sql.gz | sudo docker exec -i <DB_CONTAINER> mariadb -u<DB_USER> -p'<DB_PASS>' <DB_NAME>`;
  const [pwBusy, setPwBusy] = useState(false);

  const loadDatabases = async () => {
    const res = await apiFetch('/api/v1/databases');
    if (res.ok) {
      const data = await res.json();
      const list: string[] = data.containers || [];
      setDatabases(data.databases || []);
      setContainers(list);
      setPmaRunning(!!data.phpmyadmin_running);
      if (list.length > 0 && (!container || !list.includes(container))) {
        setContainer(list[0]);
      } else if (list.length === 0) {
        setContainer('');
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

  const deployMariaDB = async () => {
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/stacks/deploy', {
        method: 'POST',
        body: JSON.stringify({ name: 'mariadb', template: 'mariadb' }),
      });
      const data = await res.json();
      if (res.status === 202 || res.ok) {
        setMsg('Deploying standalone MariaDB Server (127.0.0.1:3306) in background...');
        onDeployStarted?.();
        setTimeout(() => void loadDatabases(), 5000);
        setTimeout(() => void loadDatabases(), 12000);
      } else {
        setMsg(`Error: ${data.error}`);
      }
    } finally {
      setBusy(false);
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
          'phpMyAdmin deployment started in background (6 MB SQL/ZIP import limit, built-in SSO on this panel domain at /pma/).'
        );
        await loadDatabases();
      } else {
        setMsg(`Failed to start phpMyAdmin: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const openPMASession = async (targetContainer: string, targetDB = '') => {
    setMsg('');
    if (!targetContainer) {
      setMsg('No running MariaDB container selected for phpMyAdmin.');
      return;
    }
    const res = await apiFetch('/api/v1/databases/pma-session', {
      method: 'POST',
      body: JSON.stringify({ container: targetContainer, database: targetDB }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok && data.token && data.sso_url) {
      // Exchange one-time SSO token via POST so it never appears in URLs, history, or proxy logs (V9-25)
      const form = document.createElement('form');
      form.method = 'POST';
      form.action = data.sso_url;
      form.target = '_blank';
      form.rel = 'noopener noreferrer';
      const input = document.createElement('input');
      input.type = 'hidden';
      input.name = 'token';
      input.value = data.token;
      form.appendChild(input);
      document.body.appendChild(form);
      form.submit();
      form.remove();
    } else {
      setMsg(`Failed to open phpMyAdmin session: ${data.error || res.statusText}`);
    }
  };

  const stopPMA = async () => {
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/stacks/phpmyadmin/stop', { method: 'POST' });
      const data = await res.json();
      if (res.ok) {
        onDeployStarted?.();
        setMsg('Stopping phpMyAdmin container in background...');
        setTimeout(() => {
          loadDatabases();
        }, 2500);
      } else {
        setMsg(`Failed to stop phpMyAdmin: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const openPMALogs = async () => {
    setPmaLogsOpen(true);
    setPmaLogsLoading(true);
    setPmaLogs('Loading phpMyAdmin container logs...');
    try {
      const res = await apiFetch('/api/v1/stacks/phpmyadmin/logs?tail=150');
      const data = await res.json();
      setPmaLogs(res.ok ? data.logs || '(no logs yet)' : `Error: ${data.error}`);
    } catch (err) {
      setPmaLogs(err instanceof Error ? err.message : 'Failed to load logs');
    } finally {
      setPmaLogsLoading(false);
    }
  };

  const clearPMALogs = async () => {
    if (!window.confirm('Permanently clear phpMyAdmin container logs?')) return;
    const res = await apiFetch('/api/v1/stacks/phpmyadmin/logs', { method: 'DELETE' });
    if (res.ok) setPmaLogs('(logs cleared)');
  };

  const deleteDB = async (dbContainer: string, dbName: string, stackName?: string) => {
    if (stackName) {
      setMsg(
        `Database '${dbName}' belongs to stack '${stackName}'. To remove it, delete the '${stackName}' stack in AI & App Stacks.`
      );
      return;
    }
    if (!window.confirm(`Delete standalone database '${dbName}' from '${dbContainer}'? All data in it will be permanently lost.`)) {
      return;
    }
    setMsg('');
    const res = await apiFetch('/api/v1/databases', {
      method: 'DELETE',
      body: JSON.stringify({ container: dbContainer, database: dbName }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Database '${dbName}' deleted.` : `Error: ${data.error}`);
    if (res.ok) {
      await loadDatabases();
    }
  };

  const editPassword = (dbContainer: string, dbUser: string) => {
    setPwModal({ container: dbContainer, user: dbUser });
    setPwInput('');
    setPwError('');
  };

  const submitPasswordUpdate = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pwModal) return;
    const err = validatePasswordInput(pwInput, 6, false);
    if (err) {
      setPwError(err);
      return;
    }
    setPwBusy(true);
    setPwError('');
    try {
      const res = await apiFetch('/api/v1/databases/password', {
        method: 'POST',
        body: JSON.stringify({
          container: pwModal.container,
          username: pwModal.user,
          password: pwInput,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        if (data.synced_stack) {
          onDeployStarted?.();
          setMsg(
            `Password updated for '${pwModal.user}' — WordPress stack '${data.synced_stack}' is syncing docker-compose.yml and restarting automatically.`
          );
        } else {
          setMsg(`Password updated for '${pwModal.user}' in ${pwModal.container}.`);
        }
        setPwModal(null);
        setPwInput('');
      } else {
        setPwError(data.error || 'Failed to update password.');
      }
    } finally {
      setPwBusy(false);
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

          {containers.length === 0 && (
            <button
              onClick={deployMariaDB}
              disabled={busy}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-xs font-medium text-white"
            >
              <Play className="w-3.5 h-3.5" />
              <span>{busy ? 'Deploying...' : 'Deploy MariaDB Server'}</span>
            </button>
          )}

          {pmaRunning ? (
            <button
              type="button"
              onClick={() => openPMASession(container || containers[0] || '')}
              disabled={busy || containers.length === 0}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-xs font-medium text-white"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span>Open phpMyAdmin</span>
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
          {pmaRunning && (
            <>
              <button
                type="button"
                onClick={launchPMA}
                disabled={busy}
                title="Apply latest 6 MB SQL/ZIP import limit & SSO config"
                className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 disabled:opacity-50"
              >
                <RotateCw className="w-3.5 h-3.5 text-amber-400" />
                <span>Update Config</span>
              </button>
              <button
                type="button"
                onClick={openPMALogs}
                className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
              >
                <FileText className="w-3.5 h-3.5 text-indigo-400" />
                <span>Logs</span>
              </button>
              <button
                type="button"
                onClick={stopPMA}
                disabled={busy}
                className="flex items-center gap-1.5 px-3 py-2 rounded-lg bg-rose-600/20 border border-rose-500/30 hover:bg-rose-600/30 text-xs font-medium text-rose-200 disabled:opacity-50"
              >
                <Square className="w-3.5 h-3.5" />
                <span>Stop phpMyAdmin</span>
              </button>
            </>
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

      <form onSubmit={createDB} className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-2.5 text-xs">
        <div className="flex flex-wrap gap-3 items-end">
          <div className="min-w-[220px]">
            <label className="block text-slate-400 mb-1">MariaDB Container</label>
            <select
              value={container}
              onChange={(e) => setContainer(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
            >
              {containers.length === 0 ? (
                <option value="">No MariaDB container running</option>
              ) : (
                containers.map((c) => (
                  <option key={c} value={c}>
                    {c}
                  </option>
                ))
              )}
            </select>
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
          <button
            disabled={!container}
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium"
          >
            <Plus className="w-3.5 h-3.5" />
            <span>Create Database</span>
          </button>
        </div>
        <p className="text-[11px] text-slate-500">
          You can host multiple standalone or Native App databases inside any running MariaDB container. Databases created by a WordPress stack are removed automatically when you delete that stack.
        </p>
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
                    {pmaRunning ? (
                      <button
                        type="button"
                        onClick={() => openPMASession(d.container, d.database)}
                        className="inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg bg-emerald-600/20 border border-emerald-500/30 text-emerald-300 hover:bg-emerald-600/30 font-medium"
                      >
                        <ExternalLink className="w-3.5 h-3.5" />
                        <span>phpMyAdmin</span>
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

                    <button
                      type="button"
                      onClick={() => deleteDB(d.container, d.database, d.stack_name)}
                      title={
                        d.stack_name
                          ? `Managed by stack '${d.stack_name}' — delete the stack in AI & App Stacks to remove this database`
                          : 'Delete standalone database'
                      }
                      className={`inline-flex items-center gap-1 px-2.5 py-1.5 rounded-lg ${
                        d.stack_name
                          ? 'bg-slate-800/60 text-slate-500 hover:text-amber-300'
                          : 'bg-slate-800 hover:bg-rose-600/40 text-rose-300'
                      }`}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                      <span>Delete</span>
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

      {/* Collapsible CLI tip box for large SQL imports (> 6 MB) */}
      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden text-xs">
        <button
          type="button"
          onClick={() => setCliTipOpen((v) => !v)}
          className="w-full px-4 py-3 flex items-center justify-between text-left hover:bg-slate-800/40 transition"
        >
          <span className="flex items-center gap-2 text-slate-200 font-medium">
            <Terminal className="w-4 h-4 text-indigo-400" />
            <span>Large SQL Import / Increase 6 MB Limit (CLI)</span>
          </span>
          {cliTipOpen ? (
            <ChevronDown className="w-4 h-4 text-slate-400" />
          ) : (
            <ChevronRight className="w-4 h-4 text-slate-400" />
          )}
        </button>

        {cliTipOpen && (
          <div className="px-4 pb-4 pt-2 border-t border-slate-800 space-y-4 text-slate-300">
            <p className="text-slate-400">
              phpMyAdmin defaults to a <code className="text-indigo-300">6M</code> upload cap. For backups larger than 6 MB, either raise phpMyAdmin&apos;s limit below (adjust <code className="text-indigo-300">32M</code> / <code className="text-indigo-300">48M</code> as needed) or import directly via the MariaDB CLI.
            </p>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-white font-medium">1. Increase phpMyAdmin Upload Limit (to 32M)</span>
                <button
                  type="button"
                  onClick={() => copyCmd('limit', pmaLimitCmd)}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300 text-[11px]"
                >
                  <Copy className="w-3 h-3" />
                  <span>{copiedCmd === 'limit' ? 'Copied!' : 'Copy'}</span>
                </button>
              </div>
              <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-[11px] text-slate-300 overflow-x-auto">
                {pmaLimitCmd}
              </pre>
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="text-white font-medium">2. Direct MariaDB CLI Import (fastest for large backups)</span>
                <button
                  type="button"
                  onClick={() => copyCmd('import', cliImportCmd)}
                  className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300 text-[11px]"
                >
                  <Copy className="w-3 h-3" />
                  <span>{copiedCmd === 'import' ? 'Copied!' : 'Copy'}</span>
                </button>
              </div>
              <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 font-mono text-[11px] text-slate-300 overflow-x-auto">
                {cliImportCmd}
              </pre>
              <p className="text-[11px] text-slate-500">
                Use the container name, username, and database shown under <strong>Connection Info</strong> above.
              </p>
            </div>
          </div>
        )}
      </div>

      {pmaLogsOpen && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-4xl flex flex-col max-h-[80vh]">
            <div className="px-4 py-3 border-b border-slate-800 flex items-center justify-between">
              <span className="font-mono text-xs text-white font-semibold">phpMyAdmin Container Logs</span>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={clearPMALogs}
                  className="px-2.5 py-1 rounded bg-rose-600/20 hover:bg-rose-600/40 text-xs text-rose-300"
                >
                  Clear Log
                </button>
                <button
                  type="button"
                  onClick={openPMALogs}
                  disabled={pmaLogsLoading}
                  className="px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
                >
                  {pmaLogsLoading ? 'Refreshing...' : 'Refresh'}
                </button>
                <button type="button" onClick={() => setPmaLogsOpen(false)} className="text-slate-400 hover:text-white">
                  <X className="w-4 h-4" />
                </button>
              </div>
            </div>
            <pre className="p-4 text-[11px] font-mono text-slate-200 bg-slate-950 overflow-auto flex-1 whitespace-pre-wrap">
              {pmaLogs}
            </pre>
          </div>
        </div>
      )}

      {pwModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={submitPasswordUpdate}
            className="w-full max-w-md bg-slate-900 border border-slate-700 rounded-xl p-5 space-y-4 text-xs"
          >
            <div className="flex items-center justify-between">
              <div className="font-semibold text-white flex items-center gap-2 text-sm">
                <KeyRound className="w-4 h-4 text-indigo-400" />
                <span>Update DB Password — {pwModal.user}</span>
              </div>
              <button
                type="button"
                onClick={() => setPwModal(null)}
                className="text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div className="text-[11px] text-slate-400">
              Container: <code className="text-indigo-300">{pwModal.container}</code>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">
                New Password (min 6 chars; no &lt;, &gt;, or control chars)
              </label>
              <input
                type="password"
                autoFocus
                required
                minLength={6}
                value={pwInput}
                onChange={(e) => setPwInput(e.target.value)}
                placeholder="••••••••••••"
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-700 text-white"
              />
            </div>
            {pwError && (
              <div className="px-3 py-2 rounded-lg bg-rose-950/50 border border-rose-500/30 text-rose-300">
                {pwError}
              </div>
            )}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setPwModal(null)}
                className="px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200"
              >
                Cancel
              </button>
              <button
                type="submit"
                disabled={pwBusy}
                className="px-4 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium"
              >
                {pwBusy ? 'Updating...' : 'Update Password'}
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
