import { resolveApiUrl } from './config';
import { requestJson } from './http';
import type { FileEntry, FsListResponse, FsReadResponse, FsWriteResponse } from './types';

export interface UploadFilePayload {
  name: string;
  contentBase64: string;
}

export const fsApi = {
  list(dirPath: string): Promise<FsListResponse> {
    const qs = new URLSearchParams({ path: dirPath });
    return requestJson<FsListResponse>(`/api/fs/list?${qs.toString()}`);
  },

  stat(targetPath: string): Promise<FileEntry> {
    const qs = new URLSearchParams({ path: targetPath });
    return requestJson<FileEntry>(`/api/fs/stat?${qs.toString()}`);
  },

  read(filePath: string): Promise<FsReadResponse> {
    const qs = new URLSearchParams({ path: filePath });
    return requestJson<FsReadResponse>(`/api/fs/read?${qs.toString()}`);
  },

  write(filePath: string, content: string): Promise<FsWriteResponse> {
    return requestJson<FsWriteResponse>('/api/fs/write', {
      method: 'POST',
      body: JSON.stringify({ path: filePath, content }),
    });
  },

  mkdir(parentPath: string, name: string): Promise<FileEntry> {
    return requestJson<FileEntry>('/api/fs/mkdir', {
      method: 'POST',
      body: JSON.stringify({ parentPath, name }),
    });
  },

  touch(parentPath: string, name: string, content = ''): Promise<FileEntry> {
    return requestJson<FileEntry>('/api/fs/touch', {
      method: 'POST',
      body: JSON.stringify({ parentPath, name, content }),
    });
  },

  rename(targetPath: string, newName: string): Promise<FileEntry> {
    return requestJson<FileEntry>('/api/fs/rename', {
      method: 'POST',
      body: JSON.stringify({ path: targetPath, newName }),
    });
  },

  copy(sources: string[], targetDir: string): Promise<{ entries: FileEntry[] }> {
    return requestJson<{ entries: FileEntry[] }>('/api/fs/copy', {
      method: 'POST',
      body: JSON.stringify({ sources, targetDir }),
    });
  },

  move(sources: string[], targetDir: string): Promise<{ entries: FileEntry[] }> {
    return requestJson<{ entries: FileEntry[] }>('/api/fs/move', {
      method: 'POST',
      body: JSON.stringify({ sources, targetDir }),
    });
  },

  remove(paths: string[]): Promise<{ deleted: string[] }> {
    return requestJson<{ deleted: string[] }>('/api/fs/delete', {
      method: 'POST',
      body: JSON.stringify({ paths }),
    });
  },

  chmod(targetPath: string, mode: string): Promise<FileEntry> {
    return requestJson<FileEntry>('/api/fs/chmod', {
      method: 'POST',
      body: JSON.stringify({ path: targetPath, mode }),
    });
  },

  search(dirPath: string, query: string): Promise<{ entries: FileEntry[] }> {
    const qs = new URLSearchParams({ path: dirPath, q: query });
    return requestJson<{ entries: FileEntry[] }>(`/api/fs/search?${qs.toString()}`);
  },

  upload(parentPath: string, files: UploadFilePayload[]): Promise<{ entries: FileEntry[] }> {
    return requestJson<{ entries: FileEntry[] }>('/api/fs/upload', {
      method: 'POST',
      body: JSON.stringify({ parentPath, files }),
    });
  },

  getDownloadUrl(targetPath: string): string {
    const qs = new URLSearchParams({ path: targetPath });
    return resolveApiUrl(`/api/fs/download?${qs.toString()}`);
  },
};
