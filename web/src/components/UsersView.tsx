import React, { useEffect, useState } from 'react';
import { KeyRound, Plus, ShieldOff, Trash2, Users } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface PanelUser {
  id: number;
  username: string;
  role: string;
  totp_enabled: boolean;
  created_at: string;
}

export function UsersView() {
  const [users, setUsers] = useState<PanelUser[]>([]);
  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [role, setRole] = useState('admin');
  const [msg, setMsg] = useState('');

  const loadUsers = async () => {
    const res = await apiFetch('/api/v1/users');
    if (res.ok) {
      const data = await res.json();
      setUsers(data.users || []);
    }
  };

  useEffect(() => {
    loadUsers();
  }, []);

  const createUser = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg('');
    const res = await apiFetch('/api/v1/users', {
      method: 'POST',
      body: JSON.stringify({ username, password, role }),
    });
    const data = await res.json();
    if (res.ok) {
      setMsg(`User '${username}' created (2FA will be required on first login).`);
      setUsername('');
      setPassword('');
      await loadUsers();
    } else {
      setMsg(`Error: ${data.error}`);
    }
  };

  const resetPassword = async (id: number, uname: string) => {
    const nextPass = window.prompt(`Enter new password for ${uname} (min 8 chars):`);
    if (!nextPass) return;
    const res = await apiFetch(`/api/v1/users/${id}/reset-password`, {
      method: 'POST',
      body: JSON.stringify({ password: nextPass }),
    });
    const data = await res.json();
    setMsg(res.ok ? `Password reset for ${uname}.` : `Error: ${data.error}`);
  };

  const reset2FA = async (id: number, uname: string) => {
    const res = await apiFetch(`/api/v1/users/${id}/reset-2fa`, { method: 'POST' });
    if (res.ok) {
      setMsg(`2FA reset for ${uname}; they will re-enroll on next login.`);
      await loadUsers();
    }
  };

  const deleteUser = async (id: number, uname: string) => {
    if (!window.confirm(`Delete user '${uname}'?`)) return;
    const res = await apiFetch(`/api/v1/users/${id}`, { method: 'DELETE' });
    const data = await res.json();
    if (res.ok) {
      setMsg(`Deleted user '${uname}'.`);
      await loadUsers();
    } else {
      setMsg(`Error: ${data.error}`);
    }
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <Users className="w-5 h-5 text-indigo-400" />
          <span>Panel Users</span>
        </h2>
        <p className="text-xs text-slate-400">
          Manage VXPanel administrators &amp; operators. All users are required to enroll in TOTP 2FA on first login.
        </p>
      </div>

      <form onSubmit={createUser} className="bg-slate-900 border border-slate-800 rounded-xl p-4 grid grid-cols-1 md:grid-cols-4 gap-3 items-end text-xs">
        <div>
          <label className="block text-slate-400 mb-1">Username</label>
          <input
            type="text"
            required
            value={username}
            onChange={(e) => setUsername(e.target.value)}
            placeholder="operator1"
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div>
          <label className="block text-slate-400 mb-1">Initial Password</label>
          <input
            type="password"
            required
            minLength={8}
            value={password}
            onChange={(e) => setPassword(e.target.value)}
            placeholder="Min 8 characters"
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div>
          <label className="block text-slate-400 mb-1">Role</label>
          <select
            value={role}
            onChange={(e) => setRole(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          >
            <option value="admin">admin</option>
            <option value="operator">operator</option>
          </select>
        </div>
        <button className="flex items-center justify-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
          <Plus className="w-3.5 h-3.5" />
          <span>Add User</span>
        </button>
      </form>

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <table className="w-full text-left border-collapse text-xs">
          <thead>
            <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
              <th className="py-3 px-4">Username</th>
              <th className="py-3 px-4">Role</th>
              <th className="py-3 px-4">2FA Status</th>
              <th className="py-3 px-4">Created</th>
              <th className="py-3 px-4 text-right">Actions</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-slate-800/70">
            {users.map((u) => (
              <tr key={u.id} className="hover:bg-slate-800/40">
                <td className="py-3 px-4 font-mono text-white">{u.username}</td>
                <td className="py-3 px-4 text-slate-300">{u.role}</td>
                <td className="py-3 px-4">
                  <span
                    className={`px-2 py-0.5 rounded-full text-[11px] ${
                      u.totp_enabled
                        ? 'bg-emerald-500/10 text-emerald-400 border border-emerald-500/30'
                        : 'bg-amber-500/10 text-amber-400 border border-amber-500/30'
                    }`}
                  >
                    {u.totp_enabled ? 'Enrolled' : 'Pending Setup'}
                  </span>
                </td>
                <td className="py-3 px-4 text-slate-400">{u.created_at}</td>
                <td className="py-3 px-4 text-right">
                  <div className="inline-flex items-center gap-1.5">
                    <button
                      onClick={() => resetPassword(u.id, u.username)}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                    >
                      <KeyRound className="w-3 h-3" />
                      <span>Reset Pass</span>
                    </button>
                    <button
                      onClick={() => reset2FA(u.id, u.username)}
                      className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-amber-300"
                    >
                      <ShieldOff className="w-3 h-3" />
                      <span>Reset 2FA</span>
                    </button>
                    <button
                      onClick={() => deleteUser(u.id, u.username)}
                      className="p-1.5 text-slate-400 hover:text-rose-400 rounded hover:bg-slate-800"
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
