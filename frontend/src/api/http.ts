import { getRequestTimeoutMs, resolveApiUrl } from './config';
import type { ApiResult } from './types';

export class ApiError extends Error {
  status: number;
  constructor(message: string, status = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

type RequestOptions = RequestInit & { skipAuth?: boolean };

let csrfToken = '';
let unauthorizedHandler: (() => void) | null = null;

export function setCsrfToken(token: string): void {
  csrfToken = token.trim();
}

export function getCsrfToken(): string {
  return csrfToken;
}

export function clearCsrfToken(): void {
  csrfToken = '';
}

export function setUnauthorizedHandler(handler: (() => void) | null): void {
  unauthorizedHandler = handler;
}

export async function requestJson<T>(
  endpoint: string,
  init: RequestOptions = {}
): Promise<T> {
  const { skipAuth = false, ...fetchInit } = init;
  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), getRequestTimeoutMs());

  const headers = new Headers(fetchInit.headers);
  if (fetchInit.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const method = (fetchInit.method || 'GET').toUpperCase();
  if (!skipAuth && csrfToken && method !== 'GET' && method !== 'HEAD') {
    headers.set('X-CSRF-Token', csrfToken);
  }

  try {
    const res = await fetch(resolveApiUrl(endpoint), {
      ...fetchInit,
      credentials: 'include',
      headers,
      signal: controller.signal,
    });

    const contentType = res.headers.get('content-type') || '';
    if (!contentType.includes('application/json')) {
      if (!res.ok) throw new ApiError(`请求失败 (${res.status})`, res.status);
      throw new ApiError('响应格式无效', res.status);
    }

    const payload = (await res.json()) as ApiResult<T>;
    if (!res.ok || !payload.ok) {
      if (res.status === 401 && !skipAuth) {
        clearCsrfToken();
        unauthorizedHandler?.();
      }
      throw new ApiError(payload.error || `请求失败 (${res.status})`, res.status);
    }
    return payload.data as T;
  } catch (err) {
    if (err instanceof ApiError) throw err;
    if (err instanceof DOMException && err.name === 'AbortError') {
      throw new ApiError('请求超时', 408);
    }
    throw new ApiError(err instanceof Error ? err.message : '网络连接失败', 0);
  } finally {
    window.clearTimeout(timer);
  }
}
