import React from 'react';
import { ArrowUpCircle, CheckCircle2, RefreshCw } from 'lucide-react';

export function SelfUpgradeView({
  updateInfo,
  upgrading,
  onCheck,
  onUpgrade,
}: {
  updateInfo: {
    current_version: string;
    latest_version: string;
    update_available: boolean;
    error?: string;
  } | null;
  upgrading: boolean;
  onCheck: () => void;
  onUpgrade: () => void;
}) {
  return (
    <div className="space-y-6 max-w-2xl">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <ArrowUpCircle className="w-5 h-5 text-indigo-400" />
            <span>Self Upgrade Notification</span>
          </h2>
          <p className="text-xs text-slate-400">
            Check for new VidexPulse Control Panel releases from videxpulse.com and upgrade with SHA-256 verification.
          </p>
        </div>
        <button
          type="button"
          onClick={onCheck}
          className="inline-flex items-center gap-1.5 px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-white"
        >
          <RefreshCw className="w-3.5 h-3.5" />
          <span>Check Now</span>
        </button>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl p-6 space-y-4 text-xs">
        <div className="grid grid-cols-2 gap-4">
          <div className="bg-slate-950 border border-slate-800 rounded-lg p-3">
            <div className="text-slate-400">Installed Version</div>
            <div className="text-base font-mono font-semibold text-white mt-1">
              {updateInfo?.current_version || 'Checking...'}
            </div>
          </div>
          <div className="bg-slate-950 border border-slate-800 rounded-lg p-3">
            <div className="text-slate-400">Latest on videxpulse.com</div>
            <div className="text-base font-mono font-semibold text-indigo-300 mt-1">
              {updateInfo?.latest_version || 'Checking...'}
            </div>
          </div>
        </div>

        {updateInfo?.update_available ? (
          <div className="bg-amber-500/10 border border-amber-500/30 rounded-lg p-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-amber-300">New Upgrade Available</span>
              <span className="px-2 py-0.5 rounded bg-amber-500 text-slate-950 text-[10px] font-bold">NEW</span>
            </div>
            <p className="text-slate-300">
              Version <code className="text-amber-300">{updateInfo.latest_version}</code> is available. Upgrading replaces only the <code className="text-indigo-300">/usr/local/bin/vxpanel</code> binary and preserves all sites, databases, SSL certs, and Docker stacks.
            </p>
            <button
              type="button"
              disabled={upgrading}
              onClick={onUpgrade}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold disabled:opacity-50"
            >
              <ArrowUpCircle className="w-4 h-4" />
              <span>{upgrading ? 'Upgrading...' : `Upgrade to ${updateInfo.latest_version}`}</span>
            </button>
          </div>
        ) : (
          <div className="flex items-center gap-2 text-emerald-300 bg-emerald-500/10 border border-emerald-500/30 rounded-lg p-3">
            <CheckCircle2 className="w-4 h-4 shrink-0" />
            <span>You are running the latest version ({updateInfo?.current_version || 'latest'}).</span>
          </div>
        )}

        {updateInfo?.error && (
          <p className="text-rose-400">Update check note: {updateInfo.error}</p>
        )}
      </div>
    </div>
  );
}
