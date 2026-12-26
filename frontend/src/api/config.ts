const TIMEOUT_KEY = 'os.request.timeout';

export const DEFAULT_TIMEOUT_MS = 15000;

export function getRequestTimeoutMs(): number {
  try {
    const raw = localStorage.getItem(TIMEOUT_KEY);
    const value = Number(raw);
    if (Number.isFinite(value) && value >= 1000 && value <= 60000) return value;
  } catch {
    // ignore
  }
  return DEFAULT_TIMEOUT_MS;
}

export function saveRequestTimeoutMs(value: number): void {
  try {
    localStorage.setItem(TIMEOUT_KEY, String(Math.max(1000, Math.min(60000, Math.round(value)))));
  } catch {
    // ignore
  }
}

export function resolveApiUrl(endpoint: string): string {
  return endpoint.startsWith('/') ? endpoint : `/${endpoint}`;
}
