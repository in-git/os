import { requestJson } from './http';
import type { SystemInfo, SystemStatus } from './types';

export const systemApi = {
  ping(): Promise<{ status: string; timestamp: string }> {
    return requestJson<{ status: string; timestamp: string }>('/api/system/ping');
  },

  getInfo(): Promise<SystemInfo> {
    return requestJson<SystemInfo>('/api/system/info');
  },

  getStatus(): Promise<SystemStatus> {
    return requestJson<SystemStatus>('/api/system/status');
  },
};
