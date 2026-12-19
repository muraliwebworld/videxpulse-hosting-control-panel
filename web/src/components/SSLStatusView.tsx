import React, { useEffect, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Lock,
  RefreshCw,
  ShieldX,
  Trash2,
  Upload,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

interface CertStatus {
  domain: string;
  valid: boolean;
  issuer: string;
  not_before: string;
  not_after: string;
  days_left: number;
  error?: string;
  checked_at: string;
}

interface CustomCert {
  id: number;
  domain: string;
  issuer: string;
  not_after: string;
  created_at: string;
}

export function SSLStatusView() {
  const [certs, setCerts] = useState<CertStatus[]>([]);
  const [customCerts, setCustomCerts] = useState<CustomCert[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  // Let's Encrypt issuance state (for Nginx / custom domains)
  const [leDomain, setLeDomain] = useState('');
  const [leEmail, setLeEmail] = useState('');
  const [leBusy, setLeBusy] = useState(false);
  const [leMsg, setLeMsg] = useState<{ ok: boolean; text: string } | null>(null);

  // Custom cert upload form
  const [domain, setDomain] = useState('');
  const [certPem, setCertPem] = useState('');
  const [keyPem, setKeyPem] = useState('');
  const [uploadMsg, setUploadMsg] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);

  const runProbe = async () => {
    setLoading(true);
    setError(null);
    try {
      const [sRes, cRes] = await Promise.all([
        apiFetch('/api/v1/ssl/status'),
        apiFetch('/api/v1/ssl/custom'),
      ]);
      const sData = await sRes.json();
      if (!sRes.ok) {
        setError(sData.error || 'Failed to probe SSL certificates');
      } else {
        setCerts(sData.certificates || []);
      }
      if (cRes.ok) {
        const cData = await cRes.json();
        setCustomCerts(cData.custom_certs || []);
      }
    } catch {
      setError('Unable to reach VidexPulse SSL monitor.');
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    runProbe();
  }, []);

  const readFileInto = (e: React.ChangeEvent<HTMLInputElement>, setter: (v: string) => void) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const reader = new FileReader();
    reader.onload = () => setter(String(reader.result || ''));
    reader.readAsText(file);
    e.target.value = '';
  };

  const handleIssueLetsEncrypt = async (e: React.FormEvent) => {
    e.preventDefault();
    setLeBusy(true);
    setLeMsg(null);
    try {
      const res = await apiFetch('/api/v1/ssl/letsencrypt', {
        method: 'POST',
        body: JSON.stringify({ domain: leDomain.trim(), email: leEmail.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.status === 202) {
        setLeMsg({
          ok: true,
          text: data.message || `Issuing Let's Encrypt SSL for ${leDomain.trim()} in background... Caddy/Nginx will briefly restart during verification. Click Probe Now in ~15 seconds.`,
        });
        setLeDomain('');
        setTimeout(() => void runProbe(), 18000);
      } else if (res.ok) {
        setLeMsg({
          ok: true,
          text: `Let's Encrypt SSL issued and mapped to ${data.cert?.domain || leDomain}.`,
        });
        setLeDomain('');
        await runProbe();
      } else {
        setLeMsg({ ok: false, text: data.error || 'Failed to issue Let\'s Encrypt certificate' });
      }
    } catch {
      setLeMsg({ ok: false, text: 'Network error while issuing certificate.' });
    } finally {
      setLeBusy(false);
    }
  };

  const handleUploadCustom = async (e: React.FormEvent) => {
    e.preventDefault();
    setUploading(true);
    setUploadMsg(null);
    try {
      const res = await apiFetch('/api/v1/ssl/custom', {
        method: 'POST',
        body: JSON.stringify({ domain, cert_pem: certPem, key_pem: keyPem }),
      });
      const data = await res.json();
      if (res.ok) {
        setUploadMsg(`Custom SSL certificate mapped to ${domain}.`);
        setDomain('');
        setCertPem('');
        setKeyPem('');
        await runProbe();
      } else {
        setUploadMsg(`Error: ${data.error}`);
      }
    } finally {
      setUploading(false);
    }
  };

  const deleteCustom = async (targetDomain: string) => {
    const res = await apiFetch(`/api/v1/ssl/custom/${encodeURIComponent(targetDomain)}`, {
      method: 'DELETE',
    });
    if (res.ok) {
      setUploadMsg(`Removed custom certificate for ${targetDomain}.`);
      await runProbe();
    }
  };

  return (
    <div className="space-y-8">
      <div className="space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-xl font-semibold text-white">SSL / TLS Certificate Monitor</h2>
            <p className="text-xs text-slate-400">
              Live TLS 1.2+ handshake verification across all SSL-enabled domains. Alerts n8n below 14 days.
            </p>
          </div>

          <button
            onClick={runProbe}
            disabled={loading}
            className="flex items-center gap-2 px-3.5 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-xs font-medium text-white"
          >
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
            <span>{loading ? 'Probing TLS...' : 'Probe Now'}</span>
          </button>
        </div>

        {error && (
          <div className="text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-lg px-4 py-2.5">
            {error}
          </div>
        )}

        <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
          <div className="overflow-x-auto">
            <table className="w-full text-left border-collapse">
              <thead>
                <tr className="border-b border-slate-800 bg-slate-950/60 text-[11px] uppercase tracking-wider text-slate-400">
                  <th className="py-3 px-4">Domain</th>
                  <th className="py-3 px-4">Status</th>
                  <th className="py-3 px-4">Issuer</th>
                  <th className="py-3 px-4">Expires</th>
                  <th className="py-3 px-4 text-right">Remaining</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70 text-xs">
                {loading && certs.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-8 text-center text-slate-500">
                      Running live TLS probes...
                    </td>
                  </tr>
                ) : certs.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-8 text-center text-slate-500">
                      No SSL-enabled domains configured yet. Add a domain in Websites &amp; Proxy first.
                    </td>
                  </tr>
                ) : (
                  certs.map((c) => (
                    <tr key={c.domain} className="hover:bg-slate-800/40 transition">
                      <td className="py-3.5 px-4 font-mono text-slate-100 flex items-center gap-2">
                        <Lock className="w-3.5 h-3.5 text-indigo-400 shrink-0" />
                        <span>{c.domain}</span>
                      </td>

                      <td className="py-3.5 px-4">
                        {c.valid ? (
                          <span className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-emerald-500/10 text-emerald-400 border border-emerald-500/30">
                            <CheckCircle2 className="w-3 h-3" />
                            Valid
                          </span>
                        ) : (
                          <span
                            title={c.error}
                            className="inline-flex items-center gap-1.5 px-2.5 py-0.5 rounded-full text-[11px] font-medium bg-rose-500/10 text-rose-400 border border-rose-500/30"
                          >
                            <ShieldX className="w-3 h-3" />
                            {c.error ? 'Handshake Error' : 'Expired'}
                          </span>
                        )}
                      </td>

                      <td className="py-3.5 px-4 text-slate-300">
                        {c.valid ? c.issuer || 'Unknown CA' : <span className="text-rose-400">{c.error}</span>}
                      </td>

                      <td className="py-3.5 px-4 text-slate-400 font-mono">
                        {c.valid ? new Date(c.not_after).toLocaleDateString() : '—'}
                      </td>

                      <td className="py-3.5 px-4 text-right">
                        {!c.valid ? (
                          <span className="text-rose-400 font-medium">0 days</span>
                        ) : c.days_left <= 14 ? (
                          <span className="inline-flex items-center gap-1 text-amber-400 font-medium">
                            <AlertTriangle className="w-3.5 h-3.5" />
                            {c.days_left} days
                          </span>
                        ) : (
                          <span className="text-emerald-400 font-medium">{c.days_left} days</span>
                        )}
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      </div>

      {/* Issue Free Let's Encrypt SSL for Nginx / Custom Domains */}
      <div className="space-y-4">
        <div>
          <h3 className="text-lg font-semibold text-white">Issue Free Let&apos;s Encrypt SSL (Nginx)</h3>
          <p className="text-xs text-slate-400">
            Automatically generate a Let&apos;s Encrypt TLS certificate via Certbot and enable HTTPS on your Nginx site. Make sure the domain&apos;s DNS A record points to this server first.
          </p>
        </div>

        <form onSubmit={handleIssueLetsEncrypt} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div>
              <label className="block text-slate-400 mb-1">Domain Name</label>
              <input
                type="text"
                required
                placeholder="test.sarwa.in"
                value={leDomain}
                onChange={(e) => setLeDomain(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white font-mono"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Admin Email (for expiry notices)</label>
              <input
                type="email"
                required
                placeholder="admin@yourdomain.com"
                value={leEmail}
                onChange={(e) => setLeEmail(e.target.value)}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
              />
            </div>
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3">
            <span className="text-[11px] text-slate-500">
              Caddy &amp; Nginx briefly pause for a few seconds during ACME port-80 verification, then restart automatically.
            </span>
            <button
              type="submit"
              disabled={leBusy}
              className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-xs font-medium text-white"
            >
              <Lock className={`w-3.5 h-3.5 ${leBusy ? 'animate-pulse' : ''}`} />
              <span>{leBusy ? 'Issuing Certificate...' : 'Issue Let\'s Encrypt SSL'}</span>
            </button>
          </div>

          {leMsg && (
            <div
              className={`px-3 py-2 rounded-lg border ${
                leMsg.ok
                  ? 'bg-emerald-500/10 border-emerald-500/30 text-emerald-300'
                  : 'bg-rose-500/10 border-rose-500/30 text-rose-300'
              }`}
            >
              {leMsg.text}
            </div>
          )}
        </form>
      </div>

      {/* Custom Non-Let's Encrypt SSL Certificates */}
      <div className="space-y-4">
        <div>
          <h3 className="text-lg font-semibold text-white">Custom SSL Certificates (Non-Let&apos;s Encrypt)</h3>
          <p className="text-xs text-slate-400">
            Upload commercial, Cloudflare Origin, or custom CA certificates (PEM) and map them directly to any domain.
          </p>
        </div>

        <form onSubmit={handleUploadCustom} className="bg-slate-900 border border-slate-800 rounded-xl p-5 space-y-4 text-xs">
          <div>
            <label className="block text-slate-400 mb-1">Target Domain</label>
            <input
              type="text"
              required
              placeholder="app.yourdomain.com"
              value={domain}
              onChange={(e) => setDomain(e.target.value)}
              className="w-full max-w-md px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-slate-400">Certificate PEM (fullchain .crt / .pem)</label>
                <label className="text-indigo-400 hover:text-indigo-300 cursor-pointer flex items-center gap-1">
                  <Upload className="w-3 h-3" />
                  <span>Load file</span>
                  <input type="file" accept=".crt,.pem,.cer" onChange={(e) => readFileInto(e, setCertPem)} className="hidden" />
                </label>
              </div>
              <textarea
                rows={5}
                required
                placeholder="-----BEGIN CERTIFICATE-----"
                value={certPem}
                onChange={(e) => setCertPem(e.target.value)}
                className="w-full p-2.5 rounded-lg bg-slate-950 border border-slate-800 font-mono text-[11px] text-slate-200"
              />
            </div>

            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <label className="text-slate-400">Private Key PEM (.key)</label>
                <label className="text-indigo-400 hover:text-indigo-300 cursor-pointer flex items-center gap-1">
                  <Upload className="w-3 h-3" />
                  <span>Load file</span>
                  <input type="file" accept=".key,.pem" onChange={(e) => readFileInto(e, setKeyPem)} className="hidden" />
                </label>
              </div>
              <textarea
                rows={5}
                required
                placeholder="-----BEGIN PRIVATE KEY-----"
                value={keyPem}
                onChange={(e) => setKeyPem(e.target.value)}
                className="w-full p-2.5 rounded-lg bg-slate-950 border border-slate-800 font-mono text-[11px] text-slate-200"
              />
            </div>
          </div>

          <button
            type="submit"
            disabled={uploading}
            className="flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium"
          >
            <Upload className="w-3.5 h-3.5" />
            <span>{uploading ? 'Validating & Mapping...' : 'Upload & Map Certificate'}</span>
          </button>

          {uploadMsg && <p className="text-indigo-300">{uploadMsg}</p>}
        </form>

        {customCerts.length > 0 && (
          <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
            <table className="w-full text-left border-collapse text-xs">
              <thead>
                <tr className="border-b border-slate-800 bg-slate-950/60 text-slate-400 uppercase text-[11px]">
                  <th className="py-2.5 px-4">Domain</th>
                  <th className="py-2.5 px-4">Issuer</th>
                  <th className="py-2.5 px-4">Expires</th>
                  <th className="py-2.5 px-4 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {customCerts.map((c) => (
                  <tr key={c.id} className="hover:bg-slate-800/40">
                    <td className="py-2.5 px-4 font-mono text-white">{c.domain}</td>
                    <td className="py-2.5 px-4 text-slate-300">{c.issuer || 'Custom CA'}</td>
                    <td className="py-2.5 px-4 font-mono text-slate-400">{new Date(c.not_after).toLocaleDateString()}</td>
                    <td className="py-2.5 px-4 text-right">
                      <button
                        onClick={() => deleteCustom(c.domain)}
                        className="p-1 text-slate-400 hover:text-rose-400"
                        title="Remove custom cert"
                      >
                        <Trash2 className="w-3.5 h-3.5" />
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
