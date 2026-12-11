import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Download,
  RotateCw,
  ScanSearch,
  ShieldAlert,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

interface ScanFinding {
  category: string;
  severity: 'critical' | 'warning' | 'info';
  title: string;
  details: string;
  fix_hint?: string;
}

interface ScanReport {
  scanned_at: string;
  upgradable_packages: string[];
  docker_images: string[];
  trivy_available: boolean;
  findings: ScanFinding[];
}

export function ScannerView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [report, setReport] = useState<ScanReport | null>(null);
  const [trivyAvailable, setTrivyAvailable] = useState<boolean | null>(null);
  const [scanning, setScanning] = useState(false);
  const [installingTrivy, setInstallingTrivy] = useState(false);
  const [msg, setMsg] = useState('');
  const [errorMsg, setErrorMsg] = useState('');

  const loadStatus = async () => {
    try {
      const res = await apiFetch('/api/v1/security/status');
      if (!res.ok) return;
      const data = await res.json();
      if (typeof data.trivy_available === 'boolean') {
        setTrivyAvailable(data.trivy_available);
      }
      if (data.last_report) {
        setReport(data.last_report);
      }
      if (data.scanning) {
        setScanning(true);
      } else {
        setScanning(false);
        setInstallingTrivy(false);
      }
    } catch {
      // ignore transient error
    }
  };

  useEffect(() => {
    loadStatus();
  }, []);

  useEffect(() => {
    if (!scanning && !installingTrivy) return;
    const timer = setInterval(loadStatus, 2500);
    return () => clearInterval(timer);
  }, [scanning, installingTrivy]);

  const runScan = async () => {
    setScanning(true);
    setMsg('');
    setErrorMsg('');
    try {
      const res = await apiFetch('/api/v1/security/scan', { method: 'POST' });
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(data.error || `Scan failed (HTTP ${res.status}).`);
        setScanning(false);
        return;
      }
      if (res.status === 202 || data.status === 'scanning') {
        setMsg('Vulnerability & update scan running in background...');
        onJobStarted?.();
        return;
      }
      setReport(data);
      setTrivyAvailable(Boolean(data.trivy_available));
      setScanning(false);
    } catch (err) {
      setErrorMsg(
        err instanceof Error
          ? `Scan request failed: ${err.message}`
          : 'Scan request failed or timed out. Please try again.'
      );
      setScanning(false);
    }
  };

  const installTrivy = async () => {
    setInstallingTrivy(true);
    setMsg('');
    setErrorMsg('');
    try {
      const res = await apiFetch('/api/v1/security/install-trivy', { method: 'POST' });
      const data = await res.json();
      if (!res.ok) {
        setErrorMsg(`Trivy install failed: ${data.error || 'Unknown error'}`);
        setInstallingTrivy(false);
        return;
      }
      if (res.status === 202 || data.status === 'installing') {
        setMsg('Installing Trivy CVE scanner in background...');
        onJobStarted?.();
        return;
      }
      setTrivyAvailable(true);
      setInstallingTrivy(false);
      setMsg('Trivy installed! Running vulnerability scan...');
      await runScan();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : 'Trivy install request failed.');
      setInstallingTrivy(false);
    }
  };

  const showInstallBtn = trivyAvailable === false;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white flex items-center gap-2">
            <ScanSearch className="w-5 h-5 text-indigo-400" />
            <span>Vulnerability &amp; Update Scanner</span>
          </h2>
          <p className="text-xs text-slate-400">
            Scans OS packages (apt/dnf), SSH/firewall posture, and Docker images (uses Trivy if installed).
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {trivyAvailable === true && (
            <span className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-500/10 border border-emerald-500/30 text-xs font-medium text-emerald-300">
              <CheckCircle2 className="w-3.5 h-3.5" />
              <span>Trivy Installed</span>
            </span>
          )}
          {showInstallBtn && (
            <button
              onClick={installTrivy}
              disabled={installingTrivy || scanning}
              className="flex items-center gap-1.5 px-3.5 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-xs font-medium text-white"
            >
              <Download className="w-3.5 h-3.5" />
              <span>{installingTrivy ? 'Installing Trivy...' : 'Install Trivy'}</span>
            </button>
          )}
          <button
            onClick={runScan}
            disabled={scanning || installingTrivy}
            className="flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-xs font-medium text-white"
          >
            {scanning ? <RotateCw className="w-4 h-4 animate-spin" /> : <ScanSearch className="w-4 h-4" />}
            <span>{scanning ? 'Scanning Server...' : 'Run Security & Update Scan'}</span>
          </button>
        </div>
      </div>

      {/* Progress Banner */}
      {(scanning || installingTrivy) && (
        <div className="bg-indigo-950/40 border border-indigo-500/40 rounded-xl p-4 space-y-2.5">
          <div className="flex items-center justify-between text-xs text-indigo-200 font-medium">
            <span className="flex items-center gap-2">
              <RotateCw className="w-4 h-4 animate-spin text-indigo-400" />
              <span>
                {installingTrivy
                  ? 'Downloading and installing Trivy CLI...'
                  : 'Scanning OS packages, SSH/firewall posture, and Docker images with Trivy (first run downloads the CVE DB and may take up to 60s)...'}
              </span>
            </span>
          </div>
          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div className="h-full bg-indigo-500 rounded-full animate-pulse w-2/3" />
          </div>
        </div>
      )}

      {msg && <p className="text-xs text-indigo-300">{msg}</p>}
      {errorMsg && (
        <div className="bg-rose-950/50 border border-rose-500/40 rounded-xl p-3 text-xs text-rose-300">
          {errorMsg}
        </div>
      )}

      {!report && !scanning && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-8 text-center text-xs text-slate-400">
          Click <strong>Run Security &amp; Update Scan</strong> to check for OS updates, container CVEs, and configuration risks.
        </div>
      )}

      {report && (
        <div className="space-y-4">
          <div className="text-xs text-slate-400">
            Last scanned: <span className="text-slate-200 font-mono">{report.scanned_at}</span> • Trivy CVE Scanner:{' '}
            <span className={report.trivy_available ? 'text-emerald-400' : 'text-amber-400'}>
              {report.trivy_available ? 'Installed' : 'Not Installed'}
            </span>
          </div>

          <div className="space-y-3">
            {report.findings.map((f, idx) => (
              <div key={idx} className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-1.5 text-xs">
                <div className="flex items-center gap-2 font-semibold text-white">
                  {f.severity === 'critical' ? (
                    <ShieldAlert className="w-4 h-4 text-rose-400" />
                  ) : f.severity === 'warning' ? (
                    <AlertTriangle className="w-4 h-4 text-amber-400" />
                  ) : (
                    <CheckCircle2 className="w-4 h-4 text-emerald-400" />
                  )}
                  <span>{f.title}</span>
                  <span className="px-2 py-0.5 rounded-full text-[10px] bg-slate-800 text-slate-300 uppercase">
                    {f.category}
                  </span>
                </div>
                {f.details.includes('\n') || f.category === 'docker' ? (
                  <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 text-[11px] font-mono text-slate-300 overflow-x-auto max-h-72 whitespace-pre">
                    {f.details}
                  </pre>
                ) : (
                  <p className="text-slate-400 whitespace-pre-wrap">{f.details}</p>
                )}
                {f.fix_hint && (
                  <p className="text-indigo-300 font-mono text-[11px] pt-1">Fix: {f.fix_hint}</p>
                )}
              </div>
            ))}
          </div>

          {report.upgradable_packages && report.upgradable_packages.length > 0 && (
            <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-2">
              <div className="text-xs font-semibold text-white">
                Pending OS Package Updates ({report.upgradable_packages.length})
              </div>
              <pre className="p-3 rounded-lg bg-slate-950 border border-slate-800 text-[11px] font-mono text-slate-300 max-h-60 overflow-auto">
                {report.upgradable_packages.join('\n')}
              </pre>
            </div>
          )}
        </div>
      )}
    </div>
  );
}
