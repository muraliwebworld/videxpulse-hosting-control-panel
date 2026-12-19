import React, { useEffect, useState } from 'react';
import {
  Archive,
  ArrowUp,
  Download,
  FileCode,
  FilePlus,
  Folder,
  FolderArchive,
  Save,
  Shield,
  Trash2,
  Upload,
  CheckCircle2,
  AlertCircle,
  X,
} from 'lucide-react';
import { apiFetch } from '../lib/api';
import { validateSafeFilename } from '../lib/validate';

interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
  mode_octal?: string;
  mod_time: string;
}

export function FileManagerView() {
  const initialPath = new URLSearchParams(window.location.search).get('path') || '/var/www';
  const [cwd, setCwd] = useState(initialPath);
  const [roots, setRoots] = useState<string[]>(['/var/www', '/var/lib/vxpanel/stacks']);
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [selectedFile, setSelectedFile] = useState<string | null>(null);
  const [editorContent, setEditorContent] = useState('');
  const [dirty, setDirty] = useState(false);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [toast, setToast] = useState<{ type: 'ok' | 'err'; text: string } | null>(null);
  const [checkedPaths, setCheckedPaths] = useState<Record<string, boolean>>({});
  const [chmodEntry, setChmodEntry] = useState<FileEntry | null>(null);
  const [chmodOctal, setChmodOctal] = useState('0644');
  const [chmodRecursive, setChmodRecursive] = useState(false);
  const [nameModal, setNameModal] = useState<{
    mode: 'new-file' | 'upload-extract' | 'extract-zip' | 'compress-zip';
    title: string;
    label: string;
    placeholder: string;
    allowEmpty: boolean;
    file?: File;
    entry?: FileEntry;
    selectedPaths?: string[];
  } | null>(null);
  const [nameInput, setNameInput] = useState('');
  const [nameError, setNameError] = useState('');
  const [uploadState, setUploadState] = useState<{
    filename: string;
    percent: number;
    phase: 'uploading' | 'extracting';
  } | null>(null);
  const [deleteTargets, setDeleteTargets] = useState<string[] | null>(null);
  const [deleting, setDeleting] = useState(false);

  const uploadWithProgress = (
    formData: FormData,
    filename: string,
    autoExtract: boolean
  ): Promise<{ ok: boolean; data: Record<string, unknown> }> =>
    new Promise((resolve) => {
      setUploadState({ filename, percent: 0, phase: 'uploading' });
      const xhr = new XMLHttpRequest();
      xhr.open('POST', '/api/v1/files/upload', true);
      xhr.withCredentials = true;
      xhr.upload.onprogress = (ev) => {
        if (ev.lengthComputable) {
          const pct = Math.min(100, Math.round((ev.loaded / ev.total) * 100));
          setUploadState({
            filename,
            percent: pct,
            phase: pct >= 100 && autoExtract ? 'extracting' : 'uploading',
          });
        }
      };
      xhr.onload = () => {
        setUploadState(null);
        if (xhr.status === 401) {
          window.dispatchEvent(new Event('vxpanel:unauthorized'));
        }
        try {
          const data = JSON.parse(xhr.responseText || '{}');
          resolve({ ok: xhr.status >= 200 && xhr.status < 300, data });
        } catch {
          resolve({ ok: false, data: { error: `Upload failed (HTTP ${xhr.status})` } });
        }
      };
      xhr.onerror = () => {
        setUploadState(null);
        resolve({ ok: false, data: { error: 'Network error during upload' } });
      };
      xhr.send(formData);
    });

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
      setCheckedPaths({});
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

  const handleCreateFile = () => {
    setNameInput('');
    setNameError('');
    setNameModal({
      mode: 'new-file',
      title: 'Create New File',
      label: 'File name (letters, numbers, ., _, -)',
      placeholder: '.env or docker-compose.yml',
      allowEmpty: false,
    });
  };

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>, autoExtract = false) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (autoExtract) {
      setNameInput(file.name.replace(/\.zip$/i, ''));
      setNameError('');
      setNameModal({
        mode: 'upload-extract',
        title: `Upload & Unzip ${file.name}`,
        label: 'Target folder inside current directory (leave blank to extract directly here)',
        placeholder: 'extracted-folder',
        allowEmpty: true,
        file,
      });
      return;
    }

    const formData = new FormData();
    formData.append('dir', cwd);
    formData.append('file', file);
    const { ok, data } = await uploadWithProgress(formData, file.name, false);
    if (ok) {
      setToast({ type: 'ok', text: `Uploaded ${file.name} (${data.bytes} bytes)` });
      loadDir(cwd);
    } else {
      setToast({ type: 'err', text: String(data.error || 'Upload failed') });
    }
  };

  const handleExtractExisting = (entry: FileEntry) => {
    setNameInput(entry.name.replace(/\.zip$/i, ''));
    setNameError('');
    setNameModal({
      mode: 'extract-zip',
      title: `Extract ${entry.name}`,
      label: `Extract into folder inside ${cwd} (leave blank for current directory)`,
      placeholder: 'extracted-folder',
      allowEmpty: true,
      entry,
    });
  };

  const handleCompressSelected = () => {
    const selected = entries.filter((e) => checkedPaths[e.path]).map((e) => e.path);
    if (selected.length === 0) return;
    setNameInput('archive.zip');
    setNameError('');
    setNameModal({
      mode: 'compress-zip',
      title: 'Compress Selected Files into ZIP',
      label: 'ZIP file name (letters, numbers, ., _, -)',
      placeholder: 'archive.zip',
      allowEmpty: false,
      selectedPaths: selected,
    });
  };

  const submitNameModal = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!nameModal) return;
    const err = validateSafeFilename(nameInput, nameModal.allowEmpty);
    if (err) {
      setNameError(err);
      return;
    }
    const clean = nameInput.trim();
    const modal = nameModal;
    setNameModal(null);

    if (modal.mode === 'new-file') {
      const fullPath = `${cwd.replace(/\/$/, '')}/${clean}`;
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
    } else if (modal.mode === 'upload-extract' && modal.file) {
      const formData = new FormData();
      formData.append('dir', cwd);
      formData.append('file', modal.file);
      formData.append('extract', 'true');
      if (clean) {
        formData.append('extract_dir', `${cwd.replace(/\/$/, '')}/${clean}`);
      }
      const { ok, data } = await uploadWithProgress(formData, modal.file.name, true);
      if (ok) {
        setToast({
          type: 'ok',
          text: `Uploaded & extracted ${modal.file.name} (${data.extracted_files ?? 0} files)`,
        });
        loadDir(cwd);
      } else {
        setToast({ type: 'err', text: String(data.error || 'Upload failed') });
      }
    } else if (modal.mode === 'extract-zip' && modal.entry) {
      const targetDir = clean ? `${cwd.replace(/\/$/, '')}/${clean}` : cwd;
      const res = await apiFetch('/api/v1/files/extract', {
        method: 'POST',
        body: JSON.stringify({ path: modal.entry.path, target_dir: targetDir }),
      });
      const data = await res.json();
      if (res.ok) {
        setToast({ type: 'ok', text: `Extracted ${data.files} files into ${data.target_dir}` });
        loadDir(cwd);
      } else {
        setToast({ type: 'err', text: data.error || 'Extract failed' });
      }
    } else if (modal.mode === 'compress-zip' && modal.selectedPaths) {
      const res = await apiFetch('/api/v1/files/compress', {
        method: 'POST',
        body: JSON.stringify({ paths: modal.selectedPaths, dir: cwd, output_name: clean }),
      });
      const data = await res.json();
      if (res.ok) {
        setToast({ type: 'ok', text: `Created ${data.name}. Click Download on the file to save it.` });
        await loadDir(cwd);
      } else {
        setToast({ type: 'err', text: data.error || 'Compression failed' });
      }
    }
  };

  const handleDownload = async (entry: FileEntry) => {
    const res = await apiFetch(`/api/v1/files/download?path=${encodeURIComponent(entry.path)}`);
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      setToast({ type: 'err', text: data.error || 'Download failed' });
      return;
    }
    const blob = await res.blob();
    const url = window.URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = entry.name;
    document.body.appendChild(a);
    a.click();
    a.remove();
    window.URL.revokeObjectURL(url);
  };

  const openChmodModal = (entry: FileEntry) => {
    setChmodEntry(entry);
    setChmodOctal(entry.mode_octal || (entry.is_dir ? '0755' : '0644'));
    setChmodRecursive(false);
  };

  const applyChmod = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!chmodEntry) return;
    const res = await apiFetch('/api/v1/files/chmod', {
      method: 'POST',
      body: JSON.stringify({ path: chmodEntry.path, mode: chmodOctal, recursive: chmodRecursive }),
    });
    const data = await res.json();
    if (res.ok) {
      setToast({ type: 'ok', text: `Updated permissions for ${chmodEntry.name} to ${data.mode}` });
      setChmodEntry(null);
      loadDir(cwd);
    } else {
      setToast({ type: 'err', text: data.error || 'Permission update failed' });
    }
  };

  const confirmDelete = async () => {
    if (!deleteTargets || deleteTargets.length === 0) return;
    setDeleting(true);
    setToast(null);
    try {
      const res = await apiFetch('/api/v1/files/delete', {
        method: 'POST',
        body: JSON.stringify({ paths: deleteTargets }),
      });
      const data = await res.json().catch(() => ({}));
      if (res.ok) {
        if (selectedFile && deleteTargets.some((p) => selectedFile === p || selectedFile.startsWith(p + '/'))) {
          setSelectedFile(null);
          setEditorContent('');
          setDirty(false);
        }
        setToast({
          type: 'ok',
          text: `Deleted ${data.deleted ?? deleteTargets.length} item(s).`,
        });
        setDeleteTargets(null);
        await loadDir(cwd);
      } else {
        setToast({ type: 'err', text: data.error || 'Delete failed' });
        setDeleteTargets(null);
      }
    } finally {
      setDeleting(false);
    }
  };

  const selectedCount = entries.filter((e) => checkedPaths[e.path]).length;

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

        <div className="flex flex-wrap items-center gap-2">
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
            <input type="file" onChange={(e) => handleUpload(e, false)} className="hidden" />
          </label>

          <label className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-indigo-600/20 border border-indigo-500/30 hover:bg-indigo-600/30 text-xs text-indigo-200 cursor-pointer">
            <FolderArchive className="w-3.5 h-3.5" />
            <span>Upload &amp; Unzip</span>
            <input type="file" accept=".zip" onChange={(e) => handleUpload(e, true)} className="hidden" />
          </label>

          {selectedCount > 0 && (
            <>
              <button
                type="button"
                onClick={handleCompressSelected}
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-emerald-600 hover:bg-emerald-500 text-xs font-medium text-white"
              >
                <Archive className="w-3.5 h-3.5" />
                <span>Compress ({selectedCount}) to ZIP</span>
              </button>
              <button
                type="button"
                onClick={() =>
                  setDeleteTargets(entries.filter((e) => checkedPaths[e.path]).map((e) => e.path))
                }
                className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-rose-600/20 border border-rose-500/40 hover:bg-rose-600/40 text-xs font-medium text-rose-300"
              >
                <Trash2 className="w-3.5 h-3.5" />
                <span>Delete ({selectedCount})</span>
              </button>
            </>
          )}
        </div>
      </div>

      {uploadState && (
        <div className="bg-indigo-950/40 border border-indigo-500/40 rounded-xl px-4 py-3 space-y-2 text-xs">
          <div className="flex items-center justify-between text-indigo-200 font-medium">
            <span className="truncate pr-3">
              {uploadState.phase === 'extracting'
                ? `Extracting ${uploadState.filename} on server...`
                : `Uploading ${uploadState.filename}...`}
            </span>
            <span className="font-mono shrink-0">{uploadState.percent}%</span>
          </div>
          <div className="w-full h-2 rounded-full bg-slate-900 overflow-hidden">
            <div
              className={`h-full rounded-full transition-all duration-150 ${
                uploadState.phase === 'extracting' ? 'bg-emerald-500 animate-pulse w-full' : 'bg-indigo-500'
              }`}
              style={uploadState.phase === 'uploading' ? { width: `${uploadState.percent}%` } : undefined}
            />
          </div>
        </div>
      )}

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
          <div className="px-4 py-2.5 border-b border-slate-800 text-xs font-medium text-slate-400 flex items-center justify-between">
            <label className="flex items-center gap-2 cursor-pointer">
              <input
                type="checkbox"
                checked={entries.length > 0 && selectedCount === entries.length}
                onChange={(e) => {
                  if (e.target.checked) {
                    const all: Record<string, boolean> = {};
                    entries.forEach((en) => {
                      all[en.path] = true;
                    });
                    setCheckedPaths(all);
                  } else {
                    setCheckedPaths({});
                  }
                }}
                className="accent-indigo-500"
              />
              <span>Name</span>
            </label>
            <span>Perm / Size / Actions</span>
          </div>
          <div className="divide-y divide-slate-800/70 max-h-[480px] overflow-y-auto">
            {loading ? (
              <div className="p-6 text-center text-xs text-slate-500">Loading entries...</div>
            ) : entries.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-500">Directory is empty.</div>
            ) : (
              entries.map((entry) => (
                <div
                  key={entry.path}
                  className={`px-4 py-2 flex items-center justify-between gap-2 text-xs hover:bg-slate-800/50 transition ${
                    selectedFile === entry.path ? 'bg-indigo-600/15 text-indigo-300' : 'text-slate-200'
                  }`}
                >
                  <div className="flex items-center gap-2 min-w-0 flex-1">
                    <input
                      type="checkbox"
                      checked={!!checkedPaths[entry.path]}
                      onChange={(e) =>
                        setCheckedPaths((prev) => ({ ...prev, [entry.path]: e.target.checked }))
                      }
                      className="accent-indigo-500 shrink-0"
                    />
                    <button
                      type="button"
                      onClick={() => (entry.is_dir ? loadDir(entry.path) : openFile(entry.path))}
                      className="flex items-center gap-2 truncate text-left flex-1"
                    >
                      {entry.is_dir ? (
                        <Folder className="w-4 h-4 text-amber-400 shrink-0" />
                      ) : (
                        <FileCode className="w-4 h-4 text-slate-400 shrink-0" />
                      )}
                      <span className="truncate font-mono">{entry.name}</span>
                    </button>
                  </div>
                  <div className="flex items-center gap-1.5 shrink-0">
                    <button
                      type="button"
                      onClick={() => openChmodModal(entry)}
                      className="px-1.5 py-0.5 rounded bg-slate-950 border border-slate-800 hover:border-indigo-500/50 font-mono text-[10px] text-slate-300"
                      title="Change Permissions (chmod)"
                    >
                      {entry.mode_octal || (entry.is_dir ? '0755' : '0644')}
                    </button>
                    <span className="text-[11px] text-slate-500 w-14 text-right">
                      {entry.is_dir ? 'DIR' : formatBytes(entry.size)}
                    </span>
                    {!entry.is_dir && entry.name.toLowerCase().endsWith('.zip') && (
                      <button
                        type="button"
                        onClick={() => handleExtractExisting(entry)}
                        className="p-1 rounded bg-slate-800 hover:bg-indigo-600/40 text-indigo-300"
                        title="Unzip / Extract"
                      >
                        <FolderArchive className="w-3.5 h-3.5" />
                      </button>
                    )}
                    {!entry.is_dir && (
                      <button
                        type="button"
                        onClick={() => handleDownload(entry)}
                        className="p-1 rounded bg-slate-800 hover:bg-emerald-600/40 text-emerald-300"
                        title="Download file"
                      >
                        <Download className="w-3.5 h-3.5" />
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => setDeleteTargets([entry.path])}
                      className="p-1 rounded bg-slate-800 hover:bg-rose-600/40 text-rose-300"
                      title={entry.is_dir ? 'Delete folder' : 'Delete file'}
                    >
                      <Trash2 className="w-3.5 h-3.5" />
                    </button>
                  </div>
                </div>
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

      {deleteTargets && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <div className="w-full max-w-md bg-slate-900 border border-rose-500/40 rounded-xl p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white flex items-center gap-2">
                <Trash2 className="w-4 h-4 text-rose-400" />
                <span>Confirm Delete</span>
              </h3>
              <button
                type="button"
                onClick={() => setDeleteTargets(null)}
                className="text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <p className="text-slate-300">
              Permanently delete {deleteTargets.length} selected item(s)? Folders and all contents inside will be removed.
            </p>
            <div className="max-h-36 overflow-y-auto bg-slate-950 border border-slate-800 rounded-lg p-2.5 space-y-1 font-mono text-[11px] text-rose-200">
              {deleteTargets.map((p) => (
                <div key={p} className="truncate">{p}</div>
              ))}
            </div>
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setDeleteTargets(null)}
                className="px-3 py-1.5 rounded bg-slate-800 text-slate-200"
              >
                Cancel
              </button>
              <button
                type="button"
                disabled={deleting}
                onClick={confirmDelete}
                className="px-4 py-1.5 rounded bg-rose-600 hover:bg-rose-500 disabled:opacity-50 text-white font-medium"
              >
                {deleting ? 'Deleting...' : 'Delete Permanently'}
              </button>
            </div>
          </div>
        </div>
      )}

      {chmodEntry && (
        <div className="fixed inset-0 bg-black/70 flex items-center justify-center p-4 z-50">
          <form onSubmit={applyChmod} className="bg-slate-900 border border-slate-800 rounded-xl w-full max-w-md p-5 space-y-4 text-xs">
            <div className="flex items-center justify-between text-white font-semibold">
              <span className="flex items-center gap-2">
                <Shield className="w-4 h-4 text-indigo-400" />
                <span>Permissions: {chmodEntry.name}</span>
              </span>
              <button type="button" onClick={() => setChmodEntry(null)} className="text-slate-400 hover:text-white">
                <X className="w-4 h-4" />
              </button>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">Octal Mode (e.g. 0644, 0755, 0600)</label>
              <input
                type="text"
                required
                pattern="^0?[0-7]{3}$"
                value={chmodOctal}
                onChange={(e) => setChmodOctal(e.target.value)}
                className="w-full px-3 py-2 rounded bg-slate-950 border border-slate-800 font-mono text-white"
              />
            </div>
            <div className="flex flex-wrap gap-2">
              {['0644', '0755', '0600', '0700', '0775'].map((preset) => (
                <button
                  key={preset}
                  type="button"
                  onClick={() => setChmodOctal(preset)}
                  className={`px-2.5 py-1 rounded font-mono border ${
                    chmodOctal === preset
                      ? 'bg-indigo-600/30 border-indigo-500 text-indigo-200'
                      : 'bg-slate-950 border-slate-800 text-slate-300'
                  }`}
                >
                  {preset}
                </button>
              ))}
            </div>
            {chmodEntry.is_dir && (
              <label className="flex items-center gap-2 cursor-pointer">
                <input
                  type="checkbox"
                  checked={chmodRecursive}
                  onChange={(e) => setChmodRecursive(e.target.checked)}
                  className="accent-indigo-500"
                />
                <span className="text-slate-200">Apply recursively to all files and subdirectories</span>
              </label>
            )}
            <div className="flex justify-end gap-2">
              <button type="button" onClick={() => setChmodEntry(null)} className="px-3 py-1.5 rounded bg-slate-800 text-slate-200">
                Cancel
              </button>
              <button type="submit" className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
                Save Permissions
              </button>
            </div>
          </form>
        </div>
      )}

      {nameModal && (
        <div className="fixed inset-0 z-50 bg-black/70 flex items-center justify-center p-4">
          <form
            onSubmit={submitNameModal}
            className="w-full max-w-md bg-slate-900 border border-slate-700 rounded-xl p-5 space-y-4 text-xs"
          >
            <div className="flex items-center justify-between">
              <h3 className="text-sm font-semibold text-white">{nameModal.title}</h3>
              <button
                type="button"
                onClick={() => setNameModal(null)}
                className="text-slate-400 hover:text-white"
              >
                <X className="w-4 h-4" />
              </button>
            </div>
            <div>
              <label className="block text-slate-400 mb-1">{nameModal.label}</label>
              <input
                type="text"
                autoFocus
                required={!nameModal.allowEmpty}
                value={nameInput}
                onChange={(e) => setNameInput(e.target.value)}
                placeholder={nameModal.placeholder}
                className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-700 text-white font-mono"
              />
            </div>
            {nameError && (
              <div className="px-3 py-2 rounded-lg bg-rose-950/50 border border-rose-500/30 text-rose-300">
                {nameError}
              </div>
            )}
            <div className="flex justify-end gap-2">
              <button
                type="button"
                onClick={() => setNameModal(null)}
                className="px-3 py-1.5 rounded bg-slate-800 text-slate-200"
              >
                Cancel
              </button>
              <button
                type="submit"
                className="px-4 py-1.5 rounded bg-indigo-600 hover:bg-indigo-500 text-white font-medium"
              >
                Confirm
              </button>
            </div>
          </form>
        </div>
      )}
    </div>
  );
}

function formatBytes(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}
