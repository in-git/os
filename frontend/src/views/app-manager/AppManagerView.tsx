import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Coffee,
  Code2,
  Container,
  Cpu,
  Eye,
  FileText,
  Globe,
  Hexagon,
  History,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Square,
  Terminal,
  Trash2,
} from 'lucide-react';
import { appManagerApi } from '../../api';
import type {
  AppCertificate,
  AppDatabase,
  AppDeployment,
  AppManagerStatus,
  AppRelease,
  AppRuntime,
  ManagedApp,
  ManagedAppInput,
} from '../../api/types';
import { Button, ConfirmDialog, IconButton, Input, Modal, PathPickerField } from '../../components';
import { useOs } from '../../store/osContext';

interface EnvRow {
  key: string;
  value: string;
}

interface FormState {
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
  port: string;
  healthPath: string;
  domain: string;
  pathPrefix: string;
  webSocket: boolean;
  spa: boolean;
  envRows: EnvRow[];
}

const RUNTIME_OPTIONS: Array<{
  id: AppRuntime;
  label: string;
  icon: typeof Code2;
  defaults: Partial<FormState>;
}> = [
  {
    id: 'static',
    label: '静态页面',
    icon: Globe,
    defaults: { startCommand: '', runtimeVersion: '', jarPath: '', dockerfile: 'Dockerfile', port: '', spa: true, webSocket: false },
  },
  {
    id: 'nodejs',
    label: 'Node.js',
    icon: Hexagon,
    defaults: { runtimeVersion: '22-alpine', buildCommand: 'npm install', startCommand: 'npm start', port: '3000', healthPath: '/health', outputDir: 'dist', jarPath: '', dockerfile: 'Dockerfile', spa: false },
  },
  {
    id: 'java',
    label: 'Java',
    icon: Coffee,
    defaults: { runtimeVersion: '17-jdk', buildCommand: 'mvn -q package -DskipTests', jarPath: 'app.jar', startCommand: 'java -jar app.jar', port: '8080', healthPath: '/health', spa: false },
  },
  {
    id: 'python',
    label: 'Python',
    icon: Terminal,
    defaults: { runtimeVersion: '3.12-slim', buildCommand: '', startCommand: 'python app.py', port: '8000', healthPath: '/health', jarPath: '', spa: false },
  },
  {
    id: 'go',
    label: 'Go',
    icon: Cpu,
    defaults: { runtimeVersion: '1.23-alpine', buildCommand: 'go build -o app .', startCommand: './app', port: '8080', healthPath: '/health', jarPath: '', spa: false },
  },
  {
    id: 'docker',
    label: 'Docker',
    icon: Container,
    defaults: { dockerfile: 'Dockerfile', buildCommand: '', startCommand: '', runtimeVersion: '', jarPath: '', port: '3000', healthPath: '/health', spa: false },
  },
];

const RUNTIME_LABEL: Record<AppRuntime, string> = {
  static: '静态页面', nodejs: 'Node.js', java: 'Java', python: 'Python', go: 'Go', docker: 'Docker',
};

const DATABASE_LABEL: Record<AppDatabase, string> = {
  none: '无', mysql: 'MySQL', postgres: 'PostgreSQL', redis: 'Redis', mongodb: 'MongoDB', sqlite: 'SQLite',
};

const CERTIFICATE_LABEL: Record<AppCertificate, string> = {
  none: '无', letsencrypt: "Let's Encrypt", custom: '自有证书',
};

const emptyForm = (): FormState => ({
  title: '',
  runtime: 'static',
  environment: 'prod',
  rootDir: '',
  database: 'none',
  certificate: 'none',
  certFile: '',
  keyFile: '',
  buildCommand: '',
  startCommand: '',
  runtimeVersion: '',
  jarPath: '',
  outputDir: 'dist',
  dockerfile: 'Dockerfile',
  port: '',
  healthPath: '/health',
  domain: '',
  pathPrefix: '/',
  webSocket: false,
  spa: true,
  envRows: [],
});

function formFromApp(app: ManagedApp): FormState {
  return {
    title: app.title,
    runtime: app.runtime,
    environment: app.environment,
    rootDir: app.rootDir,
    database: app.database,
    certificate: app.certificate,
    certFile: app.certFile,
    keyFile: app.keyFile,
    buildCommand: app.buildCommand,
    startCommand: app.startCommand,
    runtimeVersion: app.runtimeVersion,
    jarPath: app.jarPath,
    outputDir: app.outputDir,
    dockerfile: app.dockerfile,
    port: String(app.port || ''),
    healthPath: app.healthPath,
    domain: app.domain,
    pathPrefix: app.pathPrefix,
    webSocket: app.webSocket,
    spa: app.spa,
    envRows: Object.entries(app.envVars || {}).map(([key, value]) => ({ key, value })),
  };
}

function isSafePath(p: string): boolean {
  return /^\/[a-zA-Z0-9._~/-]+$/.test(p) && !p.includes('..') && !p.includes('//');
}

function validateForm(form: FormState): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!form.title.trim() || [...form.title.trim()].length > 48) errors.title = '标题不能为空且不超过 48 字符';
  if (!isSafePath(form.rootDir.trim())) errors.rootDir = '根目录不能为空且必须为有效绝对路径';
  if (!form.database) errors.database = '请选择数据库';
  if (!form.runtime) errors.runtime = '请选择应用类型';
  if (form.domain.trim() && !/^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$/.test(form.domain.trim()) && form.domain.trim() !== 'localhost') {
    errors.domain = '域名格式无效';
  }
  if (form.pathPrefix.trim() && !/^\/[a-zA-Z0-9._~/-]*$/.test(form.pathPrefix.trim())) errors.pathPrefix = '路径前缀无效';
  if (form.runtime !== 'static') {
    const port = Number(form.port);
    if (!Number.isInteger(port) || port < 1 || port > 65535) errors.port = '端口需在 1-65535 之间';
    if (form.buildCommand.trim() && !/^[a-zA-Z0-9 _./:=@+-]{0,256}$/.test(form.buildCommand.trim())) errors.buildCommand = '命令包含不允许的字符';
    if (form.startCommand.trim() && !/^[a-zA-Z0-9 _./:=@+-]{0,256}$/.test(form.startCommand.trim())) errors.startCommand = '命令包含不允许的字符';
    if (form.runtimeVersion.trim() && !/^[a-zA-Z0-9._-]{1,32}$/.test(form.runtimeVersion.trim())) errors.runtimeVersion = '版本格式无效';
    const keys = new Set<string>();
    for (const row of form.envRows) {
      if (!row.key.trim()) continue;
      if (!/^[A-Za-z_][A-Za-z0-9_]*$/.test(row.key.trim())) {
        errors.envRows = `变量名无效: ${row.key}`;
        break;
      }
      if (keys.has(row.key.trim())) {
        errors.envRows = `变量名重复: ${row.key}`;
        break;
      }
      keys.add(row.key.trim());
    }
  }
  if (form.certificate === 'letsencrypt' && !form.domain.trim()) errors.domain = '自动证书需绑定域名';
  if (form.certificate === 'custom' && (!isSafePath(form.certFile.trim()) || !isSafePath(form.keyFile.trim()))) {
    errors.certFile = '证书与私钥路径无效';
  }
  return errors;
}

function toInput(form: FormState): ManagedAppInput {
  const isStatic = form.runtime === 'static';
  const envVars: Record<string, string> = {};
  if (!isStatic) {
    for (const row of form.envRows) {
      if (row.key.trim()) envVars[row.key.trim()] = row.value;
    }
  }
  return {
    title: form.title.trim(),
    runtime: form.runtime,
    environment: form.environment,
    rootDir: form.rootDir.trim(),
    database: form.database,
    certificate: form.certificate,
    certFile: form.certFile.trim(),
    keyFile: form.keyFile.trim(),
    buildCommand: isStatic ? '' : form.buildCommand.trim(),
    startCommand: isStatic ? '' : form.startCommand.trim(),
    runtimeVersion: isStatic ? '' : form.runtimeVersion.trim(),
    jarPath: isStatic ? '' : form.jarPath.trim(),
    outputDir: isStatic ? '' : form.outputDir.trim() || 'dist',
    dockerfile: form.dockerfile.trim() || 'Dockerfile',
    port: isStatic ? 0 : Number(form.port) || 3000,
    healthPath: isStatic ? '' : form.healthPath.trim() || '/health',
    domain: form.domain.trim(),
    pathPrefix: form.pathPrefix.trim() || '/',
    webSocket: form.webSocket,
    spa: form.spa,
    envVars,
  };
}

function statusClass(status: ManagedApp['status']): string {
  if (status === 'running') return 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300';
  if (status === 'deploying') return 'bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300';
  if (status === 'failed') return 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300';
  return 'bg-slate-100 text-slate-600 dark:bg-slate-800 dark:text-slate-300';
}

const STATUS_LABEL: Record<ManagedApp['status'], string> = {
  running: '运行中', deploying: '部署中', failed: '失败', stopped: '已停止',
};

const TRIGGER_LABEL: Record<AppDeployment['trigger'], string> = {
  manual: '手动', webhook: 'Webhook', rollback: '回滚',
};

function timeText(value: string): string {
  if (!value) return '—';
  return new Date(value).toLocaleString('zh-CN', { hour12: false });
}

const selectClass = 'h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF] disabled:opacity-50';

export function AppManagerView() {
  const { pushToast } = useOs();
  const [status, setStatus] = useState<AppManagerStatus | null>(null);
  const [apps, setApps] = useState<ManagedApp[]>([]);
  const [deployments, setDeployments] = useState<AppDeployment[]>([]);
  const [tab, setTab] = useState<'apps' | 'deployments'>('apps');
  const [runtimeFilter, setRuntimeFilter] = useState<'all' | AppRuntime>('all');
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);

  const [editor, setEditor] = useState<{ app?: ManagedApp } | null>(null);
  const [form, setForm] = useState<FormState>(emptyForm());
  const [formErrors, setFormErrors] = useState<Record<string, string>>({});
  const [detail, setDetail] = useState<{ app: ManagedApp; tab: 'deployments' | 'releases' } | null>(null);
  const [detailDeployments, setDetailDeployments] = useState<AppDeployment[]>([]);
  const [detailReleases, setDetailReleases] = useState<AppRelease[]>([]);
  const [selectedDeployment, setSelectedDeployment] = useState<AppDeployment | null>(null);
  const [nginxModal, setNginxModal] = useState<{ name: string; config: string } | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<ManagedApp | null>(null);
  const [rollbackTarget, setRollbackTarget] = useState<{ app: ManagedApp; release: AppRelease } | null>(null);

  const load = useCallback(async () => {
    try {
      const [s, a, d] = await Promise.all([
        appManagerApi.getStatus(),
        appManagerApi.listApps(),
        appManagerApi.listDeployments(),
      ]);
      setStatus(s);
      setApps(a);
      setDeployments(d);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '加载应用列表失败');
    } finally {
      setLoading(false);
    }
  }, [pushToast]);

  useEffect(() => {
    void load();
  }, [load]);

  const hasActiveDeployment = useMemo(
    () => deployments.some((d) => d.status === 'queued' || d.status === 'running'),
    [deployments]
  );

  useEffect(() => {
    if (!hasActiveDeployment) return;
    const timer = window.setInterval(() => void load(), 900);
    return () => window.clearInterval(timer);
  }, [hasActiveDeployment, load]);

  const mutate = async (fn: () => Promise<unknown>, message: string) => {
    setBusy(true);
    try {
      await fn();
      await load();
      pushToast('success', message);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '操作失败');
      throw err;
    } finally {
      setBusy(false);
    }
  };

  const openCreate = () => {
    setEditor({});
    setForm(emptyForm());
    setFormErrors({});
  };

  const openEdit = (app: ManagedApp) => {
    setEditor({ app });
    setForm(formFromApp(app));
    setFormErrors({});
  };

  const selectRuntime = (runtime: AppRuntime) => {
    const option = RUNTIME_OPTIONS.find((o) => o.id === runtime);
    if (!option) return;
    setForm((prev) => ({ ...prev, runtime, ...option.defaults }));
    setFormErrors({});
  };

  const submitForm = (e: FormEvent) => {
    e.preventDefault();
    const errors = validateForm(form);
    setFormErrors(errors);
    if (Object.keys(errors).length > 0) return;
    const payload = toInput(form);
    const target = editor?.app;
    void mutate(
      () => target ? appManagerApi.updateApp(target.id, payload) : appManagerApi.createApp(payload),
      target ? '应用配置已更新' : '应用已创建'
    ).then(() => setEditor(null)).catch(() => {});
  };

  const openDetail = async (app: ManagedApp, activeTab: 'deployments' | 'releases' = 'deployments') => {
    setDetail({ app, tab: activeTab });
    setDetailDeployments([]);
    setDetailReleases([]);
    setSelectedDeployment(null);
    try {
      const [d, r] = await Promise.all([
        appManagerApi.listDeployments(app.id),
        appManagerApi.listReleases(app.id),
      ]);
      setDetailDeployments(d);
      setDetailReleases(r);
      setSelectedDeployment(d[0] ?? null);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '加载应用记录失败');
    }
  };

  const openNginx = async (app: ManagedApp) => {
    try {
      const config = await appManagerApi.getNginxConfig(app.id);
      setNginxModal({ name: app.title, config });
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '读取 Nginx 配置失败');
    }
  };

  const visibleApps = apps.filter((a) => runtimeFilter === 'all' || a.runtime === runtimeFilter);
  const appNameById = useMemo(() => {
    const map: Record<string, string> = {};
    for (const a of apps) map[a.id] = a.title;
    return map;
  }, [apps]);

  const isStatic = form.runtime === 'static';

  return (
    <div className="h-full flex flex-col text-slate-800 dark:text-slate-100">
      {tab === 'apps' && (
        <div className="flex items-center px-4 pt-2.5 pb-2 border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-50/60 dark:bg-slate-900/35">
          <div className="flex items-center gap-0.5 p-0.5 rounded-lg bg-slate-200/70 dark:bg-slate-800/80 overflow-x-auto max-w-full">
            {(['all', ...RUNTIME_OPTIONS.map((o) => o.id)] as const).map((key) => (
              <button
                key={key}
                type="button"
                onClick={() => setRuntimeFilter(key)}
                className={`px-2.5 h-6.5 rounded-md text-xs whitespace-nowrap transition-colors cursor-pointer ${
                  runtimeFilter === key
                    ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-white font-medium shadow-sm'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
                }`}
              >
                {key === 'all' ? '全部' : RUNTIME_LABEL[key]}
              </button>
            ))}
          </div>
        </div>
      )}
      <div className="flex items-center justify-between gap-2 px-4 py-2.5 border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-50/60 dark:bg-slate-900/35">
        <div className="flex items-center gap-2.5">
          <span className="inline-flex items-center gap-1.5 h-7 px-2.5 rounded-md border border-slate-200 dark:border-slate-700 bg-white/80 dark:bg-slate-900/75 text-xs font-medium text-slate-700 dark:text-slate-200">
            <span className="w-1.5 h-1.5 rounded-full bg-[#0067C0] dark:bg-[#4CC2FF]" />
            {status?.mode === 'ssh-nginx' ? `远程 Linux · ${status.host}` : '模拟主机'}
          </span>
          <div className="flex items-center gap-0.5 p-0.5 rounded-lg bg-slate-200/70 dark:bg-slate-800/80">
            {(['apps', 'deployments'] as const).map((key) => (
              <button
                key={key}
                type="button"
                onClick={() => setTab(key)}
                className={`px-3 h-6.5 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                  tab === key
                    ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-white shadow-sm'
                    : 'text-slate-600 dark:text-slate-400 hover:text-slate-900 dark:hover:text-slate-100'
                }`}
              >
                {key === 'apps' ? `应用 ${apps.length}` : `部署记录 ${deployments.length}`}
              </button>
            ))}
          </div>
        </div>
        <div className="flex items-center gap-1.5">
          <IconButton label="刷新" size="sm" onClick={() => void load()}>
            <RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />
          </IconButton>
          <Button variant="primary" size="sm" icon={<Plus className="w-3.5 h-3.5" />} onClick={openCreate}>
            新建应用
          </Button>
        </div>
      </div>

      <div className="flex-1 overflow-auto px-4 py-3">
        {tab === 'apps' ? (
          <table className="w-full text-xs border-collapse">
            <thead className="sticky top-0 z-10 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-200 dark:border-slate-700/80">
                <th className="text-left font-medium py-2 pl-2">标题</th>
                <th className="text-left font-medium py-2">类型 / 根目录</th>
                <th className="text-left font-medium py-2 w-24">数据库</th>
                <th className="text-left font-medium py-2">域名 / 证书</th>
                <th className="text-left font-medium py-2 w-22">状态</th>
                <th className="text-left font-medium py-2 w-24">操作</th>
                <th className="text-right font-medium py-2 pr-2 w-72">管理</th>
              </tr>
            </thead>
            <tbody>
              {visibleApps.map((app) => (
                <tr
                  key={app.id}
                  className="border-b border-slate-200/70 dark:border-slate-800 hover:bg-slate-100/70 dark:hover:bg-slate-800/50"
                >
                  <td className="py-2 pl-2">
                    <div className="font-medium text-slate-900 dark:text-slate-100">{app.title}</div>
                    <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400">{app.environment} · {app.id}</div>
                  </td>
                  <td className="py-2">
                    <div className="text-slate-700 dark:text-slate-200">{RUNTIME_LABEL[app.runtime] || app.runtime}</div>
                    <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400 truncate max-w-[200px]">{app.rootDir}</div>
                  </td>
                  <td className="py-2 text-slate-600 dark:text-slate-300">{DATABASE_LABEL[app.database] || app.database}</td>
                  <td className="py-2 font-mono text-slate-600 dark:text-slate-300 truncate max-w-[220px]">
                    {app.domain ? `${app.https ? 'https' : 'http'}://${app.domain}${app.pathPrefix === '/' ? '' : app.pathPrefix}` : '—'}
                    {app.certificate !== 'none' && (
                      <span className="ml-1.5 font-sans text-[10px] text-emerald-600 dark:text-emerald-400">{CERTIFICATE_LABEL[app.certificate]}</span>
                    )}
                  </td>
                  <td className="py-2">
                    <span className={`inline-flex px-2 py-0.5 rounded text-[11px] font-medium ${statusClass(app.status)}`}>
                      {STATUS_LABEL[app.status]}
                    </span>
                  </td>
                  <td className="py-2">
                    <div className="flex items-center gap-1">
                      <Button size="sm" variant="primary" disabled={busy || app.status === 'deploying'} onClick={() => {
                        void mutate(() => appManagerApi.deploy(app.id), '部署已触发').catch(() => {});
                      }}>
                        部署
                      </Button>
                      {app.status === 'running' ? (
                        <IconButton label="停止" size="sm" disabled={busy} onClick={() => {
                          void mutate(() => appManagerApi.stop(app.id), '应用已停止').catch(() => {});
                        }}>
                          <Square className="w-3.5 h-3.5" />
                        </IconButton>
                      ) : (
                        <IconButton label="启动" size="sm" disabled={busy || !app.currentReleaseId} onClick={() => {
                          void mutate(() => appManagerApi.start(app.id), '应用已启动').catch(() => {});
                        }}>
                          <Play className="w-3.5 h-3.5" />
                        </IconButton>
                      )}
                    </div>
                  </td>
                  <td className="py-2 pr-2">
                    <div className="flex items-center justify-end gap-0.5">
                      <Button size="sm" variant="ghost" icon={<History className="w-3.5 h-3.5" />} onClick={() => void openDetail(app, 'deployments')}>日志</Button>
                      <Button size="sm" variant="ghost" icon={<RotateCcw className="w-3.5 h-3.5" />} onClick={() => void openDetail(app, 'releases')}>版本</Button>
                      <IconButton label="Nginx 配置" size="sm" onClick={() => void openNginx(app)}><FileText className="w-3.5 h-3.5" /></IconButton>
                      <IconButton label="编辑" size="sm" onClick={() => openEdit(app)}><Pencil className="w-3.5 h-3.5" /></IconButton>
                      <IconButton label="删除" size="sm" onClick={() => setDeleteTarget(app)}><Trash2 className="w-3.5 h-3.5 text-rose-500" /></IconButton>
                    </div>
                  </td>
                </tr>
              ))}
              {visibleApps.length === 0 && (
                <tr><td colSpan={7} className="py-10 text-center text-slate-400 dark:text-slate-500">暂无应用</td></tr>
              )}
            </tbody>
          </table>
        ) : (
          <table className="w-full text-xs border-collapse">
            <thead className="sticky top-0 z-10 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
              <tr className="border-b border-slate-200 dark:border-slate-700/80">
                <th className="text-left font-medium py-2 pl-2 w-36">时间</th>
                <th className="text-left font-medium py-2">应用</th>
                <th className="text-left font-medium py-2 w-20">触发</th>
                <th className="text-left font-medium py-2 w-24">状态</th>
                <th className="text-left font-medium py-2">错误</th>
                <th className="text-right font-medium py-2 pr-2 w-20">日志</th>
              </tr>
            </thead>
            <tbody>
              {deployments.map((dep) => (
                <tr key={dep.id} className="border-b border-slate-200/70 dark:border-slate-800 hover:bg-slate-100/70 dark:hover:bg-slate-800/50">
                  <td className="py-2 pl-2 font-mono text-[11px] text-slate-500 dark:text-slate-400">{timeText(dep.createdAt)}</td>
                  <td className="py-2">{appNameById[dep.appId] || dep.appId}</td>
                  <td className="py-2 text-slate-600 dark:text-slate-300">{TRIGGER_LABEL[dep.trigger] || dep.trigger}</td>
                  <td className="py-2">
                    <span className={`inline-flex px-2 py-0.5 rounded text-[11px] font-medium ${
                      dep.status === 'success'
                        ? 'bg-emerald-50 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                        : dep.status === 'failed'
                          ? 'bg-rose-50 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                          : 'bg-sky-50 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300'
                    }`}>
                      {dep.status === 'success' ? '成功' : dep.status === 'failed' ? '失败' : '进行中'}
                    </span>
                  </td>
                  <td className="py-2 text-rose-600 dark:text-rose-400 truncate max-w-[260px]">{dep.error || '—'}</td>
                  <td className="py-2 pr-2 text-right">
                    <Button size="sm" variant="ghost" icon={<Eye className="w-3.5 h-3.5" />} onClick={() => setSelectedDeployment(dep)}>查看</Button>
                  </td>
                </tr>
              ))}
              {deployments.length === 0 && (
                <tr><td colSpan={6} className="py-10 text-center text-slate-400 dark:text-slate-500">暂无部署记录</td></tr>
              )}
            </tbody>
          </table>
        )}
      </div>

      <Modal
        open={editor !== null}
        title={editor?.app ? `编辑应用 · ${editor.app.title}` : '新建应用'}
        widthClass="max-w-3xl"
        onClose={() => setEditor(null)}
        footer={
          <>
            <Button variant="secondary" onClick={() => setEditor(null)}>取消</Button>
            <Button type="submit" form="app-form" variant="primary" disabled={busy}>
              {editor?.app ? '保存' : '创建'}
            </Button>
          </>
        }
      >
        <form id="app-form" onSubmit={submitForm} className="flex flex-col gap-4">
          <div className="flex flex-col gap-2">
            <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">应用类型</span>
            <div className="grid grid-cols-6 gap-2">
              {RUNTIME_OPTIONS.map((opt) => {
                const Icon = opt.icon;
                const selected = form.runtime === opt.id;
                return (
                  <button
                    key={opt.id}
                    type="button"
                    disabled={Boolean(editor?.app)}
                    onClick={() => selectRuntime(opt.id)}
                    className={`flex flex-col items-center gap-1.5 py-2.5 px-1 rounded-lg border transition-colors cursor-pointer disabled:opacity-60 ${
                      selected
                        ? 'border-[#0067C0] dark:border-[#4CC2FF] bg-[#0067C0]/10 dark:bg-[#4CC2FF]/15 text-[#0067C0] dark:text-[#4CC2FF]'
                        : 'border-slate-200 dark:border-slate-700 text-slate-600 dark:text-slate-300 hover:bg-slate-100 dark:hover:bg-slate-800'
                    }`}
                  >
                    <Icon className="w-4.5 h-4.5" />
                    <span className="text-[11px] font-medium">{opt.label}</span>
                  </button>
                );
              })}
            </div>
          </div>

          <div className="grid grid-cols-3 gap-3">
            <Input label="标题" maxLength={48} value={form.title} error={formErrors.title} onChange={(e) => setForm({ ...form, title: e.target.value })} />
            <PathPickerField label="根目录" mode="directory" placeholder="/home/dev/projects/app" value={form.rootDir} error={formErrors.rootDir} onChange={(rootDir) => setForm({ ...form, rootDir })} />
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">数据库</label>
              <select
                value={form.database}
                onChange={(e) => setForm({ ...form, database: e.target.value as AppDatabase })}
                className={selectClass}
              >
                {Object.entries(DATABASE_LABEL).map(([k, label]) => <option key={k} value={k}>{label}</option>)}
              </select>
              {formErrors.database && <span role="alert" className="text-xs text-rose-600 dark:text-rose-400">{formErrors.database}</span>}
            </div>
          </div>

          <div className="flex flex-col gap-2.5 pt-3 border-t border-slate-200/80 dark:border-slate-700/70">
            <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">{RUNTIME_LABEL[form.runtime]} 配置</span>
            {isStatic ? (
              <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                <input type="checkbox" checked={form.spa} onChange={(e) => setForm({ ...form, spa: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
                SPA 回退
              </label>
            ) : (
              <>
                <div className="grid grid-cols-3 gap-3">
                  {(form.runtime === 'nodejs' || form.runtime === 'java' || form.runtime === 'python' || form.runtime === 'go') && (
                    <Input
                      label={form.runtime === 'java' ? 'JDK 版本' : form.runtime === 'nodejs' ? 'Node 版本' : form.runtime === 'python' ? 'Python 版本' : 'Go 版本'}
                      value={form.runtimeVersion}
                      error={formErrors.runtimeVersion}
                      onChange={(e) => setForm({ ...form, runtimeVersion: e.target.value })}
                    />
                  )}
                  {form.runtime === 'docker' && (
                    <Input label="Dockerfile" value={form.dockerfile} onChange={(e) => setForm({ ...form, dockerfile: e.target.value })} />
                  )}
                  <Input label="构建命令" value={form.buildCommand} error={formErrors.buildCommand} onChange={(e) => setForm({ ...form, buildCommand: e.target.value })} />
                  <Input label="端口" type="number" min={1} max={65535} value={form.port} error={formErrors.port} onChange={(e) => setForm({ ...form, port: e.target.value })} />
                </div>
                <div className="grid grid-cols-3 gap-3">
                  <Input label="启动命令" value={form.startCommand} error={formErrors.startCommand} onChange={(e) => setForm({ ...form, startCommand: e.target.value })} />
                  {form.runtime === 'java' && (
                    <PathPickerField label="Jar 路径" mode="file" value={form.jarPath} onChange={(jarPath) => setForm({ ...form, jarPath })} />
                  )}
                  <Input label="健康检查路径" value={form.healthPath} onChange={(e) => setForm({ ...form, healthPath: e.target.value })} />
                </div>
              </>
            )}
          </div>

          <div className="flex flex-col gap-2.5 pt-3 border-t border-slate-200/80 dark:border-slate-700/70">
            <span className="text-xs font-semibold text-slate-800 dark:text-slate-100">访问与证书</span>
            <div className="grid grid-cols-3 gap-3">
              <Input label="域名" placeholder="app.example.com" value={form.domain} error={formErrors.domain} onChange={(e) => setForm({ ...form, domain: e.target.value })} />
              <Input label="路径前缀" value={form.pathPrefix} error={formErrors.pathPrefix} onChange={(e) => setForm({ ...form, pathPrefix: e.target.value })} />
              <div className="flex flex-col gap-1">
                <label className="text-xs font-medium text-slate-700 dark:text-slate-300">证书（可选）</label>
                <select
                  value={form.certificate}
                  onChange={(e) => setForm({ ...form, certificate: e.target.value as AppCertificate })}
                  className={selectClass}
                >
                  {Object.entries(CERTIFICATE_LABEL).map(([k, label]) => <option key={k} value={k}>{label}</option>)}
                </select>
              </div>
            </div>
            {form.certificate === 'custom' && (
              <div className="grid grid-cols-2 gap-3">
                <PathPickerField label="证书路径" mode="file" placeholder="/etc/ssl/app.crt" value={form.certFile} error={formErrors.certFile} onChange={(certFile) => setForm({ ...form, certFile })} />
                <PathPickerField label="私钥路径" mode="file" placeholder="/etc/ssl/app.key" value={form.keyFile} onChange={(keyFile) => setForm({ ...form, keyFile })} />
              </div>
            )}
            {!isStatic && (
              <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer">
                <input type="checkbox" checked={form.webSocket} onChange={(e) => setForm({ ...form, webSocket: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
                WebSocket
              </label>
            )}
          </div>

          {!isStatic && (
          <div className="flex flex-col gap-1.5 pt-3 border-t border-slate-200/80 dark:border-slate-700/70">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium text-slate-700 dark:text-slate-300">环境变量</span>
              <Button size="sm" variant="ghost" icon={<Plus className="w-3 h-3" />} onClick={() => setForm({ ...form, envRows: [...form.envRows, { key: '', value: '' }] })}>添加</Button>
            </div>
            {formErrors.envRows && <span role="alert" className="text-xs text-rose-600 dark:text-rose-400">{formErrors.envRows}</span>}
            {form.envRows.map((row, idx) => (
              <div key={idx} className="flex items-center gap-2">
                <input
                  value={row.key}
                  placeholder="KEY"
                  onChange={(e) => setForm({ ...form, envRows: form.envRows.map((r, i) => i === idx ? { ...r, key: e.target.value } : r) })}
                  className="w-40 h-8 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs font-mono focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
                />
                <input
                  value={row.value}
                  placeholder="value"
                  onChange={(e) => setForm({ ...form, envRows: form.envRows.map((r, i) => i === idx ? { ...r, value: e.target.value } : r) })}
                  className="flex-1 h-8 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs font-mono focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
                />
                <IconButton label="移除" size="sm" onClick={() => setForm({ ...form, envRows: form.envRows.filter((_, i) => i !== idx) })}>
                  <Trash2 className="w-3.5 h-3.5 text-rose-500" />
                </IconButton>
              </div>
            ))}
          </div>
          )}
        </form>
      </Modal>

      <Modal
        open={detail !== null}
        title={detail ? `${detail.app.title} · ${detail.tab === 'releases' ? '版本回滚' : '部署记录'}` : ''}
        widthClass="max-w-3xl"
        onClose={() => setDetail(null)}
      >
        {detail && (
          <div className="flex flex-col gap-3">
            <div className="flex items-center gap-0.5 p-0.5 rounded-lg bg-slate-200/70 dark:bg-slate-800/80 w-fit">
              {(['deployments', 'releases'] as const).map((key) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setDetail({ ...detail, tab: key })}
                  className={`px-3 h-6.5 rounded-md text-xs font-medium transition-colors cursor-pointer ${
                    detail.tab === key
                      ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-white shadow-sm'
                      : 'text-slate-600 dark:text-slate-400'
                  }`}
                >
                  {key === 'deployments' ? '部署日志' : '版本'}
                </button>
              ))}
            </div>
            {detail.tab === 'deployments' ? (
              <div className="flex flex-col gap-2">
                <div className="max-h-44 overflow-auto border border-slate-200 dark:border-slate-700 rounded-md">
                  <table className="w-full text-xs border-collapse">
                    <thead className="sticky top-0 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
                      <tr className="border-b border-slate-200 dark:border-slate-700">
                        <th className="text-left py-1.5 pl-2 font-medium">时间</th>
                        <th className="text-left py-1.5 font-medium">触发</th>
                        <th className="text-left py-1.5 font-medium">状态</th>
                      </tr>
                    </thead>
                    <tbody>
                      {detailDeployments.map((d) => (
                        <tr
                          key={d.id}
                          onClick={() => setSelectedDeployment(d)}
                          className={`border-b border-slate-200/70 dark:border-slate-800 cursor-pointer ${
                            selectedDeployment?.id === d.id ? 'bg-[#0067C0]/10 dark:bg-[#4CC2FF]/15' : 'hover:bg-slate-100/70 dark:hover:bg-slate-800/50'
                          }`}
                        >
                          <td className="py-1.5 pl-2 font-mono text-[11px]">{timeText(d.createdAt)}</td>
                          <td className="py-1.5">{TRIGGER_LABEL[d.trigger] || d.trigger}</td>
                          <td className="py-1.5">{d.status === 'success' ? '成功' : d.status === 'failed' ? '失败' : '进行中'}</td>
                        </tr>
                      ))}
                      {detailDeployments.length === 0 && <tr><td colSpan={3} className="py-6 text-center text-slate-400">暂无部署</td></tr>}
                    </tbody>
                  </table>
                </div>
                <pre className="h-48 overflow-auto p-3 rounded-md bg-slate-900 text-slate-100 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
                  {selectedDeployment?.logs.length ? selectedDeployment.logs.join('\n') : '暂无日志'}
                  {selectedDeployment?.error ? `\n[错误] ${selectedDeployment.error}` : ''}
                </pre>
              </div>
            ) : (
              <div className="max-h-80 overflow-auto border border-slate-200 dark:border-slate-700 rounded-md">
                <table className="w-full text-xs border-collapse">
                  <thead className="sticky top-0 bg-slate-50/95 dark:bg-slate-900/95 text-slate-500 dark:text-slate-400">
                    <tr className="border-b border-slate-200 dark:border-slate-700">
                      <th className="text-left py-1.5 pl-2 font-medium">版本</th>
                      <th className="text-left py-1.5 font-medium">镜像</th>
                      <th className="text-left py-1.5 font-medium">状态</th>
                      <th className="text-left py-1.5 font-medium">时间</th>
                      <th className="text-right py-1.5 pr-2 font-medium">操作</th>
                    </tr>
                  </thead>
                  <tbody>
                    {detailReleases.map((r) => (
                      <tr key={r.id} className="border-b border-slate-200/70 dark:border-slate-800">
                        <td className="py-1.5 pl-2 font-mono">v{r.version}</td>
                        <td className="py-1.5 font-mono text-slate-600 dark:text-slate-300 truncate max-w-[200px]">{r.image}</td>
                        <td className="py-1.5">{r.status === 'success' ? '成功' : r.status === 'failed' ? '失败' : '进行中'}</td>
                        <td className="py-1.5 font-mono text-[11px] text-slate-500 dark:text-slate-400">{timeText(r.createdAt)}</td>
                        <td className="py-1.5 pr-2 text-right">
                          <Button size="sm" variant="ghost" disabled={r.status !== 'success' || busy} onClick={() => setRollbackTarget({ app: detail.app, release: r })}>回滚</Button>
                        </td>
                      </tr>
                    ))}
                    {detailReleases.length === 0 && <tr><td colSpan={5} className="py-6 text-center text-slate-400">暂无发布版本</td></tr>}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </Modal>

      <Modal
        open={nginxModal !== null}
        title={nginxModal ? `Nginx 配置 · ${nginxModal.name}` : ''}
        widthClass="max-w-2xl"
        onClose={() => setNginxModal(null)}
      >
        <pre className="max-h-96 overflow-auto p-3 rounded-md bg-slate-900 text-slate-100 font-mono text-[11px] leading-relaxed whitespace-pre-wrap">
          {nginxModal?.config || ''}
        </pre>
      </Modal>

      <ConfirmDialog
        open={rollbackTarget !== null}
        title="回滚版本"
        targetLabel={rollbackTarget ? `${rollbackTarget.app.title} → v${rollbackTarget.release.version} (${rollbackTarget.release.image})` : ''}
        confirmText="回滚"
        loading={busy}
        onCancel={() => setRollbackTarget(null)}
        onConfirm={() => {
          const target = rollbackTarget;
          setRollbackTarget(null);
          if (target) {
            void mutate(() => appManagerApi.rollback(target.app.id, target.release.id), '回滚已触发').catch(() => {});
          }
        }}
      />

      <ConfirmDialog
        open={deleteTarget !== null}
        title="删除应用"
        targetLabel={deleteTarget ? `${deleteTarget.title} · ${deleteTarget.id}` : ''}
        confirmText="删除"
        danger
        loading={busy}
        onCancel={() => setDeleteTarget(null)}
        onConfirm={() => {
          const target = deleteTarget;
          setDeleteTarget(null);
          if (target) {
            void mutate(() => appManagerApi.deleteApp(target.id), '应用已删除').catch(() => {});
          }
        }}
      />
    </div>
  );
}
