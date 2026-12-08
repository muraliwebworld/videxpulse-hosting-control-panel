import React, { useState } from 'react';
import { Bot, Send, X } from 'lucide-react';
import { apiFetch } from '../lib/api';

type ProviderMode = 'openrouter' | 'ollama';

export function AICopilotDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [prompt, setPrompt] = useState('');
  const [provider, setProvider] = useState<ProviderMode>('openrouter');
  const [model, setModel] = useState('openrouter/auto');
  const [apiKey, setApiKey] = useState(() => localStorage.getItem('vxpanel_openrouter_key') || '');
  const [messages, setMessages] = useState<{ role: 'user' | 'ai'; text: string }[]>([
    {
      role: 'ai',
      text: 'VidexPulse AI-Pilot ready. Ask me to check CPU/RAM, inspect Caddy/Nginx logs, or list Docker containers.',
    },
  ]);
  const [busy, setBusy] = useState(false);

  if (!open) return null;

  const handleProviderChange = (next: ProviderMode) => {
    setProvider(next);
    if (next === 'openrouter') {
      setModel('openrouter/auto');
    } else {
      setModel('qwen2.5:7b');
    }
  };

  const handleKeyChange = (val: string) => {
    setApiKey(val);
    if (val) {
      localStorage.setItem('vxpanel_openrouter_key', val);
    } else {
      localStorage.removeItem('vxpanel_openrouter_key');
    }
  };

  const askAI = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!prompt.trim() || busy) return;

    const q = prompt;
    setPrompt('');
    setMessages((prev) => [...prev, { role: 'user', text: q }]);
    setBusy(true);

    const providerURL =
      provider === 'openrouter' ? 'https://openrouter.ai/api/v1' : 'http://127.0.0.1:11434/v1';

    try {
      const res = await apiFetch('/api/v1/ai/ask', {
        method: 'POST',
        body: JSON.stringify({
          prompt: q,
          provider_url: providerURL,
          api_key: provider === 'openrouter' ? apiKey : 'ollama',
          model,
        }),
      });
      const data = await res.json();
      setMessages((prev) => [
        ...prev,
        { role: 'ai', text: res.ok ? data.answer : `Error: ${data.error}` },
      ]);
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="fixed inset-y-0 right-0 w-full max-w-md bg-slate-900 border-l border-slate-800 shadow-2xl flex flex-col z-50">
      <div className="p-4 border-b border-slate-800 flex items-center justify-between">
        <div className="flex items-center gap-2">
          <Bot className="w-5 h-5 text-indigo-400" />
          <div>
            <h3 className="text-sm font-semibold text-white">VidexPulse AI-Pilot</h3>
            <p className="text-[11px] text-slate-400">Powered by MCP Tool Bridge</p>
          </div>
        </div>
        <button onClick={onClose} className="p-1 text-slate-400 hover:text-white">
          <X className="w-5 h-5" />
        </button>
      </div>

      <div className="px-4 py-2.5 border-b border-slate-800 bg-slate-950/60 space-y-2 text-xs">
        <div className="flex items-center justify-between gap-2">
          <span className="text-slate-400">Provider:</span>
          <select
            value={provider}
            onChange={(e) => handleProviderChange(e.target.value as ProviderMode)}
            className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-slate-200 w-52"
          >
            <option value="openrouter">OpenRouter (Cloud)</option>
            <option value="ollama">Local Ollama</option>
          </select>
        </div>

        <div className="flex items-center justify-between gap-2">
          <span className="text-slate-400">Model:</span>
          <input
            value={model}
            onChange={(e) => setModel(e.target.value)}
            className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-slate-200 w-52"
          />
        </div>

        {provider === 'openrouter' && (
          <div className="flex items-center justify-between gap-2">
            <span className="text-slate-400">API Key:</span>
            <input
              type="password"
              placeholder="sk-or-... (or server env)"
              value={apiKey}
              onChange={(e) => handleKeyChange(e.target.value)}
              className="bg-slate-900 border border-slate-700 rounded px-2 py-1 text-slate-200 w-52"
            />
          </div>
        )}
      </div>

      <div className="flex-1 overflow-y-auto overflow-x-hidden p-4 space-y-3 min-w-0">
        {messages.map((m, i) => (
          <div
            key={i}
            className={`p-3 rounded-xl text-xs whitespace-pre-wrap break-words [overflow-wrap:anywhere] leading-relaxed max-w-full ${
              m.role === 'user'
                ? 'bg-indigo-600 text-white ml-8'
                : 'bg-slate-800 text-slate-200 mr-4 border border-slate-700'
            }`}
          >
            {m.text}
          </div>
        ))}
        {busy && <div className="text-xs text-indigo-400 animate-pulse">Running MCP diagnostics...</div>}
      </div>

      <form onSubmit={askAI} className="p-3 border-t border-slate-800 flex gap-2">
        <input
          type="text"
          placeholder="e.g. Check memory usage and tail caddy logs..."
          value={prompt}
          onChange={(e) => setPrompt(e.target.value)}
          className="flex-1 px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-xs text-white"
        />
        <button
          disabled={busy}
          className="px-3 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white disabled:opacity-50"
        >
          <Send className="w-4 h-4" />
        </button>
      </form>
    </div>
  );
}
