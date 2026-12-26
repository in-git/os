import { getConnectionConfig, getRuntimeAuthToken, resolveApiUrl } from './config';
import type { ApiResult } from './types';

export class ApiError extends Error {
  status: number;
  constructor(message: string, status = 0) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
  }
}

export async function requestJson<T>(
  endpoint: string,
  init: RequestInit = {}
): Promise<T> {
  const cfg = getConnectionConfig();
  const token = getRuntimeAuthToken();
  const controller = new AbortController();
  const timer = window.setTimeout(() => controller.abort(), cfg.timeoutMs);

  const headers = new Headers(init.headers);
  if (init.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }

  try {
    const res = await fetch(resolveApiUrl(endpoint), {
      ...init,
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
