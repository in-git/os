import { requestJson } from './http';
import type {
  AppDeployment,
  AppManagerStatus,
  AppRelease,
  ManagedApp,
  ManagedAppInput,
} from './types';

export const appManagerApi = {
  getStatus(): Promise<AppManagerStatus> {
    return requestJson<AppManagerStatus>('/api/appmgr/status');
  },

  listApps(): Promise<ManagedApp[]> {
    return requestJson<ManagedApp[]>('/api/appmgr/apps');
  },

  createApp(input: ManagedAppInput): Promise<ManagedApp> {
    return requestJson<ManagedApp>('/api/appmgr/apps', {
      method: 'POST',
      body: JSON.stringify(input),
    });
  },

  updateApp(id: string, input: ManagedAppInput): Promise<ManagedApp> {
    return requestJson<ManagedApp>(`/api/appmgr/apps/${encodeURIComponent(id)}`, {
      method: 'PUT',
      body: JSON.stringify(input),
    });
  },

  deleteApp(id: string): Promise<unknown> {
    return requestJson(`/api/appmgr/apps/${encodeURIComponent(id)}`, { method: 'DELETE' });
  },

  getNginxConfig(id: string): Promise<string> {
    return requestJson<string>(`/api/appmgr/apps/${encodeURIComponent(id)}/nginx`);
  },

  deploy(id: string): Promise<AppDeployment> {
    return requestJson<AppDeployment>(`/api/appmgr/apps/${encodeURIComponent(id)}/deploy`, {
      method: 'POST',
    });
  },

  rollback(id: string, releaseId: string): Promise<AppDeployment> {
    return requestJson<AppDeployment>(`/api/appmgr/apps/${encodeURIComponent(id)}/rollback`, {
      method: 'POST',
      body: JSON.stringify({ releaseId }),
    });
  },

  start(id: string): Promise<unknown> {
    return requestJson(`/api/appmgr/apps/${encodeURIComponent(id)}/start`, { method: 'POST' });
  },

  stop(id: string): Promise<unknown> {
    return requestJson(`/api/appmgr/apps/${encodeURIComponent(id)}/stop`, { method: 'POST' });
  },

  listReleases(id: string): Promise<AppRelease[]> {
    return requestJson<AppRelease[]>(`/api/appmgr/apps/${encodeURIComponent(id)}/releases`);
  },

  listDeployments(appId?: string): Promise<AppDeployment[]> {
    const suffix = appId ? `/apps/${encodeURIComponent(appId)}/deployments` : '/deployments';
    return requestJson<AppDeployment[]>(`/api/appmgr${suffix}`);
  },
};
