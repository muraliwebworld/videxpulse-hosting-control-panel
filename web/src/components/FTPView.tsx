import React, { useEffect, useState } from 'react';
import { FolderOpen, KeyRound, Plus, RefreshCw, Server, Trash2, UserPlus, X } from 'lucide-react';
import { apiFetch } from '../lib/api';
import { hasHTMLOrControlChars, validatePasswordInput, validateUsernameInput } from '../lib/validate';

interface FTPUser {
  id: number;
  username: string;
  home_dir: string;
  stack_name: string;
  status: string;
  created_at: string;
}

export function FTPView({
  onOpenFiles,
  onDeployStarted,
}: {
  onOpenFiles?: (path: string) => void;
  onDeployStarted?: () => void;
}) {
  const params = new URLSearchParams(window.location.search);
  const [users, setUsers] = useState<FTPUser[]>([]);
  const [serviceStatus, setServiceStatus] = useState('unknown');
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [homeDir, setHomeDir] = useState(params.get('home') || '/var/www/ftp');
  const [stackName, setStackName] = useState(params.get('stack') || '');
  const [msg, setMsg] = useState('');
  const [busy, setBusy] = useState(false);
  const [pwModal, setPwModal] = useState<{ id: number; username: string } | null>(null);
  const [pwInput, setPwInput] = useState('');
  const [pwError, setPwError] = useState('');
  const [pwBusy, setPwBusy] = useState(false);

  const loadUsers = async () => {
    const res = await apiFetch('/api/v1/ftp/users');
    if (res.ok) {
      const data = await res.json();
      setUsers(data.users || []);
      setServiceStatus(data.service_status || 'unknown');
    }
  };

  useEffect(() => {
    loadUsers();
  }, []);

  const createUser = async (e: React.FormEvent) => {
    e.preventDefault();
    const userErr = validateUsernameInput(username, /^[a-z0-9_-]{3,25}$/);
    if (userErr) {
      setMsg(`Error: ${userErr}`);
      return;
    }
    const pwErr = validatePasswordInput(password, 8, true);
    if (pwErr) {
      setMsg(`Error: ${pwErr}`);
      return;
    }
    if (hasHTMLOrControlChars(homeDir) || hasHTMLOrControlChars(stackName)) {
      setMsg('Error: Home directory and stack name must not contain <, >, or control characters.');
      return;
    }
    setBusy(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/ftp/users', {
        method: 'POST',
        body: JSON.stringify({
          username: username.trim(),
          password,
          home_dir: homeDir.trim(),
          stack_name: stackName.trim(),
        }),
      });
      const data = await res.json();
      if (res.status === 202 || data.status === 'creating') {
        const createdName = data.username || username.trim();
        setMsg(`Creating FTP user '${createdName}' in background (configuring vsftpd if needed)...`);
        setUsername('');
        setPassword('');
        onDeployStarted?.();
        setTimeout(() => {
          void loadUsers();
        }, 3000);
        setTimeout(() => {
          void loadUsers();
        }, 8000);
      } else if (res.ok) {
        setMsg(`FTP user '${data.user.username}' created and chrooted to ${data.user.home_dir}.`);
        setUsername('');
        setPassword('');
        await loadUsers();
      } else {
        setMsg(`Error: ${data.error}`);
      }
    } finally {
      setBusy(false);
    }
  };

  const openPasswordModal = (id: number, uname: string) => {
    setPwModal({ id, username: uname });
    setPwInput('');
    setPwError('');
  };

  const submitPasswordReset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pwModal) return;
    const err = validatePasswordInput(pwInput, 8, true);
    if (err) {
      setPwError(err);
      return;
    }
    setPwBusy(true);
    setPwError('');
    try {
      const res = await apiFetch(`/api/v1/ftp/users/${pwModal.id}/password`, {
        method: 'POST',
        body: JSON.stringify({ password: pwInput }),
      });
      const data = await res.json();
      if (res.ok) {
        setMsg(`FTP password updated for '${pwModal.username}'.`);
        setPwModal(null);
        setPwInput('');
      } else {
        setPwError(data.error || 'Failed to update FTP password.');
      }
    } finally {
      setPwBusy(false);
    }
  };

  const deleteUser = async (id: number, uname: string) => {
    if (!window.confirm(`Delete FTP user '${uname}'? Website files will NOT be deleted.`)) return;
    const res = await apiFetch(`/api/v1/ftp/users/${id}`, { method: 'DELETE' });
    const data = await res.json();
    if (res.ok) {
      setMsg(`Deleted FTP user '${uname}'.`);
      await loadUsers();
    } else {
      setMsg(`Error: ${data.error}`);
    }
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <UserPlus className="w-5 h-5 text-indigo-400" />
            <span>FTP Accounts (vsftpd)</span>
          </h2>
          <p className="text-xs text-slate-400">
            Create chrooted FTP accounts in a per-user subdirectory under <code className="text-indigo-300">/var/lib/vxpanel/stacks/&lt;stack&gt;</code> or <code className="text-indigo-300">/var/www/&lt;site&gt;</code>. Open port <code className="text-slate-300">21/tcp</code> and passive ports <code className="text-slate-300">40000-40100/tcp</code> in your firewall/security group.
          </p>
        </div>
        <div className="flex items-center gap-2 text-xs">
          <span
            className={`inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg border ${
              serviceStatus === 'active'
                ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
                : 'bg-slate-900 border-slate-800 text-slate-300'
            }`}
          >
            <Server className="w-3.5 h-3.5" />
            <span>vsftpd: {serviceStatus}</span>
          </span>
          <button
            onClick={loadUsers}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-white"
          >
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh</span>
          </button>
        </div>
      </div>

      <form onSubmit={createUser} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
        <div className="font-semibold text-white">Create FTP Account</div>
        <div className="grid grid-cols-1 md:grid-cols-4 gap-3">
          <div>
            <label className="block text-slate-400 mb-1">FTP Username</label>
            <input
              type="text"
              required
              placeholder="wp_blog1"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Password (min 8 chars)</label>
            <input
              type="password"
              required
              minLength={8}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Home Directory (Chroot)</label>
            <input
              type="text"
              required
              value={homeDir}
              onChange={(e) => setHomeDir(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Stack / Site Label (optional)</label>
            <input
              type="text"
              placeholder="wordpress"
              value={stackName}
              onChange={(e) => setStackName(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
        </div>
        <button
          type="submit"
          disabled={busy}
          className="inline-flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium disabled:opacity-50"
        >
          <Plus className="w-3.5 h-3.5" />
          <span>{busy ? 'Creating...' : 'Create FTP User'}</span>
        </button>
      </form>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-3 px-4">Username</th>
              <th className="py-3 px-4">Home Directory</th>
              <th className="py-3 px-4">Stack / Site</th>
              <th className="py-3 px-4">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {users.length === 0 ? (
              <tr>
                <td colSpan={4} className="py-6 text-center text-slate-500">
                  No FTP accounts created yet.
                </td>
              </tr>
            ) : (
              users.map((u) => (
                <tr key={u.id} className="hover:bg-slate-800/40">
                  <td className="py-3 px-4 font-mono text-white font-medium">{u.username}</td>
                  <td className="py-3 px-4 font-mono text-indigo-300">{u.home_dir}</td>
                  <td className="py-3 px-4 text-slate-300">{u.stack_name || '—'}</td>
                  <td className="py-3 px-4 flex flex-wrap gap-2">
                    {onOpenFiles && (
                      <button
                        type="button"
                        onClick={() => onOpenFiles(u.home_dir)}
                        className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                      >
                        <FolderOpen className="w-3 h-3" />
                        <span>Files</span>
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => openPasswordModal(u.id, u.username)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                    >
                      <KeyRound className="w-3 h-3" />
                      <span>Password</span>
                    </button>
                    <button
                      type="button"
                      onClick={() => deleteUser(u.id, u.username)}
                      className="inline-flex items-center gap-1 px-2.5 py-1 rounded bg-rose-950/50 hover:bg-rose-900/50 border border-rose-500/30 text-rose-300"
                    >
                      <Trash2 className="w-3 h-3" />
                      <span>Delete</span>
                    </button>
                  </td>
                </tr>
              ))
            )}
          </tbody>
        </table>
      </div>

      {pwModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={submitPasswordReset}
            className="w-full max-w-md bg-slate-900 border border-slate-700 rounded-xl p-5 space-y-4 text-xs"
          >
            <div className="flex items-center justify-between">
              <div className="font-semibold text-white flex items-center gap-2 text-sm">
                <KeyRound className="w-4 h-4 text-indigo-400" />
                <span>Change FTP Password — {pwModal.username}</span>
              </div>
              <button
                type="button"
                onClick={() => setPwModal(null)}
                className="text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">
                New Password (min 8 chars; no &lt;, &gt;, :, or control chars)
              </label>
              <input
                type="password"
                autoFocus
                required
                minLength={8}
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
