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

export interface AppManagerStatus {
  mode: 'simulate' | 'ssh-nginx' | string;
  host: string;
  appCount: number;
  runningCount: number;
  deployCount: number;
  canApply: boolean;
  updatedAt: string;
}

export type AppRuntime = 'static' | 'nodejs' | 'java' | 'python' | 'go' | 'docker';
export type AppDatabase = 'none' | 'mysql' | 'postgres' | 'redis' | 'mongodb' | 'sqlite';
export type AppCertificate = 'none' | 'letsencrypt' | 'custom';

export interface ManagedApp {
  id: string;
  title: string;
  runtime: AppRuntime;
  kind: 'static' | 'backend';
  environment: 'prod' | 'staging';
  rootDir: string;
  database: AppDatabase;
  certificate: AppCertificate;
  certFile: string;
  keyFile: string;
  source: string;
  buildCommand: string;
  startCommand: string;
  runtimeVersion: string;
  jarPath: string;
  outputDir: string;
  dockerfile: string;
  port: number;
  healthPath: string;
  domain: string;
  pathPrefix: string;
  https: boolean;
  webSocket: boolean;
  spa: boolean;
  envVars: Record<string, string>;
  status: 'stopped' | 'running' | 'deploying' | 'failed';
  currentReleaseId: string;
  createdAt: string;
  updatedAt: string;
}

export interface ManagedAppInput {
  title: string;
  runtime: AppRuntime;
  environment: 'prod' | 'staging';
  rootDir: string;
  database: AppDatabase;
  certificate: AppCertificate;
  certFile: string;
  keyFile: string;
  buildCommand: string;
  startCommand: string;
  runtimeVersion: string;
  jarPath: string;
  outputDir: string;
  dockerfile: string;
  port: number;
  healthPath: string;
  domain: string;
  pathPrefix: string;
  webSocket: boolean;
  spa: boolean;
  envVars: Record<string, string>;
}

export interface AppRelease {
  id: string;
  appId: string;
  version: number;
  commit: string;
  image: string;
  status: 'running' | 'success' | 'failed';
  createdAt: string;
}

export interface AppDeployment {
  id: string;
  appId: string;
  releaseId: string;
  trigger: 'manual' | 'webhook' | 'rollback';
  status: 'queued' | 'running' | 'success' | 'failed';
  logs: string[];
  error: string;
  createdAt: string;
  finishedAt: string;
}

export interface DiskMount {
  device: string;
  path: string;
  fsType: string;
  total: number;
  used: number;
  free: number;
  usage: number;
}

export interface HostStatus {
  hostname: string;
  os: string;
  kernel: string;
  arch: string;
  user: string;
  home: string;
  uptime: number;
}

export interface CPUStatus {
  model: string;
  cores: number;
  usage: number;
  load1: number;
  load5: number;
  load15: number;
}

export interface MemoryStatus {
  total: number;
  used: number;
  free: number;
  cached: number;
  available: number;
  usage: number;
}

export interface SwapStatus {
  total: number;
  used: number;
  usage: number;
}

export interface NetInterfaceStatus {
  name: string;
  address: string;
  state: string;
  rxBytes: number;
  txBytes: number;
  rxSpeed: number;
  txSpeed: number;
}

export interface NetworkStatus {
  connected: boolean;
  interfaces: NetInterfaceStatus[];
}

export interface ServiceStatus {
  name: string;
  description: string;
  state: 'running' | 'stopped' | 'installed' | string;
  category: 'core' | 'environment' | string;
}

export interface ProcessStatus {
  pid: number;
  name: string;
  user: string;
  cpu: number;
  memory: number;
  state: string;
}

export interface HealthCheck {
  name: string;
  status: 'ok' | 'warning' | 'error';
  detail: string;
  latencyMs: number;
}

export interface SystemStatus {
  status: 'healthy' | 'warning' | 'critical';
  updatedAt: string;
  host: HostStatus;
  cpu: CPUStatus;
  memory: MemoryStatus;
  swap: SwapStatus;
  disks: DiskMount[];
  network: NetworkStatus;
  services: ServiceStatus[];
  processes: ProcessStatus[];
  checks: HealthCheck[];
}
