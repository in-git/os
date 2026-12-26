import { requestJson } from './http';
import type { EnvJob, EnvSnapshot } from './types';

export interface EnvPackageActionResult {
  job: EnvJob;
}

export const envApi = {
  async getStatus(): Promise<EnvSnapshot> {
    const res = await requestJson<EnvSnapshot>('/api/env/status');
    res.catalog = (res.catalog ?? []).map((pkg) => ({
      ...pkg,
      dependsOn: pkg.dependsOn ?? [],
      conflictsWith: pkg.conflictsWith ?? [],
      ports: pkg.ports ?? [],
      commands: pkg.commands ?? [],
      env: pkg.env ?? {},
    }));
    res.installed = res.installed ?? [];
    res.jobs = res.jobs ?? [];
    res.coreBundle = res.coreBundle ?? [];
    return res;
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
