import React, { useEffect, useState } from 'react';
import { KeyRound, ShieldCheck, UserCircle } from 'lucide-react';
import { apiFetch } from '../lib/api';

export function ProfileView() {
  const [me, setMe] = useState<{ username: string; role: string; totp_enabled: boolean } | null>(null);
  const [currentPassword, setCurrentPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [msg, setMsg] = useState<{ ok: boolean; text: string } | null>(null);

  useEffect(() => {
    apiFetch('/api/v1/auth/me')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => d && setMe(d))
      .catch(() => {});
  }, []);

  const changePassword = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg(null);
    const res = await apiFetch('/api/v1/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({ current_password: currentPassword, new_password: newPassword }),
    });
    const data = await res.json();
    if (res.ok) {
      setMsg({ ok: true, text: 'Password updated successfully.' });
      setCurrentPassword('');
      setNewPassword('');
    } else {
      setMsg({ ok: false, text: data.error || 'Failed to update password' });
    }
  };

  return (
    <div className="space-y-6 max-w-xl">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <UserCircle className="w-5 h-5 text-indigo-400" />
          <span>My Profile</span>
        </h2>
        <p className="text-xs text-slate-400">Account details, 2FA protection status, and password management.</p>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-2 text-xs">
        <div className="flex justify-between">
          <span className="text-slate-400">Username</span>
          <span className="font-mono text-white font-semibold">{me?.username || '—'}</span>
        </div>
        <div className="flex justify-between">
          <span className="text-slate-400">Role</span>
          <span className="text-indigo-300">{me?.role || '—'}</span>
        </div>
        <div className="flex justify-between items-center">
          <span className="text-slate-400">Two-Factor Authentication (TOTP)</span>
          <span className="inline-flex items-center gap-1 text-emerald-400 font-medium">
            <ShieldCheck className="w-3.5 h-3.5" />
            {me?.totp_enabled ? 'Active (Mandatory)' : 'Pending Enrollment'}
          </span>
        </div>
      </div>

      <form onSubmit={changePassword} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
        <h3 className="text-sm font-semibold text-white flex items-center gap-2">
          <KeyRound className="w-4 h-4 text-indigo-400" />
          <span>Change Password</span>
        </h3>

        <div>
          <label className="block text-slate-400 mb-1">Current Password</label>
          <input
            type="password"
            required
            value={currentPassword}
            onChange={(e) => setCurrentPassword(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div>
          <label className="block text-slate-400 mb-1">New Password (min 8 characters)</label>
          <input
            type="password"
            required
            minLength={8}
            value={newPassword}
            onChange={(e) => setNewPassword(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>

        <button className="px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
          Update Password
        </button>

        {msg && (
          <p className={msg.ok ? 'text-emerald-400' : 'text-rose-400'}>{msg.text}</p>
        )}
      </form>
    </div>
  );
}
