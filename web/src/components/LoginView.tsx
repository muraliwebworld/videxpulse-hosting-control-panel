import React, { useEffect, useState } from 'react';
import { Lock, ShieldAlert, ShieldCheck, Terminal, KeyRound } from 'lucide-react';
import { QRCodeSVG } from 'qrcode.react';
import type { BrandConfig } from './CustomBrandView';

interface LoginViewProps {
  onSuccess: (token: string, username: string) => void;
  brand?: BrandConfig | null;
}

type AuthStep = 'credentials' | 'setup_2fa' | 'verify_2fa';

export function LoginView({ onSuccess, brand: initialBrand }: LoginViewProps) {
  const [brand, setBrand] = useState<BrandConfig | null>(initialBrand || null);
  const [step, setStep] = useState<AuthStep>('credentials');
  const [username, setUsername] = useState('admin');
  const [password, setPassword] = useState('');
  const [tempToken, setTempToken] = useState('');
  const [totpSecret, setTotpSecret] = useState('');
  const [otpauthURL, setOtpauthURL] = useState('');
  const [code, setCode] = useState('');
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (initialBrand) {
      setBrand(initialBrand);
      return;
    }
    fetch('/api/v1/brand')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => d && setBrand(d))
      .catch(() => {});
  }, [initialBrand]);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);

    try {
      const res = await fetch('/api/v1/auth/login', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ username, password }),
      });
      const data = await res.json();

      if (!res.ok) {
        setError(data.error || 'Authentication failed');
        return;
      }

      if (data.requires_2fa_setup) {
        setTempToken(data.temp_token);
        setTotpSecret(data.secret);
        setOtpauthURL(data.otpauth_url);
        setStep('setup_2fa');
        return;
      }

      if (data.requires_2fa) {
        setTempToken(data.temp_token);
        setStep('verify_2fa');
        return;
      }

      localStorage.setItem('vxpanel_token', data.token);
      onSuccess(data.token, data.user.username);
    } catch {
      setError('Unable to reach VXPanel daemon.');
    } finally {
      setLoading(false);
    }
  };

  const handleVerify2FA = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);
    setError(null);

    try {
      const res = await fetch('/api/v1/auth/2fa/verify', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ temp_token: tempToken, code }),
      });
      const data = await res.json();

      if (!res.ok) {
        setError(data.error || '2FA verification failed');
        return;
      }

      localStorage.setItem('vxpanel_token', data.token);
      onSuccess(data.token, data.user.username);
    } catch {
      setError('Unable to reach VXPanel daemon.');
    } finally {
      setLoading(false);
    }
  };

  const customActive = Boolean(brand?.enabled);
  const bgStyle = customActive && brand?.login_bg_color ? { backgroundColor: brand.login_bg_color } : undefined;
  const brandTitle = customActive && brand?.title ? brand.title : 'VidexPulse';

  return (
    <div className="min-h-screen flex items-center justify-center bg-slate-950 px-4" style={bgStyle}>
      <div className="w-full max-w-sm bg-slate-900 border border-slate-800 rounded-2xl p-6 space-y-6 shadow-xl">
        <div className="flex flex-col items-center text-center space-y-1.5">
          {customActive && brand?.has_logo ? (
            <img src="/api/v1/brand/logo" alt={brandTitle} className="h-12 w-auto object-contain mb-1" />
          ) : (
            <div className="h-12 w-12 rounded-xl bg-indigo-600 flex items-center justify-center font-bold text-white text-lg mb-1">
              VP
            </div>
          )}
          <h1 className="text-xl font-bold text-white tracking-wider">{brandTitle}</h1>
          <p className="text-xs text-slate-400">Web hosting control panel</p>
        </div>

        {step === 'credentials' && (
          <form onSubmit={handleLogin} className="space-y-4">
            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1.5">Username</label>
              <input
                type="text"
                required
                autoComplete="username"
                value={username}
                onChange={(e) => setUsername(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-indigo-500"
              />
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1.5">Password</label>
              <input
                type="password"
                required
                autoComplete="current-password"
                placeholder="••••••••••••••••"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
                className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-indigo-500"
              />
            </div>

            {error && (
              <div className="flex items-center gap-2 text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-lg px-3 py-2">
                <ShieldAlert className="w-4 h-4 shrink-0" />
                <span>{error}</span>
              </div>
            )}

            <button
              type="submit"
              disabled={loading}
              className="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-sm font-medium text-white transition"
            >
              <Lock className="w-4 h-4" />
              <span>{loading ? 'Signing in...' : 'Sign In to Server'}</span>
            </button>
          </form>
        )}

        {step === 'setup_2fa' && (
          <form onSubmit={handleVerify2FA} className="space-y-4">
            <div className="bg-indigo-500/10 border border-indigo-500/30 rounded-xl p-3 text-xs text-indigo-200 space-y-1">
              <div className="flex items-center gap-1.5 font-semibold text-indigo-300">
                <ShieldCheck className="w-4 h-4" />
                <span>Mandatory 2FA Setup Required</span>
              </div>
              <p className="text-[11px] text-slate-300">
                Scan this QR code with Google Authenticator, Authy, or 1Password, then enter the 6-digit code.
              </p>
            </div>

            <div className="flex justify-center bg-white p-3 rounded-xl w-fit mx-auto">
              <QRCodeSVG value={otpauthURL} size={156} />
            </div>

            <div className="text-center">
              <p className="text-[11px] text-slate-400">Manual Secret Key:</p>
              <code className="text-xs font-mono text-indigo-300 bg-slate-950 px-2.5 py-1 rounded border border-slate-800 select-all">
                {totpSecret}
              </code>
            </div>

            <div>
              <label className="block text-xs font-medium text-slate-400 mb-1.5">6-Digit Authenticator Code</label>
              <input
                type="text"
                inputMode="numeric"
                pattern="[0-9]{6}"
                maxLength={6}
                required
                placeholder="123456"
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
                className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-center font-mono text-base tracking-widest text-white focus:outline-none focus:border-indigo-500"
              />
            </div>

            {error && (
              <div className="flex items-center gap-2 text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-lg px-3 py-2">
                <ShieldAlert className="w-4 h-4 shrink-0" />
                <span>{error}</span>
              </div>
            )}

            <button
              type="submit"
              disabled={loading || code.length !== 6}
              className="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-sm font-medium text-white transition"
            >
              <KeyRound className="w-4 h-4" />
              <span>{loading ? 'Verifying...' : 'Activate 2FA & Sign In'}</span>
            </button>
          </form>
        )}

        {step === 'verify_2fa' && (
          <form onSubmit={handleVerify2FA} className="space-y-4">
            <div className="text-xs text-slate-300 text-center">
              Enter the 6-digit 2FA code from your authenticator app for <strong className="text-white">{username}</strong>.
            </div>

            <div>
              <input
                type="text"
                inputMode="numeric"
                pattern="[0-9]{6}"
                maxLength={6}
                required
                autoFocus
                placeholder="000000"
                value={code}
                onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
                className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-center font-mono text-lg tracking-widest text-white focus:outline-none focus:border-indigo-500"
              />
            </div>

            {error && (
              <div className="flex items-center gap-2 text-xs text-rose-400 bg-rose-500/10 border border-rose-500/30 rounded-lg px-3 py-2">
                <ShieldAlert className="w-4 h-4 shrink-0" />
                <span>{error}</span>
              </div>
            )}

            <button
              type="submit"
              disabled={loading || code.length !== 6}
              className="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-50 text-sm font-medium text-white transition"
            >
              <KeyRound className="w-4 h-4" />
              <span>{loading ? 'Verifying...' : 'Verify 2FA Code'}</span>
            </button>

            <button
              type="button"
              onClick={() => {
                setStep('credentials');
                setCode('');
                setError(null);
              }}
              className="w-full text-xs text-slate-400 hover:text-white"
            >
              Back to Login
            </button>
          </form>
        )}

        <div className="pt-3 border-t border-slate-800/80 flex items-center gap-2 text-[11px] text-slate-500">
          <Terminal className="w-3.5 h-3.5 shrink-0 text-slate-400" />
          <span>
            Forgot password? Run <code className="text-slate-300">sudo vxpanel reset-password &apos;pass&apos;</code>
          </span>
        </div>
      </div>
    </div>
  );
}
