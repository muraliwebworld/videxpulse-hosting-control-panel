import React, { useEffect, useRef, useState } from 'react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { WebLinksAddon } from '@xterm/addon-web-links';
import { RotateCcw, Terminal as TerminalIcon } from 'lucide-react';
import '@xterm/xterm/css/xterm.css';

export function TerminalView() {
  const containerRef = useRef<HTMLDivElement | null>(null);
  const [status, setStatus] = useState<'connecting' | 'connected' | 'disconnected'>('connecting');
  const [sessionKey, setSessionKey] = useState(0);

  useEffect(() => {
    if (!containerRef.current) return;

    const term = new Terminal({
      cursorBlink: true,
      fontSize: 13,
      fontFamily: '"JetBrains Mono", "Fira Code", Menlo, Monaco, monospace',
      theme: {
        background: '#020617', // slate-950
        foreground: '#e2e8f0', // slate-200
        cursor: '#6366f1',     // indigo-500
        selectionBackground: 'rgba(99, 102, 241, 0.35)',
      },
      scrollback: 5000,
    });

    const fitAddon = new FitAddon();
    term.loadAddon(fitAddon);
    term.loadAddon(new WebLinksAddon());
    term.open(containerRef.current);
    fitAddon.fit();

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsUrl = `${proto}//${window.location.host}/api/v1/terminal/ws`;

    setStatus('connecting');
    const ws = new WebSocket(wsUrl);
    ws.binaryType = 'arraybuffer';

    const sendResize = () => {
      fitAddon.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(
          JSON.stringify({
            type: 'resize',
            cols: term.cols,
            rows: term.rows,
          })
        );
      }
    };

    ws.onopen = () => {
      setStatus('connected');
      sendResize();
      term.focus();
    };

    ws.onmessage = (event) => {
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
      } else if (typeof event.data === 'string') {
        term.write(event.data);
      }
    };

    ws.onerror = () => {
      setStatus('disconnected');
    };

    ws.onclose = (event) => {
      setStatus('disconnected');
      const codeInfo = event.code && event.code !== 1000 && event.code !== 1001 ? ` (code ${event.code})` : '';
      term.write(`\r\n\x1b[33m[VXPanel PTY session closed${codeInfo}]\x1b[0m\r\n`);
    };

    // Send user keystrokes as binary frames so JSON resize frames stay unambiguous
    const encoder = new TextEncoder();
    const dataDisposable = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(encoder.encode(data));
      }
    });

    const resizeObserver = new ResizeObserver(() => sendResize());
    resizeObserver.observe(containerRef.current);
    window.addEventListener('resize', sendResize);

    return () => {
      window.removeEventListener('resize', sendResize);
      resizeObserver.disconnect();
      dataDisposable.dispose();
      ws.close();
      term.dispose();
    };
  }, [sessionKey]);

  return (
    <div className="space-y-3">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-2.5">
          <TerminalIcon className="w-5 h-5 text-indigo-400" />
          <h2 className="text-lg font-semibold text-white">Interactive Host Shell</h2>
          <span
            className={`px-2 py-0.5 rounded-full text-[11px] font-medium border ${
              status === 'connected'
                ? 'bg-emerald-500/10 text-emerald-400 border-emerald-500/30'
                : status === 'connecting'
                ? 'bg-amber-500/10 text-amber-400 border-amber-500/30'
                : 'bg-rose-500/10 text-rose-400 border-rose-500/30'
            }`}
          >
            {status}
          </span>
        </div>

        <button
          onClick={() => setSessionKey((k) => k + 1)}
          className="flex items-center gap-1.5 px-3 py-1.5 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs text-slate-200"
        >
          <RotateCcw className="w-3.5 h-3.5" />
          <span>New Session</span>
        </button>
      </div>

      <div className="rounded-xl border border-slate-800 bg-slate-950 p-3 shadow-inner">
        <div ref={containerRef} className="h-[520px] w-full" />
      </div>
    </div>
  );
}
