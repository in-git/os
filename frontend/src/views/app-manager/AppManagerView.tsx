import { useCallback, useEffect, useMemo, useState, type FormEvent } from 'react';
import {
  Code2,
  Eye,
  FileText,
  Globe,
  History,
  Pencil,
  Play,
  Plus,
  RefreshCw,
  RotateCcw,
  Square,
  Trash2,
} from 'lucide-react';
import { appManagerApi } from '../../api';
import type {
  AppDeployment,
  AppManagerStatus,
  AppRelease,
  ManagedApp,
  ManagedAppInput,
} from '../../api/types';
import { Button, ConfirmDialog, IconButton, Input, Modal } from '../../components';
import { useOs } from '../../store/osContext';

interface EnvRow {
  key: string;
  value: string;
}

interface FormState {
  name: string;
  kind: 'static' | 'backend';
  environment: 'prod' | 'staging';
  source: string;
  buildCommand: string;
  outputDir: string;
  dockerfile: string;
  port: string;
  healthPath: string;
  domain: string;
  pathPrefix: string;
  https: boolean;
  webSocket: boolean;
  spa: boolean;
  envRows: EnvRow[];
}

const emptyForm = (): FormState => ({
  name: '',
  kind: 'static',
  environment: 'prod',
  source: '',
  buildCommand: '',
  outputDir: 'dist',
  dockerfile: 'Dockerfile',
  port: '3000',
  healthPath: '/health',
  domain: '',
  pathPrefix: '/',
  https: false,
  webSocket: false,
  spa: true,
  envRows: [],
});

function formFromApp(app: ManagedApp): FormState {
  return {
    name: app.name,
    kind: app.kind,
    environment: app.environment,
    source: app.source,
    buildCommand: app.buildCommand,
    outputDir: app.outputDir,
    dockerfile: app.dockerfile,
    port: String(app.port || 3000),
    healthPath: app.healthPath,
    domain: app.domain,
    pathPrefix: app.pathPrefix,
    https: app.https,
    webSocket: app.webSocket,
    spa: app.spa,
    envRows: Object.entries(app.envVars || {}).map(([key, value]) => ({ key, value })),
  };
}

function validateForm(form: FormState): Record<string, string> {
  const errors: Record<string, string> = {};
  if (!form.name.trim() || form.name.trim().length > 48) errors.name = '名称不能为空且不超过 48 字符';
  if (form.domain.trim() && !/^(\*\.)?([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]{2,}$/.test(form.domain.trim()) && form.domain.trim() !== 'localhost') {
    errors.domain = '域名格式无效';
  }
  if (form.pathPrefix.trim() && !/^\/[a-zA-Z0-9._~/-]*$/.test(form.pathPrefix.trim())) {
    errors.pathPrefix = '路径前缀无效';
  }
  if (form.kind === 'backend') {
    const port = Number(form.port);
    if (!Number.isInteger(port) || port < 1 || port > 65535) errors.port = '端口需在 1-65535 之间';
  }
  if (form.buildCommand.trim() && !/^[a-zA-Z0-9 _./:=@+-]{0,256}$/.test(form.buildCommand.trim())) {
    errors.buildCommand = '构建命令包含不允许的字符';
  }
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
  return errors;
}

function toInput(form: FormState): ManagedAppInput {
  const envVars: Record<string, string> = {};
  for (const row of form.envRows) {
    if (row.key.trim()) envVars[row.key.trim()] = row.value;
  }
  return {
    name: form.name.trim(),
    kind: form.kind,
    environment: form.environment,
    source: form.source.trim(),
    buildCommand: form.buildCommand.trim(),
    outputDir: form.outputDir.trim() || 'dist',
    dockerfile: form.dockerfile.trim() || 'Dockerfile',
    port: Number(form.port) || 3000,
    healthPath: form.healthPath.trim() || '/health',
    domain: form.domain.trim(),
    pathPrefix: form.pathPrefix.trim() || '/',
    https: form.https,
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
  running: '运行中',
  deploying: '部署中',
  failed: '失败',
  stopped: '已停止',
};

const TRIGGER_LABEL: Record<AppDeployment['trigger'], string> = {
  manual: '手动',
  webhook: 'Webhook',
  rollback: '回滚',
};

function timeText(value: string): string {
  if (!value) return '—';
  return new Date(value).toLocaleString('zh-CN', { hour12: false });
}

export function AppManagerView() {
  const { pushToast } = useOs();
  const [status, setStatus] = useState<AppManagerStatus | null>(null);
  const [apps, setApps] = useState<ManagedApp[]>([]);
  const [deployments, setDeployments] = useState<AppDeployment[]>([]);
  const [tab, setTab] = useState<'apps' | 'deployments'>('apps');
  const [kindFilter, setKindFilter] = useState<'all' | 'static' | 'backend'>('all');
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
      setNginxModal({ name: app.name, config });
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '读取 Nginx 配置失败');
    }
  };

  const visibleApps = apps.filter((a) => kindFilter === 'all' || a.kind === kindFilter);
  const appNameById = useMemo(() => {
    const map: Record<string, string> = {};
    for (const a of apps) map[a.id] = a.name;
    return map;
  }, [apps]);

  return (
    <div className="h-full flex flex-col text-slate-800 dark:text-slate-100">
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
          {tab === 'apps' && (
            <div className="flex items-center gap-0.5">
              {(['all', 'static', 'backend'] as const).map((key) => (
                <button
                  key={key}
                  type="button"
                  onClick={() => setKindFilter(key)}
                  className={`px-2 h-6 rounded text-xs cursor-pointer transition-colors ${
                    kindFilter === key
                      ? 'text-[#0067C0] dark:text-[#4CC2FF] bg-[#0067C0]/10 dark:bg-[#4CC2FF]/15 font-medium'
                      : 'text-slate-500 dark:text-slate-400 hover:bg-slate-200/70 dark:hover:bg-slate-800'
                  }`}
                >
                  {key === 'all' ? '全部' : key === 'static' ? '前端' : '后端'}
                </button>
              ))}
            </div>
          )}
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
                <th className="text-left font-medium py-2 pl-2">应用</th>
                <th className="text-left font-medium py-2 w-20">类型</th>
                <th className="text-left font-medium py-2">域名</th>
                <th className="text-left font-medium py-2 w-24">状态</th>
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
                    <div className="font-medium text-slate-900 dark:text-slate-100">{app.name}</div>
                    <div className="text-[11px] font-mono text-slate-500 dark:text-slate-400">
                      {app.environment} · {app.id}
                    </div>
                  </td>
                  <td className="py-2">
                    <span className="inline-flex items-center gap-1 text-slate-600 dark:text-slate-300">
                      {app.kind === 'static' ? <Code2 className="w-3.5 h-3.5" /> : <Globe className="w-3.5 h-3.5" />}
                      {app.kind === 'static' ? '前端' : '后端'}
                    </span>
                  </td>
                  <td className="py-2 font-mono text-slate-600 dark:text-slate-300 truncate max-w-[220px]">
                    {app.domain ? `${app.https ? 'https' : 'http'}://${app.domain}${app.pathPrefix === '/' ? '' : app.pathPrefix}` : '—'}
                  </td>
                  <td className="py-2">
                    <span className={`inline-flex px-2 py-0.5 rounded text-[11px] font-medium ${statusClass(app.status)}`}>
                      {STATUS_LABEL[app.status]}
                    </span>
                  </td>
                  <td className="py-2">
                    <div className="flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="primary"
                        disabled={busy || app.status === 'deploying'}
                        onClick={() => {
                          void mutate(() => appManagerApi.deploy(app.id), '部署已触发').catch(() => {});
                        }}
                      >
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
                      <Button size="sm" variant="ghost" icon={<History className="w-3.5 h-3.5" />} onClick={() => void openDetail(app, 'deployments')}>
                        日志
                      </Button>
                      <Button size="sm" variant="ghost" icon={<RotateCcw className="w-3.5 h-3.5" />} onClick={() => void openDetail(app, 'releases')}>
                        版本
                      </Button>
                      <IconButton label="Nginx 配置" size="sm" onClick={() => void openNginx(app)}>
                        <FileText className="w-3.5 h-3.5" />
                      </IconButton>
                      <IconButton label="编辑" size="sm" onClick={() => openEdit(app)}>
                        <Pencil className="w-3.5 h-3.5" />
                      </IconButton>
                      <IconButton label="删除" size="sm" onClick={() => setDeleteTarget(app)}>
                        <Trash2 className="w-3.5 h-3.5 text-rose-500" />
                      </IconButton>
                    </div>
                  </td>
                </tr>
              ))}
              {visibleApps.length === 0 && (
                <tr><td colSpan={6} className="py-10 text-center text-slate-400 dark:text-slate-500">暂无应用</td></tr>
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
                    <Button size="sm" variant="ghost" icon={<Eye className="w-3.5 h-3.5" />} onClick={() => setSelectedDeployment(dep)}>
                      查看
                    </Button>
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
        title={editor?.app ? `编辑应用 · ${editor.app.name}` : '新建应用'}
        widthClass="max-w-2xl"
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
        <form id="app-form" onSubmit={submitForm} className="flex flex-col gap-3">
          <div className="grid grid-cols-2 gap-3">
            <Input label="应用名称" maxLength={48} value={form.name} error={formErrors.name} onChange={(e) => setForm({ ...form, name: e.target.value })} />
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">类型</label>
              <select
                value={form.kind}
                disabled={Boolean(editor?.app)}
                onChange={(e) => setForm({ ...form, kind: e.target.value as FormState['kind'] })}
                className="h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF] disabled:opacity-50"
              >
                <option value="static">前端静态站点</option>
                <option value="backend">后端服务</option>
              </select>
            </div>
          </div>
          <div className="grid grid-cols-2 gap-3">
            <div className="flex flex-col gap-1">
              <label className="text-xs font-medium text-slate-700 dark:text-slate-300">环境</label>
              <select
                value={form.environment}
                onChange={(e) => setForm({ ...form, environment: e.target.value as FormState['environment'] })}
                className="h-8.5 px-2.5 rounded-md border border-slate-300/90 dark:border-slate-700 bg-white/90 dark:bg-slate-900/75 text-xs text-slate-900 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
              >
                <option value="prod">prod</option>
                <option value="staging">staging</option>
              </select>
            </div>
            <Input label="域名" placeholder="app.example.com" value={form.domain} error={formErrors.domain} onChange={(e) => setForm({ ...form, domain: e.target.value })} />
          </div>
          <Input label="来源（Git 地址或虚拟路径）" placeholder="https://github.com/org/repo.git" value={form.source} onChange={(e) => setForm({ ...form, source: e.target.value })} />
          <div className="grid grid-cols-2 gap-3">
            <Input label="构建命令" placeholder="npm run build" value={form.buildCommand} error={formErrors.buildCommand} onChange={(e) => setForm({ ...form, buildCommand: e.target.value })} />
            {form.kind === 'static' ? (
              <Input label="产物目录" value={form.outputDir} onChange={(e) => setForm({ ...form, outputDir: e.target.value })} />
            ) : (
              <Input label="容器端口" type="number" min={1} max={65535} value={form.port} error={formErrors.port} onChange={(e) => setForm({ ...form, port: e.target.value })} />
            )}
          </div>
          {form.kind === 'backend' && (
            <div className="grid grid-cols-2 gap-3">
              <Input label="Dockerfile" value={form.dockerfile} onChange={(e) => setForm({ ...form, dockerfile: e.target.value })} />
              <Input label="健康检查路径" value={form.healthPath} onChange={(e) => setForm({ ...form, healthPath: e.target.value })} />
            </div>
          )}
          <div className="flex flex-wrap items-center gap-4">
            <Input label="路径前缀" value={form.pathPrefix} error={formErrors.pathPrefix} onChange={(e) => setForm({ ...form, pathPrefix: e.target.value })} />
            <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer mt-4">
              <input type="checkbox" checked={form.https} onChange={(e) => setForm({ ...form, https: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
              HTTPS
            </label>
            {form.kind === 'static' ? (
              <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer mt-4">
                <input type="checkbox" checked={form.spa} onChange={(e) => setForm({ ...form, spa: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
                SPA 回退
              </label>
            ) : (
              <label className="inline-flex items-center gap-2 text-xs text-slate-700 dark:text-slate-300 cursor-pointer mt-4">
                <input type="checkbox" checked={form.webSocket} onChange={(e) => setForm({ ...form, webSocket: e.target.checked })} className="accent-[#0067C0] dark:accent-[#4CC2FF]" />
                WebSocket
              </label>
            )}
          </div>
          <div className="flex flex-col gap-1.5">
            <div className="flex items-center justify-between">
              <span className="text-xs font-medium text-slate-700 dark:text-slate-300">环境变量</span>
              <Button size="sm" variant="ghost" icon={<Plus className="w-3 h-3" />} onClick={() => setForm({ ...form, envRows: [...form.envRows, { key: '', value: '' }] })}>
                添加
              </Button>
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
        </form>
      </Modal>

      <Modal
        open={detail !== null}
        title={detail ? `${detail.app.name} · ${detail.tab === 'releases' ? '版本回滚' : '部署记录'}` : ''}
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
                      {detailDeployments.length === 0 && (
                        <tr><td colSpan={3} className="py-6 text-center text-slate-400">暂无部署</td></tr>
                      )}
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
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={r.status !== 'success' || busy}
                            onClick={() => setRollbackTarget({ app: detail.app, release: r })}
                          >
                            回滚
                          </Button>
                        </td>
                      </tr>
                    ))}
                    {detailReleases.length === 0 && (
                      <tr><td colSpan={5} className="py-6 text-center text-slate-400">暂无发布版本</td></tr>
                    )}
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
        targetLabel={rollbackTarget ? `${rollbackTarget.app.name} → v${rollbackTarget.release.version} (${rollbackTarget.release.image})` : ''}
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
        targetLabel={deleteTarget ? `${deleteTarget.name} · ${deleteTarget.id}` : ''}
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
