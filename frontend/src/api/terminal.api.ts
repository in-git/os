import { requestJson } from './http';
import type { TerminalExecRequest, TerminalExecResponse } from './types';

export const terminalApi = {
  exec(payload: TerminalExecRequest): Promise<TerminalExecResponse> {
    return requestJson<TerminalExecResponse>('/api/terminal/exec', {
      method: 'POST',
      body: JSON.stringify(payload),
    });
  },

  /** Reserved PTY WebSocket endpoint URL for attaching a real Linux SSH/PTY daemon. */
  getPtyWebSocketUrl(): string {
    const protocol = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${protocol}//${window.location.host}/api/terminal/ws`;
  },
};
