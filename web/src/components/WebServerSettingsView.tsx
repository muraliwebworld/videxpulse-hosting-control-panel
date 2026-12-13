import React, { useEffect, useState } from 'react';
import { CheckCircle2, Save, ServerCog } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface WebServerSettings {
  nginx_installed: boolean;
  apache_installed: boolean;
  php_installed: boolean;
  nginx_client_max_body: string;
  nginx_keepalive_timeout: number;
  nginx_worker_connections: number;
  nginx_gzip: boolean;
  php_max_upload: string;
  php_post_max_size: string;
  php_memory_limit: string;
  php_max_execution_time: number;
}

export function WebServerSettingsView() {
  const [settings, setSettings] = useState<WebServerSettings | null>(null);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState('');

  useEffect(() => {
    apiFetch('/api/v1/webserver/settings')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => d?.settings && setSettings(d.settings))
      .catch(() => {});
  }, []);

  const save = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!settings) return;
    setSaving(true);
    setMsg('');
    try {
      const res = await apiFetch('/api/v1/webserver/settings', {
        method: 'PUT',
        body: JSON.stringify(settings),
      });
      const data = await res.json();
      setMsg(res.ok ? 'Web server & PHP tuning applied and reloaded.' : `Error: ${data.error}`);
    } finally {
      setSaving(false);
    }
  };

  if (!settings) {
    return <div className="text-xs text-slate-400">Loading web server settings...</div>;
  }

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <ServerCog className="w-5 h-5 text-indigo-400" />
          <span>Web Server &amp; PHP Settings</span>
        </h2>
        <p className="text-xs text-slate-400">
          Configure global Nginx, Apache, and PHP-FPM limits across your server. Per-domain rules can be configured in Websites &amp; Proxy.
        </p>
      </div>

      <div className="flex flex-wrap gap-2 text-xs">
        <span className={`px-3 py-1 rounded-full border ${settings.nginx_installed ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300' : 'bg-slate-900 border-slate-800 text-slate-500'}`}>
          Nginx: {settings.nginx_installed ? 'Installed' : 'Not Installed'}
        </span>
        <span className={`px-3 py-1 rounded-full border ${settings.apache_installed ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300' : 'bg-slate-900 border-slate-800 text-slate-500'}`}>
          Apache2: {settings.apache_installed ? 'Installed' : 'Not Installed'}
        </span>
        <span className={`px-3 py-1 rounded-full border ${settings.php_installed ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300' : 'bg-slate-900 border-slate-800 text-slate-500'}`}>
          PHP: {settings.php_installed ? 'Installed' : 'Not Installed'}
        </span>
      </div>

      <form onSubmit={save} className="bg-slate-900 border border-slate-800 rounded-xl p-6 space-y-6 text-xs">
        <div className="space-y-3">
          <h3 className="text-sm font-semibold text-white">Nginx &amp; Apache Proxy Limits</h3>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
            <div>
              <label className="block text-slate-400 mb-1">Max Request Body Size (client_max_body_size)</label>
              <input
                type="text"
                value={settings.nginx_client_max_body}
                onChange={(e) => setSettings({ ...settings, nginx_client_max_body: e.target.value })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Keepalive Timeout (seconds)</label>
              <input
                type="number"
                value={settings.nginx_keepalive_timeout}
                onChange={(e) => setSettings({ ...settings, nginx_keepalive_timeout: Number(e.target.value) })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <label className="flex items-center gap-2.5 pt-5 cursor-pointer">
              <input
                type="checkbox"
                checked={settings.nginx_gzip}
                onChange={(e) => setSettings({ ...settings, nginx_gzip: e.target.checked })}
                className="accent-indigo-500"
              />
              <span className="text-slate-200">Enable Gzip Compression</span>
            </label>
          </div>
        </div>

        <div className="space-y-3 pt-4 border-t border-slate-800">
          <h3 className="text-sm font-semibold text-white">PHP-FPM Runtime Limits</h3>
          <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
            <div>
              <label className="block text-slate-400 mb-1">upload_max_filesize</label>
              <input
                type="text"
                value={settings.php_max_upload}
                onChange={(e) => setSettings({ ...settings, php_max_upload: e.target.value })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">post_max_size</label>
              <input
                type="text"
                value={settings.php_post_max_size}
                onChange={(e) => setSettings({ ...settings, php_post_max_size: e.target.value })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">memory_limit</label>
              <input
                type="text"
                value={settings.php_memory_limit}
                onChange={(e) => setSettings({ ...settings, php_memory_limit: e.target.value })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">max_execution_time (sec)</label>
              <input
                type="number"
                value={settings.php_max_execution_time}
                onChange={(e) => setSettings({ ...settings, php_max_execution_time: Number(e.target.value) })}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
          </div>
        </div>

        <button
          type="submit"
          disabled={saving}
          className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium disabled:opacity-50"
        >
          <Save className="w-3.5 h-3.5" />
          <span>{saving ? 'Applying...' : 'Apply & Reload Web Server'}</span>
        </button>

        {msg && (
          <div className="flex items-center gap-2 text-emerald-300">
            <CheckCircle2 className="w-4 h-4" />
            <span>{msg}</span>
          </div>
        )}
      </form>
    </div>
  );
}
