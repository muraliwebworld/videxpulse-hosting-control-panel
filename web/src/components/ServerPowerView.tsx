import React, { useState } from 'react';
import { AlertTriangle, Power, RotateCw } from 'lucide-react';
import { apiFetch } from '../lib/api';

export function ServerPowerView({ mode }: { mode: 'restart' | 'stop' }) {
  const [busy, setBusy] = useState(false);
  const [msg, setMsg] = useState('');
  const [err, setErr] = useState('');

  const isRestart = mode === 'restart';

  const executePowerAction = async () => {
    const confirmText = isRestart
      ? 'Restart the entire VPS server now? All running websites, Docker containers, and SSH sessions will disconnect briefly while the server reboots.'
      : 'Stop (power off) the entire VPS server now? You will need to start it again from your cloud provider console.';
    if (!window.confirm(confirmText)) return;

    setBusy(true);
    setMsg('');
    setErr('');
    try {
      const res = await apiFetch('/api/v1/system/power', {
        method: 'POST',
        body: JSON.stringify({ action: mode }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setMsg(
          isRestart
            ? 'Server reboot initiated. The panel will be reachable again once the server finishes booting.'
            : 'Server shutdown initiated. Power the instance back on from your cloud provider console when needed.'
        );
      } else {
        setErr(data.error || `Power action failed (HTTP ${res.status})`);
      }
    } catch (e) {
      setErr(e instanceof Error ? e.message : 'Request failed');
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="space-y-6 max-w-2xl">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          {isRestart ? (
            <RotateCw className="w-5 h-5 text-amber-400" />
          ) : (
            <Power className="w-5 h-5 text-rose-400" />
          )}
          <span>{isRestart ? 'Restart Server' : 'Stop Server'}</span>
        </h2>
        <p className="text-xs text-slate-400">
          {isRestart
            ? 'Gracefully reboot the host operating system and all systemd/Docker services.'
            : 'Gracefully power off the host operating system.'}
        </p>
      </div>

      <div
        className={`rounded-xl border p-5 space-y-4 text-xs ${
          isRestart
            ? 'bg-amber-950/20 border-amber-500/30 text-amber-100'
            : 'bg-rose-950/20 border-rose-500/30 text-rose-100'
        }`}
      >
        <div className="flex items-start gap-3">
          <AlertTriangle
            className={`w-5 h-5 shrink-0 mt-0.5 ${isRestart ? 'text-amber-400' : 'text-rose-400'}`}
          />
          <div className="space-y-1.5 leading-relaxed">
            <div className="font-semibold text-sm text-white">
              {isRestart ? 'Confirm Full Server Reboot' : 'Warning: Full Server Shutdown'}
            </div>
            <p className="text-slate-300">
              {isRestart
                ? 'Rebooting will temporarily interrupt all websites, Caddy/Nginx proxies, Docker stacks, and active terminal sessions for ~30–60 seconds.'
                : 'Stopping the server will shut down the OS completely. You cannot turn it back on from this web panel and must use your hosting provider dashboard (e.g. AWS Lightsail / EC2).'}
            </p>
          </div>
        </div>

        <button
          type="button"
          disabled={busy}
          onClick={executePowerAction}
          className={`inline-flex items-center gap-2 px-4 py-2 rounded-lg font-medium text-white disabled:opacity-50 ${
            isRestart ? 'bg-amber-600 hover:bg-amber-500' : 'bg-rose-600 hover:bg-rose-500'
          }`}
        >
          {isRestart ? <RotateCw className="w-4 h-4" /> : <Power className="w-4 h-4" />}
          <span>{busy ? 'Sending command...' : isRestart ? 'Restart Server Now' : 'Stop Server Now'}</span>
        </button>

        {msg && <p className="text-emerald-300 font-medium">{msg}</p>}
        {err && <p className="text-rose-300 font-medium">{err}</p>}
      </div>
    </div>
  );
}
