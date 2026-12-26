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

export interface Account {
  id: number;
  username: string;
  role: string;
  createdAt?: string;
  csrfToken?: string;
}

export interface AuthStatus {
  initialized: boolean;
}

export type FirewallDirection = 'ingress' | 'egress';
export type FirewallProtocol = 'tcp' | 'udp';
export type FirewallAction = 'accept' | 'drop' | 'reject';

export interface FirewallRule {
  id: string;
  direction: FirewallDirection;
  port: number;
  portEnd: number;
  protocol: FirewallProtocol;
  action: FirewallAction;
  addresses: string[];
  comment: string;
  enabled: boolean;
  priority: number;
  builtin: boolean;
  updatedAt: string;
}

export interface ListeningPort {
  port: number;
  protocol: string;
  address: string;
  process: string;
  state: string;
  exposed: boolean;
}

export interface FirewallStatus {
  mode: string;
  host: string;
  defaultInput: 'drop' | 'accept';
  defaultOutput: 'drop' | 'accept';
  ruleCount: number;
  portCount: number;
  canApply: boolean;
  version: number;
  updatedAt: string;
}

export interface FirewallChange {
  id: number;
  actor: string;
  action: string;
  target: string;
  status: number;
  error: string;
  createdAt: string;
  before?: FirewallRule[];
  after?: FirewallRule[];
}

export interface EnvPackage {
  id: string;
  name: string;
  category: 'database' | 'runtime' | 'web' | 'tool';
  version: string;
  description: string;
  sizeMB: number;
  dependsOn: string[];
  conflictsWith: string[];
  ports: number[];
  sensitive: boolean;
  commands: string[];
  installDir: string;
  configPath: string;
  logPath: string;
  dataPath: string;
  serviceName: string;
  env: Record<string, string>;
}

export interface EnvInstalled {
  id: string;
  version: string;
  status: 'installed' | 'running' | 'stopped';
  installedAt: string;
  updatedAt: string;
}

export interface EnvJob {
  id: number;
  packageId: string;
  action: 'install' | 'uninstall' | 'start' | 'stop' | 'bundle';
  status: 'queued' | 'running' | 'succeeded' | 'failed';
  progress: number;
  message: string;
  logs: string[];
  error: string;
  createdAt: string;
  updatedAt: string;
}

export interface EnvSnapshot {
  backend: 'simulate' | 'ssh-apt' | string;
  host: string;
  catalog: EnvPackage[];
  installed: EnvInstalled[];
  jobs: EnvJob[];
  coreBundle: string[];
}
