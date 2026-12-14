import React, { useEffect, useState } from 'react';
import { CheckCircle2, Image, Palette, RotateCcw, Save, Trash2, Upload } from 'lucide-react';
import { apiFetch } from '../lib/api';

export interface BrandConfig {
  enabled: boolean;
  title: string;
  login_bg_color: string;
  has_logo: boolean;
  has_favicon: boolean;
  logo_url?: string;
  favicon_url?: string;
}

export function CustomBrandView({ onBrandUpdated }: { onBrandUpdated?: () => void }) {
  const [brand, setBrand] = useState<BrandConfig>({
    enabled: false,
    title: 'VidexPulse Control Panel',
    login_bg_color: '#020617',
    has_logo: false,
    has_favicon: false,
  });
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState('');
  const [err, setErr] = useState('');
  const [cacheBust, setCacheBust] = useState(Date.now());

  const loadBrand = async () => {
    const res = await apiFetch('/api/v1/brand');
    if (res.ok) {
      setBrand(await res.json());
    }
  };

  useEffect(() => {
    loadBrand();
  }, []);

  const saveSettings = async (e: React.FormEvent) => {
    e.preventDefault();
    setSaving(true);
    setMsg('');
    setErr('');
    try {
      const res = await apiFetch('/api/v1/brand', {
        method: 'PUT',
        body: JSON.stringify({
          enabled: brand.enabled,
          title: brand.title,
          login_bg_color: brand.login_bg_color,
        }),
      });
      const data = await res.json();
      if (res.ok) {
        setMsg('Custom brand settings saved.');
        onBrandUpdated?.();
      } else {
        setErr(data.error || 'Failed to save brand settings');
      }
    } finally {
      setSaving(false);
    }
  };

  const uploadAsset = async (kind: 'logo' | 'favicon', file: File | undefined) => {
    if (!file) return;
    setMsg('');
    setErr('');
    const fd = new FormData();
    fd.append('kind', kind);
    fd.append('file', file);
    const res = await apiFetch('/api/v1/brand/upload', { method: 'POST', body: fd });
    const data = await res.json();
    if (res.ok) {
      setCacheBust(Date.now());
      setMsg(`Uploaded custom ${kind}.`);
      await loadBrand();
      onBrandUpdated?.();
    } else {
      setErr(data.error || `Failed to upload ${kind}`);
    }
  };

  const deleteAsset = async (kind: 'logo' | 'favicon') => {
    if (!window.confirm(`Remove custom ${kind} and revert to default?`)) return;
    const res = await apiFetch(`/api/v1/brand/asset/${kind}`, { method: 'DELETE' });
    if (res.ok) {
      setCacheBust(Date.now());
      setMsg(`Removed custom ${kind}.`);
      await loadBrand();
      onBrandUpdated?.();
    }
  };

  return (
    <div className="space-y-6 max-w-3xl">
      <div>
        <h2 className="text-xl font-semibold text-white flex items-center gap-2">
          <Palette className="w-5 h-5 text-indigo-400" />
          <span>Custom Brand</span>
        </h2>
        <p className="text-xs text-slate-400">
          Customize your panel title, logo, favicon, and login screen background color. When disabled or unset, the default VidexPulse branding is displayed.
        </p>
      </div>

      <form onSubmit={saveSettings} className="bg-slate-900 border border-slate-800 rounded-xl p-6 space-y-5 text-xs">
        <label className="flex items-center justify-between p-3.5 rounded-lg bg-slate-950 border border-slate-800 cursor-pointer">
          <div>
            <div className="font-semibold text-white">Enable Custom Branding</div>
            <div className="text-[11px] text-slate-400">
              When disabled, the default VidexPulse logo, title, and login theme are shown.
            </div>
          </div>
          <input
            type="checkbox"
            checked={brand.enabled}
            onChange={(e) => setBrand({ ...brand, enabled: e.target.checked })}
            className="w-4 h-4 accent-indigo-500"
          />
        </label>

        <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div>
            <label className="block text-slate-400 mb-1">Custom Panel Title</label>
            <input
              type="text"
              value={brand.title}
              onChange={(e) => setBrand({ ...brand, title: e.target.value })}
              placeholder="VidexPulse Control Panel"
              className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
            />
          </div>

          <div>
            <label className="block text-slate-400 mb-1">Login Screen Background Color</label>
            <div className="flex items-center gap-2">
              <input
                type="color"
                value={brand.login_bg_color || '#020617'}
                onChange={(e) => setBrand({ ...brand, login_bg_color: e.target.value })}
                className="h-9 w-12 rounded bg-slate-950 border border-slate-800 cursor-pointer"
              />
              <input
                type="text"
                value={brand.login_bg_color}
                onChange={(e) => setBrand({ ...brand, login_bg_color: e.target.value })}
                placeholder="#020617"
                className="flex-1 px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 font-mono text-white"
              />
              <button
                type="button"
                onClick={() => setBrand({ ...brand, login_bg_color: '#020617' })}
                title="Reset to default"
                className="p-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-slate-300"
              >
                <RotateCcw className="w-3.5 h-3.5" />
              </button>
            </div>
          </div>
        </div>

        {/* Logo & Favicon Uploads */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-4 pt-2 border-t border-slate-800">
          <div className="bg-slate-950 border border-slate-800 rounded-lg p-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-white flex items-center gap-1.5">
                <Image className="w-4 h-4 text-indigo-400" />
                <span>Custom Logo</span>
              </span>
              {brand.has_logo && (
                <button
                  type="button"
                  onClick={() => deleteAsset('logo')}
                  className="inline-flex items-center gap-1 text-rose-400 hover:text-rose-300 text-[11px]"
                >
                  <Trash2 className="w-3 h-3" />
                  <span>Remove</span>
                </button>
              )}
            </div>
            <div className="h-14 rounded-lg bg-slate-900 border border-slate-800 flex items-center justify-center px-3">
              {brand.has_logo ? (
                <img src={`/api/v1/brand/logo?t=${cacheBust}`} alt="Custom Logo" className="max-h-10 w-auto object-contain" />
              ) : (
                <span className="text-slate-500">Default VP badge will be shown</span>
              )}
            </div>
            <label className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-white cursor-pointer">
              <Upload className="w-3.5 h-3.5" />
              <span>Upload Logo (PNG/SVG/WebP)</span>
              <input
                type="file"
                accept=".png,.jpg,.jpeg,.webp,.svg"
                onChange={(e) => {
                  uploadAsset('logo', e.target.files?.[0]);
                  e.target.value = '';
                }}
                className="hidden"
              />
            </label>
          </div>

          <div className="bg-slate-950 border border-slate-800 rounded-lg p-4 space-y-3">
            <div className="flex items-center justify-between">
              <span className="font-semibold text-white flex items-center gap-1.5">
                <Image className="w-4 h-4 text-emerald-400" />
                <span>Custom Favicon</span>
              </span>
              {brand.has_favicon && (
                <button
                  type="button"
                  onClick={() => deleteAsset('favicon')}
                  className="inline-flex items-center gap-1 text-rose-400 hover:text-rose-300 text-[11px]"
                >
                  <Trash2 className="w-3 h-3" />
                  <span>Remove</span>
                </button>
              )}
            </div>
            <div className="h-14 rounded-lg bg-slate-900 border border-slate-800 flex items-center justify-center px-3">
              {brand.has_favicon ? (
                <img src={`/api/v1/brand/favicon?t=${cacheBust}`} alt="Custom Favicon" className="h-8 w-8 object-contain" />
              ) : (
                <span className="text-slate-500">Default favicon</span>
              )}
            </div>
            <label className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-white cursor-pointer">
              <Upload className="w-3.5 h-3.5" />
              <span>Upload Favicon (ICO/PNG/SVG)</span>
              <input
                type="file"
                accept=".ico,.png,.svg"
                onChange={(e) => {
                  uploadAsset('favicon', e.target.files?.[0]);
                  e.target.value = '';
                }}
                className="hidden"
              />
            </label>
          </div>
        </div>

        <button
          type="submit"
          disabled={saving}
          className="inline-flex items-center gap-2 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium disabled:opacity-50"
        >
          <Save className="w-3.5 h-3.5" />
          <span>{saving ? 'Saving...' : 'Save Branding'}</span>
        </button>

        {msg && (
          <div className="flex items-center gap-2 text-emerald-300">
            <CheckCircle2 className="w-4 h-4" />
            <span>{msg}</span>
          </div>
        )}
        {err && <p className="text-rose-400">{err}</p>}
      </form>
    </div>
  );
}
