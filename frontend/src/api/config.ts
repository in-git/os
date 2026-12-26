import type { ConnectionConfig } from './types';

const STORAGE_KEY = 'os.connection.config';

export const DEFAULT_CONNECTION_CONFIG: ConnectionConfig = {
  baseUrl: '',
  wsUrl: '',
  timeoutMs: 15000,
};

let runtimeToken = '';

export function getConnectionConfig(): ConnectionConfig {
  try {
    const raw = localStorage.getItem(STORAGE_KEY);
    if (!raw) return DEFAULT_CONNECTION_CONFIG;
    const parsed = JSON.parse(raw) as Partial<ConnectionConfig>;
    return {
      baseUrl: typeof parsed.baseUrl === 'string' ? parsed.baseUrl.replace(/\/+$/, '') : '',
      wsUrl: typeof parsed.wsUrl === 'string' ? parsed.wsUrl.trim() : '',
      timeoutMs: typeof parsed.timeoutMs === 'number' && parsed.timeoutMs >= 1000 ? parsed.timeoutMs : 15000,
    };
  } catch {
    return DEFAULT_CONNECTION_CONFIG;
  }
}

export function saveConnectionConfig(next: ConnectionConfig): void {
  const sanitized: ConnectionConfig = {
    baseUrl: next.baseUrl.trim().replace(/\/+$/, ''),
    wsUrl: next.wsUrl.trim(),
    timeoutMs: Math.max(1000, Math.min(60000, Number(next.timeoutMs) || 15000)),
  };
  localStorage.setItem(STORAGE_KEY, JSON.stringify(sanitized));
}

export function setRuntimeAuthToken(token: string): void {
  runtimeToken = token.trim();
}

export function getRuntimeAuthToken(): string {
  return runtimeToken;
}

export function resolveApiUrl(endpoint: string): string {
  const cfg = getConnectionConfig();
  const normalized = endpoint.startsWith('/') ? endpoint : `/${endpoint}`;
  return cfg.baseUrl ? `${cfg.baseUrl}${normalized}` : normalized;
}
