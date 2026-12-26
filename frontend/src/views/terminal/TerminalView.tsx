import { useCallback, useEffect, useRef, useState } from 'react';
import { RotateCw, Trash2 } from 'lucide-react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { terminalApi } from '../../api';
import { IconButton } from '../../components';
import { useOs } from '../../store/osContext';

type ConnectionState = 'connecting' | 'connected' | 'closed';

export function TerminalView() {
  const { notifyFsChanged } = useOs();
  const [status, setStatus] = useState<ConnectionState>('connecting');
  const [error, setError] = useState('');
  const [reconnectKey, setReconnectKey] = useState(0);

  const hostRef = useRef<HTMLDivElement>(null);
  const termRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;

    const term = new Terminal({
      fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 12,
      lineHeight: 1.35,
      cursorBlink: true,
      convertEol: true,
      scrollback: 3000,
      theme: {
        background: '#0f141c',
        foreground: '#e2e8f0',
        cursor: '#34d399',
        selectionBackground: '#334155',
        black: '#1e293b',
        red: '#fb7185',
        green: '#34d399',
        yellow: '#fbbf24',
        blue: '#60a5fa',
        magenta: '#c084fc',
        cyan: '#22d3ee',
        white: '#e2e8f0',
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(host);
    fit.fit();
    termRef.current = term;
    fitRef.current = fit;

    let disposed = false;
    setStatus('connecting');
    setError('');

    const ws = new WebSocket(terminalApi.getPtyWebSocketUrl());
    ws.binaryType = 'arraybuffer';
    wsRef.current = ws;

    const sendResize = () => {
      if (ws.readyState !== WebSocket.OPEN) return;
      ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
    };

    const dataSub = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(new TextEncoder().encode(data));
      }
      if (data === '\r') {
        notifyFsChanged();
      }
    });

    ws.onopen = () => {
      if (disposed) return;
      setStatus('connected');
      setError('');
      sendResize();
      term.focus();
    };

    ws.onmessage = (event) => {
      if (disposed) return;
      if (event.data instanceof ArrayBuffer) {
        term.write(new Uint8Array(event.data));
      } else if (typeof event.data === 'string') {
        try {
          const msg = JSON.parse(event.data) as { type?: string; message?: string };
          if (msg.type === 'error' && msg.message) {
            setError(msg.message);
            term.write(`\r\n\x1b[31m${msg.message}\x1b[0m\r\n`);
          }
        } catch {
          // ignore non-JSON control frames
        }
      }
    };

    ws.onerror = () => {
      if (disposed) return;
      setStatus('closed');
    };

    ws.onclose = (event) => {
      if (disposed) return;
      setStatus('closed');
      setError(event.reason || (event.code === 1006 ? '终端连接失败' : ''));
    };

    const observer = new ResizeObserver(() => {
      if (disposed) return;
      try {
        fit.fit();
        sendResize();
      } catch {
        // ignore resize when host is hidden
      }
    });
    observer.observe(host);

    return () => {
      disposed = true;
      observer.disconnect();
      dataSub.dispose();
      ws.close();
      wsRef.current = null;
      termRef.current = null;
      fitRef.current = null;
      term.dispose();
    };
  }, [reconnectKey, notifyFsChanged]);

  const reconnect = useCallback(() => setReconnectKey((k) => k + 1), []);

  return (
    <div
      className="h-full flex flex-col bg-[#0f141c] text-slate-100"
      onClick={() => termRef.current?.focus()}
    >
      <div className="h-8 px-3 flex items-center justify-between border-b border-slate-800 bg-[#141a24] shrink-0">
        <div className="flex items-center gap-2 text-[11px] text-slate-400 truncate">
          <span
            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
              status === 'connected' ? 'bg-emerald-400' : status === 'connecting' ? 'bg-amber-400' : 'bg-rose-400'
            }`}
          />
          <span className="truncate">{error || (status === 'connected' ? 'linux' : status === 'connecting' ? '连接中…' : '已断开')}</span>
        </div>
        <div className="flex items-center gap-1">
          {status === 'closed' && (
            <IconButton
              label="重新连接"
              size="sm"
              onClick={(e) => {
                e.stopPropagation();
                reconnect();
              }}
              className="text-slate-400 hover:text-slate-100 hover:bg-slate-800"
            >
              <RotateCw className="w-3.5 h-3.5" />
            </IconButton>
          )}
          <IconButton
            label="清屏"
            size="sm"
            onClick={(e) => {
              e.stopPropagation();
              termRef.current?.clear();
            }}
            className="text-slate-400 hover:text-slate-100 hover:bg-slate-800"
          >
            <Trash2 className="w-3.5 h-3.5" />
          </IconButton>
        </div>
      </div>

      <div ref={hostRef} className="flex-1 min-h-0 p-2 overflow-hidden" />
    </div>
  );
}
