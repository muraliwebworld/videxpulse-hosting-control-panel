import React, { useEffect, useState } from 'react';
import {
  ArrowUp,
  FileCode,
  FilePlus,
  Folder,
  Save,
  Upload,
  CheckCircle2,
  AlertCircle,
} from 'lucide-react';
import { apiFetch } from '../lib/api';

interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
  mod_time: string;
}

export function FileManagerView() {
  const initialPath = new URLSearchParams(window.location.search).get('path') || '/var/www';
  const [cwd, setCwd] = useState(initialPath);
  const [roots, setRoots] = useState<string[]>(['/var/www', '/var/lib/vxpanel/stacks', '/etc/vxpanel']);
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [selectedFile, setSelectedFile] = useState<string | null>(null);
  const [editorContent, setEditorContent] = useState('');
  const [dirty, setDirty] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [toast, setToast] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);

  const loadDir = async (targetPath: string) => {
    setLoading(true);
    setToast(null);
    try {
      const res = await apiFetch(`/api/v1/files/list?path=${encodeURIComponent(targetPath)}`);
      const data = await res.json();
      if (!res.ok) {
        setToast({ type: 'err', text: data.error || 'Failed to list directory' });
        return;
      }
      setCwd(data.cwd);
      if (Array.isArray(data.roots)) setRoots(data.roots);
      setEntries(data.entries || []);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadDir(cwd);
  }, []);

  const openFile = async (filePath: string) => {
    setToast(null);
    const res = await apiFetch(`/api/v1/files/read?path=${encodeURIComponent(filePath)}`);
    const data = await res.json();
    if (!res.ok) {
      setToast({ type: 'err', text: data.error || 'Unable to open file' });
      return;
    }
    setSelectedFile(data.path);
    setEditorContent(data.content);
    setDirty(false);
  };

  const saveFile = async () => {
    if (!selectedFile) return;
    setSaving(true);
    setToast(null);
    try {
      const res = await apiFetch('/api/v1/files/write', {
        method: 'POST',
        body: JSON.stringify({ path: selectedFile, content: editorContent }),
      });
      const data = await res.json();
      if (!res.ok) {
        setToast({ type: 'err', text: data.error || 'Save failed' });
        return;
      }
      setDirty(false);
      setToast({ type: 'ok', text: `Saved ${selectedFile}` });
      loadDir(cwd);
    } finally {
      setSaving(false);
    }
  };

  const handleCreateFile = async () => {
    const fileName = window.prompt('New file name (e.g. .env or docker-compose.yml):');
    if (!fileName || !fileName.trim()) return;
    const fullPath = `${cwd.replace(/\/$/, '')}/${fileName.trim()}`;
    const res = await apiFetch('/api/v1/files/write', {
      method: 'POST',
      body: JSON.stringify({ path: fullPath, content: '' }),
    });
    if (res.ok) {
      await loadDir(cwd);
      await openFile(fullPath);
    } else {
      const data = await res.json();
      setToast({ type: 'err', text: data.error || 'Failed to create file' });
    }
  };

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    if (!file) return;
    const formData = new FormData();
    formData.append('dir', cwd);
    formData.append('file', file);

    const token = localStorage.getItem('vxpanel_token') || '';
    const res = await fetch('/api/v1/files/upload', {
      method: 'POST',
      headers: { Authorization: `Bearer ${token}` },
      body: formData,
    });
    const data = await res.json();
    if (res.ok) {
      setToast({ type: 'ok', text: `Uploaded ${file.name} (${data.bytes} bytes)` });
      loadDir(cwd);
    } else {
      setToast({ type: 'err', text: data.error || 'Upload failed' });
    }
    e.target.value = '';
  };

  const goParentDir = () => {
    if (roots.includes(cwd)) return;
    const parent = cwd.substring(0, cwd.lastIndexOf('/')) || '/';
    loadDir(parent);
  };

  return (
    <div className="space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h2 className="text-xl font-semibold text-white">Chrooted File Manager</h2>
          <p className="text-xs text-slate-400">
            Browse and edit web roots, Docker Compose stacks, and proxy configurations safely.
          </p>
        </div>

        <div className="flex items-center gap-2">
          {roots.map((r) => (
            <button
              key={r}
              onClick={() => loadDir(r)}
              className={`px-2.5 py-1.5 rounded-lg text-xs font-mono border transition ${
                cwd.startsWith(r)
                  ? 'bg-indigo-600/20 text-indigo-300 border-indigo-500/40'
                  : 'bg-slate-900 text-slate-400 border-slate-800 hover:text-slate-200'
              }`}
            >
              {r}
            </button>
          ))}
        </div>
      </div>

      <div className="bg-slate-900 border border-slate-800 rounded-xl px-4 py-2.5 flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-2">
          <button
            onClick={goParentDir}
            disabled={roots.includes(cwd)}
            title="Parent directory"
            className="p-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 disabled:opacity-40 text-slate-200"
          >
            <ArrowUp className="w-4 h-4" />
          </button>
          <span className="font-mono text-xs text-indigo-300 bg-slate-950 px-3 py-1.5 rounded-lg border border-slate-800">
            {cwd}
          </span>
        </div>

        <div className="flex items-center gap-2">
          <button
            onClick={handleCreateFile}
            className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
          >
            <FilePlus className="w-3.5 h-3.5" />
            <span>New File</span>
          </button>

          <label className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200 cursor-pointer">
            <Upload className="w-3.5 h-3.5" />
            <span>Upload</span>
            <input type="file" onChange={handleUpload} className="hidden" />
          </label>
        </div>
      </div>

      {toast && (
        <div
          className={`flex items-center gap-2 text-xs px-4 py-2.5 rounded-lg border ${
            toast.type === 'ok'
              ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/30'
              : 'bg-rose-500/10 text-rose-400 border-rose-500/30'
          }`}
        >
          {toast.type === 'ok' ? <CheckCircle2 className="w-4 h-4" /> : <AlertCircle className="w-4 h-4" />}
          <span>{toast.text}</span>
        </div>
      )}

      <div className="grid grid-cols-1 lg:grid-cols-12 gap-4">
        <div className="lg:col-span-5 bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
          <div className="px-4 py-2.5 border-b border-slate-800 text-xs font-medium text-slate-400 flex justify-between">
            <span>Name</span>
            <span>Size</span>
          </div>
          <div className="divide-y divide-slate-800/70 max-h-[480px] overflow-y-auto">
            {loading ? (
              <div className="p-6 text-center text-xs text-slate-500">Loading entries...</div>
            ) : entries.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-500">Directory is empty.</div>
            ) : (
              entries.map((entry) => (
                <button
                  key={entry.path}
                  onClick={() => (entry.is_dir ? loadDir(entry.path) : openFile(entry.path))}
                  className={`w-full px-4 py-2.5 flex items-center justify-between text-xs hover:bg-slate-800/50 transition text-left ${
                    selectedFile === entry.path ? 'bg-indigo-600/15 text-indigo-300' : 'text-slate-200'
                  }`}
                >
                  <div className="flex items-center gap-2.5 truncate pr-2">
                    {entry.is_dir ? (
                      <Folder className="w-4 h-4 text-amber-400 shrink-0" />
                    ) : (
                      <FileCode className="w-4 h-4 text-slate-400 shrink-0" />
                    )}
                    <span className="truncate font-mono">{entry.name}</span>
                  </div>
                  <span className="text-[11px] text-slate-500 shrink-0">
                    {entry.is_dir ? 'DIR' : formatBytes(entry.size)}
                  </span>
                </button>
              ))
            )}
          </div>
        </div>

        <div className="lg:col-span-7 bg-slate-900 border border-slate-800 rounded-xl overflow-hidden flex flex-col">
          <div className="px-4 py-2.5 border-b border-slate-800 flex items-center justify-between gap-2">
            <span className="font-mono text-xs text-slate-300 truncate">
              {selectedFile || 'Select a file on the left to inspect or edit'}
              {dirty && <span className="text-amber-400 ml-1.5">● unsaved</span>}
            </span>

            {selectedFile && (
              <button
                onClick={saveFile}
                disabled={saving || !dirty}
                className="flex items-center gap-1.5 px-3 py-1 rounded-lg bg-indigo-600 hover:bg-indigo-500 disabled:opacity-40 text-xs font-medium text-white"
              >
                <Save className="w-3.5 h-3.5" />
                <span>{saving ? 'Saving...' : 'Save File'}</span>
              </button>
            )}
          </div>

          {selectedFile ? (
            <textarea
              value={editorContent}
              onChange={(e) => {
                setEditorContent(e.target.value);
                setDirty(true);
              }}
              spellCheck={false}
              className="flex-1 min-h-[440px] w-full bg-slate-950 p-4 font-mono text-xs text-slate-100 focus:outline-none resize-none"
            />
          ) : (
            <div className="flex-1 min-h-[440px] flex items-center justify-center text-xs text-slate-500 p-6 text-center">
              Supports configs, .env files, docker-compose.yml, and source files up to 2 MB.
            </div>
          )}
        </div>
      </div>
    </div>
  );
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
