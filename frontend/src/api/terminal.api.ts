import { requestJson } from './http';
import type { TerminalExecRequest, TerminalExecResponse } from './types';

export const terminalApi = {
  exec(payload: TerminalExecRequest): Promise<TerminalExecResponse> {
    return requestJson<TerminalExecResponse>('/api/terminal/exec', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  /** Interactive Linux PTY WebSocket endpoint. */
  getPtyWebSocketUrl(): string {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${protocol}//${window.location.host}/api/terminal/ws`;
  },
};
