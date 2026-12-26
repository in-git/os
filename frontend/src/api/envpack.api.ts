import { requestJson } from './http';
import type { EnvJob, EnvSnapshot } from './types';

export interface EnvPackageActionResult {
  job: EnvJob;
}

export const envApi = {
  getStatus(): Promise<EnvSnapshot> {
    return requestJson<EnvSnapshot>('/api/env/status');
  },

  getJobs(): Promise<EnvJob[]> {
    return requestJson<EnvJob[]>('/api/env/jobs');
  },

  getJob(id: number): Promise<EnvJob> {
    return requestJson<EnvJob>(`/api/env/jobs/${id}`);
  },

  install(id: string): Promise<EnvJob> {
    return requestJson<EnvJob>(`/api/env/packages/${encodeURIComponent(id)}/install`, {
      method: 'POST',
      body: JSON.stringify({}),
    });
  },

  uninstall(id: string, keepData = true): Promise<EnvJob> {
    return requestJson<EnvJob>(`/api/env/packages/${encodeURIComponent(id)}/uninstall`, {
      method: 'POST',
      body: JSON.stringify({ confirm: true, keepData }),
    });
  },

  start(id: string): Promise<EnvJob> {
    return requestJson<EnvJob>(`/api/env/packages/${encodeURIComponent(id)}/start`, {
      method: 'POST',
      body: JSON.stringify({}),
    });
  },

  stop(id: string): Promise<EnvJob> {
    return requestJson<EnvJob>(`/api/env/packages/${encodeURIComponent(id)}/stop`, {
      method: 'POST',
      body: JSON.stringify({}),
    });
  },

  installBundle(): Promise<EnvJob> {
    return requestJson<EnvJob>('/api/env/bundle/install', {
      method: 'POST',
      body: JSON.stringify({}),
    });
  },

  getConfig(id: string): Promise<{ path: string; content: string }> {
    return requestJson<{ path: string; content: string }>(
      `/api/env/packages/${encodeURIComponent(id)}/config`
    );
  },

  saveConfig(id: string, content: string): Promise<{ path: string }> {
    return requestJson<{ path: string }>(
      `/api/env/packages/${encodeURIComponent(id)}/config`,
      { method: 'POST', body: JSON.stringify({ content }) }
    );
  },
};
