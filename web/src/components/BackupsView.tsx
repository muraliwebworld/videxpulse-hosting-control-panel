import React, { useEffect, useState } from 'react';
import { HardDriveUpload, Save, Play } from 'lucide-react';
import { apiFetch } from '../lib/api';

export function BackupsView() {
  const [endpoint, setEndpoint] = useState('');
  const [region, setRegion] = useState('us-west-004');
  const [bucket, setBucket] = useState('');
  const [accessKeyId, setAccessKeyId] = useState('');
  const [secretAccessKey, setSecretAccessKey] = useState('');
  const [encryptionSecret, setEncryptionSecret] = useState('');
  const [hasSecretAccessKey, setHasSecretAccessKey] = useState(false);
  const [hasEncryptionSecret, setHasEncryptionSecret] = useState(false);
  const [intervalHours, setIntervalHours] = useState(24);
  const [enabled, setEnabled] = useState(false);
  const [msg, setMsg] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    apiFetch('/api/v1/backups/config')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d) {
          setEndpoint(d.endpoint || '');
          setRegion(d.region || 'us-west-004');
          setBucket(d.bucket || '');
          setAccessKeyId(d.access_key_id || '');
          setIntervalHours(d.interval_hours || 24);
          setEnabled(!!d.enabled);
          setHasSecretAccessKey(!!d.has_secret_access_key);
          setHasEncryptionSecret(!!d.has_encryption_secret);
        }
      })
      .catch(() => {});
  }, []);

  const payload = {
    endpoint,
    region,
    bucket,
    access_key_id: accessKeyId,
    secret_access_key: secretAccessKey,
    encryption_secret: encryptionSecret,
    interval_hours: Number(intervalHours),
    enabled,
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    setMsg(null);
    const res = await apiFetch('/api/v1/backups/config', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
    const data = await res.json();
    if (res.ok) {
      if (secretAccessKey) setHasSecretAccessKey(true);
      if (encryptionSecret) setHasEncryptionSecret(true);
      setSecretAccessKey('');
      setEncryptionSecret('');
    }
    setMsg(res.ok ? 'Backup schedule & S3 settings saved.' : `Error: ${data.error}`);
  };

  const handleRunNow = async () => {
    setBusy(true);
    setMsg(null);
    try {
      const res = await apiFetch('/api/v1/backups/run', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      const data = await res.json();
      setMsg(res.ok ? `Encrypted backup uploaded: ${data.object_key}` : `Backup failed: ${data.error}`);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6 max-w-2xl">
      <div>
        <h2 className="text-xl font-semibold text-white">Encrypted S3 &amp; Backblaze B2 Backups</h2>
        <p className="text-xs text-slate-400">
          Archives SQLite, <code className="text-indigo-400">/etc/vxpanel</code>, stacks, and <code className="text-indigo-400">/var/www</code> with local AES-256-GCM encryption before upload.
        </p>
      </div>

      <form onSubmit={handleSave} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label className="block text-slate-400 mb-1">S3 Endpoint URL</label>
            <input
              type="text"
              placeholder="https://s3.us-west-004.backblazeb2.com"
              value={endpoint}
              onChange={(e) => setEndpoint(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Region</label>
            <input
              type="text"
              value={region}
              onChange={(e) => setRegion(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Bucket Name</label>
            <input
              type="text"
              required
              value={bucket}
              onChange={(e) => setBucket(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Interval (Hours)</label>
            <input
              type="number"
              min={1}
              value={intervalHours}
              onChange={(e) => setIntervalHours(Number(e.target.value))}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Access Key ID</label>
            <input
              type="text"
              required
              value={accessKeyId}
              onChange={(e) => setAccessKeyId(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
          <div>
            <label className="block text-slate-400 mb-1">Secret Access Key</label>
            <input
              type="password"
              placeholder={hasSecretAccessKey ? '•••••••• (saved — leave blank to keep)' : '••••••••••••••••'}
              value={secretAccessKey}
              onChange={(e) => setSecretAccessKey(e.target.value)}
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>
        </div>

        <div>
          <label className="block text-slate-400 mb-1">AES-256-GCM Encryption Passphrase</label>
          <input
            type="password"
            placeholder={hasEncryptionSecret ? '•••••••• (saved — leave blank to keep)' : 'Used to encrypt/decrypt backups locally'}
            value={encryptionSecret}
            onChange={(e) => setEncryptionSecret(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>

        <label className="flex items-center gap-2 text-slate-300 cursor-pointer">
          <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} />
          <span>Enable automated background backup schedule</span>
        </label>

        <div className="flex items-center gap-3 pt-2">
          <button
            type="submit"
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-white font-medium"
          >
            <Save className="w-3.5 h-3.5" />
            <span>Save Settings</span>
          </button>

          <button
            type="button"
            onClick={handleRunNow}
            disabled={busy}
            className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium"
          >
            <Play className="w-3.5 h-3.5" />
            <span>{busy ? 'Archiving & Encrypting...' : 'Run Backup Now'}</span>
          </button>
        </div>
      </form>

      {msg && (
        <div className="flex items-center gap-2 text-xs text-indigo-300 bg-indigo-500/10 border border-indigo-500/30 rounded-lg px-4 py-2.5">
          <HardDriveUpload className="w-4 h-4 shrink-0" />
          <span>{msg}</span>
        </div>
      )}
    </div>
  );
}
