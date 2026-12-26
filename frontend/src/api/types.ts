export type FileEntryType = 'file' | 'directory' | 'symlink';

export interface ApiResult<T> {
  ok: boolean;
  data?: T;
  error?: string;
}

export interface FileEntry {
  name: string;
  path: string;
  type: FileEntryType;
  size: number;
  modifiedAt: string;
  createdAt: string;
  mode: string;
  owner: string;
  group: string;
  ext: string;
}

export interface FsListResponse {
  path: string;
  entries: FileEntry[];
}

export interface FsReadResponse {
  path: string;
  name: string;
  content: string;
  size: number;
  modifiedAt: string;
  encoding: string;
}

export interface FsWriteResponse {
  path: string;
  size: number;
  modifiedAt: string;
}

export interface TerminalExecRequest {
  command: string;
  cwd: string;
}

export interface TerminalExecResponse {
  stdout: string;
  stderr: string;
  exitCode: number;
  cwd: string;
}

export interface SystemInfo {
  hostname: string;
  os: string;
  kernel: string;
  arch: string;
  user: string;
  home: string;
  uptime: number;
  memoryTotal: number;
  memoryFree: number;
  rootLabel: string;
}

export interface ConnectionConfig {
  baseUrl: string;
  wsUrl: string;
  timeoutMs: number;
}
