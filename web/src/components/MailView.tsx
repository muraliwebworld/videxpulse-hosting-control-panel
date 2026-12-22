import React, { useEffect, useState } from 'react';
import { Mail, Plus, KeyRound, Trash2, RefreshCw, CheckCircle2, AlertTriangle, Copy, ExternalLink, X, BookOpen, Server } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface MailStatus {
  postfix_installed: boolean;
  postfix_active: boolean;
  dovecot_installed: boolean;
  dovecot_active: boolean;
  roundcube_running: boolean;
  roundcube_port: string;
  webmail_url?: string;
  mail_ssl_host?: string;
  account_count: number;
  domain_count: number;
  pending_delete_count?: number;
  crowdsec_mail_active?: boolean;
  firewall_backend?: string;
  firewall_active?: boolean;
  hostname: string;
}

interface MailAccount {
  id: number;
  email: string;
  domain: string;
  local_part: string;
  quota_mb: number;
  status: string;
  created_at: string;
}

interface DNSRecord {
  type: string;
  host: string;
  value: string;
  priority?: string;
  purpose: string;
}

export function MailView({ onJobStarted }: { onJobStarted?: () => void }) {
  const [status, setStatus] = useState<MailStatus | null>(null);
  const [accounts, setAccounts] = useState<MailAccount[]>([]);
  const [activeTab, setActiveTab] = useState<'accounts' | 'setup'>('accounts');
  const [notice, setNotice] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  // Create form
  const [newEmail, setNewEmail] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [newQuota, setNewQuota] = useState('1024');

  // Modals (in-app only)
  const [pwTarget, setPwTarget] = useState<MailAccount | null>(null);
  const [resetPw, setResetPw] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<MailAccount | null>(null);
  const [showSSLModal, setShowSSLModal] = useState(false);
  const [sslMailHost, setSslMailHost] = useState('');
  const [sslEmail, setSslEmail] = useState('');
  const [showWebmailModal, setShowWebmailModal] = useState(false);
  const [webmailDomainInput, setWebmailDomainInput] = useState('');
  const [webmailMailHost, setWebmailMailHost] = useState('host.docker.internal');

  // Setup guide
  const [guideDomain, setGuideDomain] = useState('yourdomain.com');
  const [dnsRecords, setDnsRecords] = useState<DNSRecord[]>([]);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const loadData = async () => {
    try {
      const [stRes, acRes] = await Promise.all([
        apiFetch('/api/v1/mail/status'),
        apiFetch('/api/v1/mail/accounts'),
      ]);
      if (stRes.ok) {
        const st: MailStatus = await stRes.json();
        setStatus(st);
      }
      if (acRes.ok) {
        const data = await acRes.json();
        const list: MailAccount[] = data.accounts || [];
        setAccounts(list);
        if (list.length > 0 && guideDomain === 'yourdomain.com') {
          setGuideDomain(list[0].domain);
        }
      }
    } catch {
      setError('Failed to load email server status');
    }
  };

  const loadDNS = async (domain: string) => {
    const res = await apiFetch(`/api/v1/mail/dns?domain=${encodeURIComponent(domain)}`);
    if (res.ok) {
      const data = await res.json();
      setDnsRecords(data.records || []);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  useEffect(() => {
    if (activeTab === 'setup') {
      loadDNS(guideDomain);
    }
  }, [activeTab, guideDomain]);

  const copyText = (key: string, text: string) => {
    navigator.clipboard?.writeText(text);
    setCopiedKey(key);
    setTimeout(() => setCopiedKey(null), 1500);
  };

  const resyncMail = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/mail/sync', { method: 'POST' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice('Postfix and Dovecot configurations resynced.');
        loadData();
      } else {
        setError(data.error || 'Failed to resync mail configs');
      }
    } finally {
      setBusy(false);
    }
  };

  const installMailStack = async () => {
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/mail/install', { method: 'POST' });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice('Postfix + Dovecot installation started in background.');
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to start mail server install');
      }
    } finally {
      setBusy(false);
    }
  };

  const submitMailSSL = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/mail/ssl', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ mail_host: sslMailHost.trim(), email: sslEmail.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice(`Issuing Let's Encrypt SSL for ${sslMailHost.trim()} and binding it to Postfix & Dovecot...`);
        setShowSSLModal(false);
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to start Mail SSL issuance');
      }
    } finally {
      setBusy(false);
    }
  };

  const openWebmailModal = () => {
    const d = guideDomain !== 'yourdomain.com' ? guideDomain : (accounts[0]?.domain || '');
    setWebmailDomainInput(d ? `webmail.${d}` : '');
    setWebmailMailHost(status?.mail_ssl_host || (d ? `mail.${d}` : 'host.docker.internal'));
    setShowWebmailModal(true);
  };

  const deployRoundcube = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    setNotice(null);
    try {
      const res = await apiFetch('/api/v1/mail/roundcube/deploy', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          mail_host: webmailMailHost.trim() || 'host.docker.internal',
          webmail_domain: webmailDomainInput.trim(),
        }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        setNotice(`Deploying Roundcube Webmail${webmailDomainInput.trim() ? ` at https://${webmailDomainInput.trim()}` : ''}...`);
        setShowWebmailModal(false);
        onJobStarted?.();
      } else {
        setError(data.error || 'Failed to deploy Roundcube');
      }
    } finally {
      setBusy(false);
    }
  };

  const createAccount = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setNotice(null);
    const res = await apiFetch('/api/v1/mail/accounts', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({
        email: newEmail.trim(),
        password: newPassword,
        quota_mb: parseInt(newQuota, 10) || 1024,
      }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setNotice(`Created email account ${data.account?.email || newEmail}`);
      setNewEmail('');
      setNewPassword('');
      loadData();
    } else {
      setError(data.error || 'Failed to create email account');
    }
  };

  const submitPasswordReset = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pwTarget) return;
    setError(null);
    const res = await apiFetch(`/api/v1/mail/accounts/${pwTarget.id}/password`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ password: resetPw }),
    });
    const data = await res.json().catch(() => ({}));
    if (res.ok) {
      setNotice(`Updated password for ${pwTarget.email}`);
      setPwTarget(null);
      setResetPw('');
    } else {
      setError(data.error || 'Failed to update password');
    }
  };

  const confirmDelete = async () => {
    if (!deleteTarget) return;
    setError(null);
    const res = await apiFetch(`/api/v1/mail/accounts/${deleteTarget.id}`, { method: 'DELETE' });
    if (res.ok) {
      setNotice(`Deleted email account ${deleteTarget.email}`);
      setDeleteTarget(null);
      loadData();
    } else {
      const data = await res.json().catch(() => ({}));
      setError(data.error || 'Failed to delete email account');
    }
  };

  const mailHost = `mail.${guideDomain || 'yourdomain.com'}`;
  const sampleEmail = accounts.find((a) => a.domain === guideDomain)?.email || `info@${guideDomain || 'yourdomain.com'}`;

  const nodeSnippet = `import nodemailer from 'nodemailer';
const transporter = nodemailer.createTransport({
  host: '${mailHost}',
  port: 587, // or 465 with secure: true
  secure: false,
  auth: {
    user: '${sampleEmail}',
    pass: 'YOUR_MAILBOX_PASSWORD',
  },
});`;

  const phpSnippet = `$mail->isSMTP();
$mail->Host       = '${mailHost}';
$mail->SMTPAuth   = true;
$mail->Username   = '${sampleEmail}';
$mail->Password   = 'YOUR_MAILBOX_PASSWORD';
$mail->SMTPSecure = PHPMailer::ENCRYPTION_STARTTLS;
$mail->Port       = 587;`;

  const pythonSnippet = `import smtplib
with smtplib.SMTP('${mailHost}', 587) as server:
    server.starttls()
    server.login('${sampleEmail}', 'YOUR_MAILBOX_PASSWORD')
    server.sendmail('${sampleEmail}', 'to@example.com', 'Subject: Test\\n\\nHello!')`;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-semibold text-white flex items-center gap-2">
            <Mail className="w-5 h-5 text-indigo-400" />
            <span>Email Hosting (Postfix + Dovecot + Roundcube)</span>
          </h1>
          <p className="text-xs text-slate-400 mt-1">
            Create email accounts, launch Roundcube Webmail, and copy SMTP / IMAP / POP3 settings for external websites &amp; mail apps.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button onClick={loadData} className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs">
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Refresh</span>
          </button>
          <button onClick={resyncMail} disabled={busy} className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-indigo-300 text-xs">
            <RefreshCw className="w-3.5 h-3.5" />
            <span>Resync</span>
          </button>
          {status && (!status.postfix_installed || !status.dovecot_installed) && (
            <button onClick={installMailStack} disabled={busy} className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-white text-xs font-medium">
              <Server className="w-3.5 h-3.5" />
              <span>Install Postfix + Dovecot</span>
            </button>
          )}
          <button
            onClick={() => {
              const d = guideDomain !== 'yourdomain.com' ? guideDomain : (accounts[0]?.domain || '');
              setSslMailHost(status?.mail_ssl_host || (d ? `mail.${d}` : ''));
              setSslEmail(d ? `admin@${d}` : '');
              setShowSSLModal(true);
            }}
            disabled={busy}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-50 text-emerald-300 text-xs font-medium"
          >
            <CheckCircle2 className="w-3.5 h-3.5" />
            <span>Mail SSL</span>
          </button>
          {status?.roundcube_running && status?.webmail_url && (
            <a
              href={status.webmail_url}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-white text-xs font-medium"
            >
              <ExternalLink className="w-3.5 h-3.5" />
              <span>Open Webmail</span>
            </a>
          )}
          <button onClick={openWebmailModal} disabled={busy} className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white text-xs font-medium">
            <ExternalLink className="w-3.5 h-3.5" />
            <span>{status?.roundcube_running ? 'Configure Webmail' : 'Deploy Roundcube Webmail'}</span>
          </button>
        </div>
      </div>

      {notice && (
        <div className="p-3 rounded-lg bg-emerald-950/60 border border-emerald-700/50 text-emerald-200 text-xs flex justify-between items-center">
          <span>{notice}</span>
          <button onClick={() => setNotice(null)}><X className="w-3.5 h-3.5" /></button>
        </div>
      )}
      {error && (
        <div className="p-3 rounded-lg bg-red-950/60 border border-red-700/50 text-red-200 text-xs flex justify-between items-center">
          <span>{error}</span>
          <button onClick={() => setError(null)}><X className="w-3.5 h-3.5" /></button>
        </div>
      )}

      <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Postfix (SMTP)</div>
          <div className="text-sm font-semibold mt-1 flex items-center gap-1.5">
            {status?.postfix_active ? <><CheckCircle2 className="w-4 h-4 text-emerald-400" /><span className="text-emerald-300">Running</span></> : <><AlertTriangle className="w-4 h-4 text-amber-400" /><span className="text-amber-300">{status?.postfix_installed ? 'Stopped' : 'Not installed'}</span></>}
          </div>
          <div className="text-[11px] text-slate-500 mt-1">Ports 25, 587 (STARTTLS), 465 (SSL)</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Dovecot (IMAP / POP3)</div>
          <div className="text-sm font-semibold mt-1 flex items-center gap-1.5">
            {status?.dovecot_active ? <><CheckCircle2 className="w-4 h-4 text-emerald-400" /><span className="text-emerald-300">Running</span></> : <><AlertTriangle className="w-4 h-4 text-amber-400" /><span className="text-amber-300">{status?.dovecot_installed ? 'Stopped' : 'Not installed'}</span></>}
          </div>
          <div className="text-[11px] text-slate-500 mt-1">Ports 993 (IMAP SSL), 995 (POP3 SSL)</div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Roundcube Webmail</div>
          <div className="text-sm font-semibold mt-1 flex items-center gap-1.5">
            {status?.roundcube_running ? <><CheckCircle2 className="w-4 h-4 text-emerald-400" /><span className="text-emerald-300">Running</span></> : <span className="text-slate-400">Not deployed</span>}
          </div>
          <div className="text-[11px] text-slate-500 mt-1 truncate">
            {status?.webmail_url ? (
              <a href={status.webmail_url} target="_blank" rel="noopener noreferrer" className="text-indigo-400 hover:underline">
                {status.webmail_url}
              </a>
            ) : (
              `Local upstream: 127.0.0.1:${status?.roundcube_port || '8090'}`
            )}
          </div>
        </div>
        <div className="bg-slate-900 border border-slate-800 rounded-xl p-4">
          <div className="text-xs text-slate-400">Email Accounts</div>
          <div className="text-xl font-bold text-white mt-1">{status?.account_count ?? 0}</div>
          <div className="text-[11px] text-slate-500 mt-1">
            {status?.domain_count ?? 0} domain(s)
            {(status?.pending_delete_count ?? 0) > 0 ? ` · ${status?.pending_delete_count} pending delete` : ''}
          </div>
          <div className="text-[10px] mt-1.5 flex flex-wrap gap-1.5">
            <span className={status?.crowdsec_mail_active ? 'text-emerald-400' : 'text-amber-400'}>
              CrowdSec Mail: {status?.crowdsec_mail_active ? 'active' : 'not ready'}
            </span>
            <span className="text-slate-600">·</span>
            <span className={status?.firewall_active ? 'text-emerald-400' : 'text-slate-400'}>
              FW: {status?.firewall_backend || 'none'} ({status?.firewall_active ? 'on' : 'off'})
            </span>
          </div>
        </div>
      </div>

      <div className="flex gap-2 border-b border-slate-800">
        <button
          onClick={() => setActiveTab('accounts')}
          className={`px-4 py-2 text-xs font-medium border-b-2 transition ${activeTab === 'accounts' ? 'border-indigo-500 text-indigo-300' : 'border-transparent text-slate-400 hover:text-white'}`}
        >
          Email Accounts
        </button>
        <button
          onClick={() => setActiveTab('setup')}
          className={`px-4 py-2 text-xs font-medium border-b-2 transition flex items-center gap-1.5 ${activeTab === 'setup' ? 'border-indigo-500 text-indigo-300' : 'border-transparent text-slate-400 hover:text-white'}`}
        >
          <BookOpen className="w-3.5 h-3.5" />
          <span>SMTP / IMAP / POP3 Setup Help</span>
        </button>
      </div>

      {activeTab === 'accounts' ? (
        <div className="space-y-4">
          <form onSubmit={createAccount} className="bg-slate-900 border border-slate-800 rounded-xl p-4 grid grid-cols-1 md:grid-cols-4 gap-3 text-xs items-end">
            <div>
              <label className="block text-slate-400 mb-1">Email Address</label>
              <input
                type="email"
                required
                value={newEmail}
                onChange={(e) => setNewEmail(e.target.value)}
                placeholder="info@yourdomain.com"
                className="w-full p-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Password (min 8 chars)</label>
              <input
                type="password"
                required
                minLength={8}
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="Strong password"
                className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Quota (MB)</label>
              <input
                type="number"
                min={64}
                max={102400}
                value={newQuota}
                onChange={(e) => setNewQuota(e.target.value)}
                className="w-full p-2 rounded bg-slate-950 border border-slate-800 text-white"
              />
            </div>
            <button type="submit" className="inline-flex items-center justify-center gap-1.5 px-4 py-2 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
              <Plus className="w-3.5 h-3.5" />
              <span>Create Email ID</span>
            </button>
          </form>

          <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
            <table className="w-full text-left text-xs">
              <thead className="bg-slate-950/60 text-slate-400">
                <tr>
                  <th className="py-2.5 px-4">Email Address</th>
                  <th className="py-2.5 px-4">Domain</th>
                  <th className="py-2.5 px-4">Quota</th>
                  <th className="py-2.5 px-4">Status</th>
                  <th className="py-2.5 px-4 text-right">Actions</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {accounts.length === 0 ? (
                  <tr>
                    <td colSpan={5} className="py-8 text-center text-slate-500">
                      No email accounts created yet. Create one above to get started.
                    </td>
                  </tr>
                ) : (
                  accounts.map((acc) => (
                    <tr key={acc.id} className="hover:bg-slate-800/40">
                      <td className="py-3 px-4 font-mono text-white">{acc.email}</td>
                      <td className="py-3 px-4 text-slate-300">{acc.domain}</td>
                      <td className="py-3 px-4 text-slate-400">{acc.quota_mb} MB</td>
                      <td className="py-3 px-4">
                        <span className={`px-2 py-0.5 rounded border ${acc.status === 'deleting' ? 'bg-amber-950 text-amber-300 border-amber-800/60' : 'bg-emerald-950 text-emerald-300 border-emerald-800/60'}`}>
                          {acc.status}
                        </span>
                      </td>
                      <td className="py-3 px-4 text-right">
                        <div className="inline-flex items-center gap-1.5">
                          <button
                            onClick={() => { setGuideDomain(acc.domain); setActiveTab('setup'); }}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-indigo-300"
                          >
                            <BookOpen className="w-3 h-3" />
                            <span>SMTP Info</span>
                          </button>
                          <button
                            onClick={() => { setPwTarget(acc); setResetPw(''); }}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded bg-slate-800 hover:bg-slate-700 text-slate-200"
                          >
                            <KeyRound className="w-3 h-3" />
                            <span>Password</span>
                          </button>
                          <button
                            onClick={() => setDeleteTarget(acc)}
                            className="inline-flex items-center gap-1 px-2 py-1 rounded bg-red-950/60 hover:bg-red-900/70 text-red-300"
                          >
                            <Trash2 className="w-3 h-3" />
                            <span>Delete</span>
                          </button>
                        </div>
                      </td>
                    </tr>
                  ))
                )}
              </tbody>
            </table>
          </div>
        </div>
      ) : (
        <div className="space-y-4 text-xs">
          <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap items-center justify-between gap-3">
            <div>
              <h2 className="text-sm font-semibold text-white">External Mail Client &amp; Website SMTP Settings</h2>
              <p className="text-slate-400 mt-0.5">Use these settings in WordPress, Node.js, PHP, Python, Outlook, Thunderbird, or Apple Mail.</p>
            </div>
            <input
              value={guideDomain}
              onChange={(e) => setGuideDomain(e.target.value)}
              placeholder="yourdomain.com"
              className="px-3 py-1.5 rounded bg-slate-950 border border-slate-800 font-mono text-white w-52"
            />
          </div>

          <div className="grid grid-cols-1 md:grid-cols-3 gap-3">
            <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-1.5">
              <div className="text-emerald-300 font-semibold">Outgoing Server (SMTP)</div>
              <div>Host: <code className="text-white">{mailHost}</code></div>
              <div>Port: <code className="text-white">587</code> (STARTTLS) or <code className="text-white">465</code> (SSL/TLS)</div>
              <div>Auth: <code className="text-white">Normal Password</code></div>
              <div>Username: <code className="text-white">{sampleEmail}</code></div>
            </div>
            <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-1.5">
              <div className="text-indigo-300 font-semibold">Incoming Server (IMAP — Recommended)</div>
              <div>Host: <code className="text-white">{mailHost}</code></div>
              <div>Port: <code className="text-white">993</code> (SSL/TLS)</div>
              <div>Auth: <code className="text-white">Normal Password</code></div>
              <div>Username: <code className="text-white">{sampleEmail}</code></div>
            </div>
            <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 space-y-1.5">
              <div className="text-amber-300 font-semibold">Incoming Server (POP3)</div>
              <div>Host: <code className="text-white">{mailHost}</code></div>
              <div>Port: <code className="text-white">995</code> (SSL/TLS)</div>
              <div>Auth: <code className="text-white">Normal Password</code></div>
              <div>Username: <code className="text-white">{sampleEmail}</code></div>
            </div>
          </div>

          <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
            <div className="p-3 border-b border-slate-800 text-white font-semibold">Required DNS Records (for Gmail/Outlook Deliverability)</div>
            <table className="w-full text-left">
              <thead className="bg-slate-950/60 text-slate-400">
                <tr>
                  <th className="py-2 px-3">Type</th>
                  <th className="py-2 px-3">Host</th>
                  <th className="py-2 px-3">Value</th>
                  <th className="py-2 px-3">Priority</th>
                  <th className="py-2 px-3">Purpose</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {dnsRecords.map((r, i) => (
                  <tr key={i}>
                    <td className="py-2 px-3 font-mono text-indigo-300">{r.type}</td>
                    <td className="py-2 px-3 font-mono text-white">{r.host}</td>
                    <td className="py-2 px-3 font-mono text-slate-300 break-all">{r.value}</td>
                    <td className="py-2 px-3 text-slate-400">{r.priority || '-'}</td>
                    <td className="py-2 px-3 text-slate-400">{r.purpose}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>

          <div className="grid grid-cols-1 lg:grid-cols-3 gap-3">
            {[
              { key: 'node', title: 'Node.js (Nodemailer)', code: nodeSnippet },
              { key: 'php', title: 'PHP (PHPMailer / WordPress)', code: phpSnippet },
              { key: 'python', title: 'Python (smtplib)', code: pythonSnippet },
            ].map((snip) => (
              <div key={snip.key} className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
                <div className="px-3 py-2 border-b border-slate-800 flex items-center justify-between text-white font-medium">
                  <span>{snip.title}</span>
                  <button onClick={() => copyText(snip.key, snip.code)} className="inline-flex items-center gap-1 text-[11px] text-indigo-300 hover:text-indigo-200">
                    <Copy className="w-3 h-3" />
                    <span>{copiedKey === snip.key ? 'Copied!' : 'Copy'}</span>
                  </button>
                </div>
                <pre className="p-3 text-[11px] font-mono text-slate-300 overflow-x-auto bg-slate-950">{snip.code}</pre>
              </div>
            ))}
          </div>

          <div className="bg-slate-900 border border-slate-800 rounded-xl p-4 text-slate-300 space-y-1">
            <div className="text-white font-semibold">Roundcube Webmail Setup</div>
            <p>1. Click <strong>Deploy Roundcube Webmail</strong> above to start the container on <code className="text-indigo-300">127.0.0.1:8090</code>.</p>
            <p>2. Go to <strong>Websites &amp; Proxy</strong> and map a domain (e.g. <code className="text-indigo-300">webmail.{guideDomain}</code>) to upstream <code className="text-indigo-300">127.0.0.1:8090</code> (Caddy Auto-SSL).</p>
            <p>3. Sign in using your full email address and password created under <strong>Email Accounts</strong>.</p>
            <p className="text-amber-300/90 pt-1">Cloud Firewall note: ensure TCP ports <strong>25, 465, 587, 993, 995</strong> are allowed in your cloud provider firewall (e.g., AWS Lightsail / EC2 Security Group).</p>
          </div>
        </div>
      )}

      {pwTarget && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={submitPasswordReset} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold">
              <span>Reset Password — {pwTarget.email}</span>
              <button type="button" onClick={() => setPwTarget(null)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>
            <input
              type="password"
              required
              minLength={8}
              value={resetPw}
              onChange={(e) => setResetPw(e.target.value)}
              placeholder="New password (min 8 characters)"
              className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 text-white"
            />
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setPwTarget(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button type="submit" className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium">Update Password</button>
            </div>
          </form>
        </div>
      )}

      {deleteTarget && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="text-white font-semibold">Delete Email Account?</div>
            <p className="text-slate-300">
              Permanently delete <strong className="text-white font-mono">{deleteTarget.email}</strong> and its mailbox files under <code className="text-slate-400">/var/vmail</code>?
            </p>
            <div className="flex justify-end gap-2">
              <button onClick={() => setDeleteTarget(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button onClick={confirmDelete} className="px-4 py-1.5 rounded bg-red-600 hover:bg-red-500 text-white font-medium">Delete Mailbox</button>
            </div>
          </div>
        </div>
      )}

      {showSSLModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={submitMailSSL} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold">
              <span>Issue &amp; Bind Mail SSL (Let&apos;s Encrypt)</span>
              <button type="button" onClick={() => setShowSSLModal(false)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>
            <p className="text-slate-400">
              Automatically issues a trusted Let&apos;s Encrypt certificate for your mail hostname and binds it to both Postfix (SMTP 587/465) and Dovecot (IMAP 993 / POP3 995).
            </p>
            <div>
              <label className="block text-slate-400 mb-1">Mail Hostname</label>
              <input
                required
                value={sslMailHost}
                onChange={(e) => setSslMailHost(e.target.value)}
                placeholder="mail.yourdomain.com"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Admin Email (for Let&apos;s Encrypt notices)</label>
              <input
                type="email"
                required
                value={sslEmail}
                onChange={(e) => setSslEmail(e.target.value)}
                placeholder="admin@yourdomain.com"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setShowSSLModal(false)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button type="submit" disabled={busy} className="px-4 py-1.5 rounded bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 text-white font-medium">Issue &amp; Apply SSL</button>
            </div>
          </form>
        </div>
      )}

      {showWebmailModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form onSubmit={deployRoundcube} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold">
              <span>Deploy &amp; Map Roundcube Webmail</span>
              <button type="button" onClick={() => setShowWebmailModal(false)} className="text-slate-400 hover:text-white"><X className="w-4 h-4" /></button>
            </div>
            <p className="text-slate-400">
              Deploys Roundcube Webmail and automatically maps an HTTPS Caddy Auto-SSL domain so you can click <strong>Open Webmail</strong> directly from this panel.
            </p>
            <div>
              <label className="block text-slate-400 mb-1">Webmail Domain (Auto-SSL)</label>
              <input
                required
                value={webmailDomainInput}
                onChange={(e) => setWebmailDomainInput(e.target.value)}
                placeholder="webmail.yourdomain.com"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Mail Server Hostname (IMAP/SMTP)</label>
              <input
                value={webmailMailHost}
                onChange={(e) => setWebmailMailHost(e.target.value)}
                placeholder="mail.yourdomain.com"
                className="w-full p-2.5 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setShowWebmailModal(false)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">Cancel</button>
              <button type="submit" disabled={busy} className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-white font-medium">Deploy &amp; Enable HTTPS</button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}
