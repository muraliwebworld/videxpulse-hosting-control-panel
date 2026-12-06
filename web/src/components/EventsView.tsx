import React, { useEffect, useState } from 'react';
import { Activity, Plus, Trash2, Webhook } from 'lucide-react';
import { apiFetch } from '../lib/api';

interface EventLog {
  id: number;
  event_type: string;
  severity: string;
  payload_json: string;
  dispatched_to_n8n: boolean;
  created_at: string;
}

interface WebhookRecord {
  id: number;
  name: string;
  url: string;
}

export function EventsView() {
  const [events, setEvents] = useState<EventLog[]>([]);
  const [webhooks, setWebhooks] = useState<WebhookRecord[]>([]);
  const [name, setName] = useState('n8n-main');
  const [url, setUrl] = useState('');

  const loadData = async () => {
    const [eRes, wRes] = await Promise.all([apiFetch('/api/v1/events'), apiFetch('/api/v1/webhooks')]);
    if (eRes.ok) {
      const ed = await eRes.json();
      setEvents(ed.events || []);
    }
    if (wRes.ok) {
      const wd = await wRes.json();
      setWebhooks(wd.webhooks || []);
    }
  };

  useEffect(() => {
    loadData();
  }, []);

  const addWebhook = async (e: React.FormEvent) => {
    e.preventDefault();
    const res = await apiFetch('/api/v1/webhooks', {
      method: 'POST',
      body: JSON.stringify({ name, url }),
    });
    if (res.ok) {
      setUrl('');
      await loadData();
    }
  };

  const deleteWebhook = async (id: number) => {
    const res = await apiFetch(`/api/v1/webhooks/${id}`, { method: 'DELETE' });
    if (res.ok) await loadData();
  };

  return (
    <div className="space-y-6">
      <div>
        <h2 className="text-xl font-semibold text-white">Event Bus &amp; n8n Webhooks</h2>
        <p className="text-xs text-slate-400">
          Real-time system telemetry &amp; security events signed with <code className="text-indigo-400">X-VXPanel-Signature</code> (HMAC-SHA256).
        </p>
      </div>

      <form onSubmit={addWebhook} className="bg-slate-900 border border-slate-800 rounded-xl p-4 flex flex-wrap gap-3 items-end text-xs">
        <div className="w-40">
          <label className="block text-slate-400 mb-1">Label</label>
          <input
            type="text"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <div className="flex-1 min-w-[240px]">
          <label className="block text-slate-400 mb-1">n8n Webhook URL</label>
          <input
            type="url"
            required
            placeholder="http://n8n-main:5678/webhook/vxpanel-events"
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-slate-950 border border-slate-800 text-white"
          />
        </div>
        <button className="flex items-center gap-1.5 px-4 py-2 rounded-lg bg-indigo-600 hover:bg-indigo-500 text-white font-medium">
          <Plus className="w-3.5 h-3.5" />
          <span>Register Webhook</span>
        </button>
      </form>

      {webhooks.length > 0 && (
        <div className="bg-slate-900 border border-slate-800 rounded-xl divide-y divide-slate-800/70 text-xs">
          {webhooks.map((w) => (
            <div key={w.id} className="px-4 py-2.5 flex items-center justify-between">
              <div className="flex items-center gap-2.5">
                <Webhook className="w-4 h-4 text-amber-400" />
                <span className="font-medium text-white">{w.name}</span>
                <span className="font-mono text-slate-400">{w.url}</span>
              </div>
              <button onClick={() => deleteWebhook(w.id)} className="text-slate-400 hover:text-rose-400 p-1">
                <Trash2 className="w-3.5 h-3.5" />
              </button>
            </div>
          ))}
        </div>
      )}

      <div className="bg-slate-900 border border-slate-800 rounded-xl overflow-hidden">
        <div className="px-4 py-3 border-b border-slate-800 flex items-center gap-2 text-xs font-semibold text-slate-300">
          <Activity className="w-4 h-4 text-indigo-400" />
          <span>Recent Event Logs</span>
        </div>
        <div className="divide-y divide-slate-800/70 max-h-[380px] overflow-y-auto text-xs">
          {events.length === 0 ? (
            <div className="p-6 text-center text-slate-500">No events recorded yet.</div>
          ) : (
            events.map((ev) => (
              <div key={ev.id} className="px-4 py-3 flex items-center justify-between gap-4">
                <div className="space-y-1">
                  <div className="flex items-center gap-2">
                    <span className="font-mono text-white font-medium">{ev.event_type}</span>
                    <span className="px-2 py-0.5 rounded-full text-[10px] bg-slate-800 text-slate-300">
                      {ev.severity}
                    </span>
                    {ev.dispatched_to_n8n && (
                      <span className="px-2 py-0.5 rounded-full text-[10px] bg-emerald-500/10 text-emerald-400">
                        n8n delivered
                      </span>
                    )}
                  </div>
                  <div className="font-mono text-[11px] text-slate-400 truncate max-w-2xl">{ev.payload_json}</div>
                </div>
                <span className="text-[11px] text-slate-500 shrink-0">{ev.created_at}</span>
              </div>
            ))
          )}
        </div>
      </div>
    </div>
  );
}
