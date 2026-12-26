import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  AlertTriangle,
  CheckCircle2,
  Database,
  Download,
  FileCode2,
  HardDrive,
  Package,
  Play,
  RefreshCw,
  Server,
  Settings2,
  Square,
  Terminal,
  Trash2,
  Wrench,
  XCircle,
} from 'lucide-react';
import { envApi } from '../../api';
import type { EnvJob, EnvPackage, EnvSnapshot } from '../../api/types';
import { Button, ConfirmDialog, Input, Modal } from '../../components';
import { useOs } from '../../store/osContext';

type Category = 'all' | 'runtime' | 'database' | 'web' | 'tool' | 'installed';

const CATEGORIES: Array<{ id: Category; label: string }> = [
  { id: 'all', label: '全部组件' },
  { id: 'installed', label: '已安装' },
  { id: 'runtime', label: '运行时' },
  { id: 'database', label: '数据库' },
  { id: 'web', label: 'Web 服务器' },
  { id: 'tool', label: '开发工具' },
];

const CATEGORY_ICON: Record<Exclude<Category, 'all' | 'installed'>, typeof Package> = {
  runtime: Terminal,
  database: Database,
  web: Server,
  tool: Wrench,
};

const ACTION_LABEL: Record<EnvJob['action'], string> = {
  install: '安装',
  uninstall: '卸载',
  start: '启动',
  stop: '停止',
  bundle: '安装核心套件',
};

function statusText(status?: string): string {
  switch (status) {
    case 'running':
      return '运行中';
    case 'stopped':
      return '已停止';
    case 'installed':
      return '已安装';
    default:
      return '未安装';
  }
}

function statusBadgeClass(status?: string): string {
  switch (status) {
    case 'running':
      return 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300';
    case 'stopped':
      return 'bg-amber-100 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300';
    case 'installed':
      return 'bg-sky-100 text-sky-700 dark:bg-sky-500/15 dark:text-sky-300';
    default:
      return 'bg-slate-100 text-slate-500 dark:bg-slate-700/60 dark:text-slate-400';
  }
}

export function SoftwareCenterView() {
  const { pushToast, notifyFsChanged } = useOs();
  const [snapshot, setSnapshot] = useState<EnvSnapshot | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [category, setCategory] = useState<Category>('all');
  const [query, setQuery] = useState('');
  const [selectedId, setSelectedId] = useState<string>('');
  const [activeJob, setActiveJob] = useState<EnvJob | null>(null);
  const [busy, setBusy] = useState(false);
  const [confirmUninstall, setConfirmUninstall] = useState<EnvPackage | null>(null);
  const [configModal, setConfigModal] = useState<{
    pkg: EnvPackage;
    path: string;
    content: string;
  } | null>(null);
  const [configSaving, setConfigSaving] = useState(false);

  const load = useCallback(async () => {
    try {
      const data = await envApi.getStatus();
      setSnapshot(data);
      setLoadError('');
      setSelectedId((prev) => prev || data.catalog[0]?.id || '');
    } catch (err) {
      setLoadError(err instanceof Error ? err.message : '加载软件中心失败');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (!activeJob || (activeJob.status !== 'queued' && activeJob.status !== 'running')) return;
    let cancelled = false;
    const timer = window.setInterval(() => {
      void envApi
        .getJob(activeJob.id)
        .then(async (latest) => {
          if (cancelled) return;
          setActiveJob(latest);
          if (latest.status === 'succeeded' || latest.status === 'failed') {
            await load();
            notifyFsChanged();
            pushToast(
              latest.status === 'succeeded' ? 'success' : 'error',
              `${ACTION_LABEL[latest.action]}${latest.status === 'succeeded' ? '成功' : '失败：' + (latest.error || '')}`
            );
          }
        })
        .catch(() => {
          if (!cancelled) void load();
        });
    }, 1000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, [activeJob, load, notifyFsChanged, pushToast]);

  const installedMap = useMemo(() => {
    const map: Record<string, EnvSnapshot['installed'][number]> = {};
    for (const item of snapshot?.installed ?? []) map[item.id] = item;
    return map;
  }, [snapshot]);

  const packageMap = useMemo(() => {
    const map: Record<string, EnvPackage> = {};
    for (const pkg of snapshot?.catalog ?? []) map[pkg.id] = pkg;
    return map;
  }, [snapshot]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return (snapshot?.catalog ?? []).filter((pkg) => {
      if (category === 'installed' && !installedMap[pkg.id]) return false;
      if (category !== 'all' && category !== 'installed' && pkg.category !== category) return false;
      if (!q) return true;
      return (
        pkg.name.toLowerCase().includes(q) ||
        pkg.id.toLowerCase().includes(q) ||
        pkg.description.toLowerCase().includes(q) ||
        pkg.commands.some((c) => c.toLowerCase().includes(q))
      );
    });
  }, [snapshot, category, query, installedMap]);

  const selected = packageMap[selectedId] ?? filtered[0] ?? null;
  const jobRunning = activeJob?.status === 'queued' || activeJob?.status === 'running';

  const runAction = async (action: Exclude<EnvJob['action'], 'bundle'>, pkg: EnvPackage) => {
    if (busy || jobRunning) return;
    setBusy(true);
    try {
      let job: EnvJob;
      switch (action) {
        case 'install':
          job = await envApi.install(pkg.id);
          break;
        case 'uninstall':
          job = await envApi.uninstall(pkg.id, true);
          break;
        case 'start':
          job = await envApi.start(pkg.id);
          break;
        case 'stop':
          job = await envApi.stop(pkg.id);
          break;
      }
      setActiveJob(job);
      setConfirmUninstall(null);
      pushToast('info', `已提交${ACTION_LABEL[action]}任务：${pkg.name}`);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '操作失败');
    } finally {
      setBusy(false);
    }
  };

  const runBundle = async () => {
    if (busy || jobRunning) return;
    setBusy(true);
    try {
      const job = await envApi.installBundle();
      setActiveJob(job);
      pushToast('info', '已提交核心开发环境套件安装任务');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '提交失败');
    } finally {
      setBusy(false);
    }
  };

  const openConfig = async (pkg: EnvPackage) => {
    try {
      const res = await envApi.getConfig(pkg.id);
      setConfigModal({ pkg, path: res.path, content: res.content });
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '读取配置失败');
    }
  };

  const saveConfig = async () => {
    if (!configModal || configSaving) return;
    setConfigSaving(true);
    try {
      await envApi.saveConfig(configModal.pkg.id, configModal.content);
      setConfigModal(null);
      notifyFsChanged();
      pushToast('success', '配置文件已保存');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '保存配置失败');
    } finally {
      setConfigSaving(false);
    }
  };

  const missingDeps = selected
    ? selected.dependsOn.filter((dep) => !installedMap[dep])
    : [];
  const conflicts = selected
    ? selected.conflictsWith.filter((id) => Boolean(installedMap[id]))
    : [];
  const latestJob = selected
    ? activeJob && activeJob.packageId === selected.id
      ? activeJob
      : snapshot?.jobs.find((j) => j.packageId === selected.id) ?? null
    : null;

  return (
    <div className="h-full flex flex-col text-slate-800 dark:text-slate-100">
      {/* Header */}
      <header className="shrink-0 flex items-center justify-between gap-3 px-5 py-3 border-b border-slate-200/80 dark:border-slate-700/70 bg-slate-50/60 dark:bg-slate-900/35">
        <div className="flex items-center gap-3 min-w-0">
          <span className="w-8 h-8 rounded-lg bg-violet-600 text-white flex items-center justify-center shrink-0">
            <Package className="w-4.5 h-4.5" />
          </span>
          <div className="min-w-0">
            <h1 className="text-sm font-semibold truncate">软件中心 · 开发环境</h1>
            <p className="text-[11px] text-slate-500 dark:text-slate-400 truncate">
              {snapshot
                ? `引擎：${snapshot.backend === 'ssh-apt' ? 'SSH 真实主机' : '虚拟环境模拟'} · ${snapshot.host}`
                : '正在加载组件目录…'}
            </p>
          </div>
          {snapshot && (
            <span
              className={`px-2 py-0.5 rounded-full text-[10px] font-medium shrink-0 ${
                snapshot.backend === 'ssh-apt'
                  ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300'
                  : 'bg-violet-100 text-violet-700 dark:bg-violet-500/15 dark:text-violet-300'
              }`}
            >
              {snapshot.backend === 'ssh-apt' ? '真实安装' : '模拟安装'}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <Button
            variant="primary"
            icon={<Download className="w-3.5 h-3.5" />}
            disabled={busy || jobRunning || !snapshot}
            onClick={() => void runBundle()}
          >
            一键安装核心套件
          </Button>
          <Button
            variant="secondary"
            icon={<RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />}
            onClick={() => void load()}
          >
            刷新
          </Button>
        </div>
      </header>

      {loadError && (
        <div className="px-5 py-2 text-xs text-rose-600 dark:text-rose-400 bg-rose-50/70 dark:bg-rose-950/30 border-b border-rose-200/70 dark:border-rose-900/50">
          {loadError}
        </div>
      )}

      {/* Active job banner */}
      {activeJob && (
        <div className="shrink-0 px-5 py-2.5 border-b border-slate-200/80 dark:border-slate-700/70 bg-white/70 dark:bg-slate-900/50">
          <div className="flex items-center justify-between gap-3 text-xs">
            <div className="flex items-center gap-2 min-w-0">
              {activeJob.status === 'succeeded' ? (
                <CheckCircle2 className="w-4 h-4 text-emerald-500 shrink-0" />
              ) : activeJob.status === 'failed' ? (
                <XCircle className="w-4 h-4 text-rose-500 shrink-0" />
              ) : (
                <RefreshCw className="w-4 h-4 text-[#0067C0] dark:text-[#4CC2FF] animate-spin shrink-0" />
              )}
              <span className="font-medium truncate">
                {ACTION_LABEL[activeJob.action]} · {packageMap[activeJob.packageId]?.name ?? activeJob.packageId}
              </span>
              <span className="text-slate-500 dark:text-slate-400 truncate">{activeJob.message}</span>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              <span className="font-mono text-[11px] text-slate-500">{activeJob.progress}%</span>
              <Button variant="ghost" size="sm" onClick={() => setActiveJob(null)}>
                收起
              </Button>
            </div>
          </div>
          <div className="mt-2 h-1.5 rounded-full bg-slate-200 dark:bg-slate-700 overflow-hidden">
            <div
              className={`h-full transition-all duration-300 ${
                activeJob.status === 'failed'
                  ? 'bg-rose-500'
                  : activeJob.status === 'succeeded'
                    ? 'bg-emerald-500'
                    : 'bg-[#0067C0] dark:bg-[#4CC2FF]'
              }`}
              style={{ width: `${activeJob.progress}%` }}
            />
          </div>
          {activeJob.logs.length > 0 && (
            <pre className="mt-2 max-h-24 overflow-y-auto rounded-md bg-slate-900 text-slate-100 text-[10px] leading-relaxed p-2 font-mono whitespace-pre-wrap">
              {activeJob.logs.slice(-12).join('\n')}
            </pre>
          )}
        </div>
      )}

      {/* Body */}
      <div className="flex-1 min-h-0 flex">
        {/* Sidebar */}
        <aside className="w-44 shrink-0 border-r border-slate-200/80 dark:border-slate-700/70 p-2.5 flex flex-col gap-1">
          {CATEGORIES.map((c) => (
            <button
              key={c.id}
              type="button"
              onClick={() => setCategory(c.id)}
              className={`flex items-center gap-2 px-3 h-8 rounded-lg text-xs font-medium text-left transition-colors cursor-pointer ${
                category === c.id
                  ? 'bg-[#0067C0]/12 text-[#0067C0] dark:bg-[#4CC2FF]/15 dark:text-[#4CC2FF]'
                  : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-700/50'
              }`}
            >
              {c.id === 'all' || c.id === 'installed' ? (
                <Package className="w-3.5 h-3.5 shrink-0" />
              ) : (
                (() => {
                  const Icon = CATEGORY_ICON[c.id];
                  return <Icon className="w-3.5 h-3.5 shrink-0" />;
                })()
              )}
              <span>{c.label}</span>
            </button>
          ))}
          <div className="mt-2 px-1">
            <Input
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              placeholder="搜索组件/命令"
              aria-label="搜索组件"
            />
          </div>
          <div className="mt-auto px-2 pt-3 text-[10px] leading-relaxed text-slate-500 dark:text-slate-400">
            已安装 {snapshot?.installed.length ?? 0} / {snapshot?.catalog.length ?? 0} 个组件。
            数据库默认仅监听本地，访问端口需在防火墙放行。
          </div>
        </aside>

        {/* Package list */}
        <div className="flex-1 min-w-0 overflow-y-auto p-4 flex flex-col gap-2.5">
          {filtered.length === 0 ? (
            <p className="text-xs text-slate-500 dark:text-slate-400 py-8 text-center">没有匹配的组件</p>
          ) : (
            filtered.map((pkg) => {
              const inst = installedMap[pkg.id];
              const isSelected = selected?.id === pkg.id;
              const depMissing = pkg.dependsOn.some((dep) => !installedMap[dep]);
              const hasConflict = pkg.conflictsWith.some((c) => Boolean(installedMap[c]));
              return (
                <div
                  key={pkg.id}
                  onClick={() => setSelectedId(pkg.id)}
                  className={`rounded-xl border p-3.5 cursor-pointer transition-colors ${
                    isSelected
                      ? 'border-[#0067C0] bg-[#0067C0]/6 dark:border-[#4CC2FF] dark:bg-[#4CC2FF]/8'
                      : 'border-slate-200/80 dark:border-slate-700/70 bg-white/60 dark:bg-slate-900/30 hover:bg-slate-50 dark:hover:bg-slate-800/50'
                  }`}
                >
                  <div className="flex items-start justify-between gap-3">
                    <div className="min-w-0">
                      <div className="flex items-center gap-2 flex-wrap">
                        <span className="text-xs font-semibold text-slate-900 dark:text-slate-100">
                          {pkg.name}
                        </span>
                        <span className="text-[10px] px-1.5 py-0.5 rounded bg-slate-100 dark:bg-slate-700/70 text-slate-600 dark:text-slate-300 font-mono">
                          {pkg.version}
                        </span>
                        <span className={`text-[10px] px-1.5 py-0.5 rounded-full font-medium ${statusBadgeClass(inst?.status)}`}>
                          {statusText(inst?.status)}
                        </span>
                        {pkg.sensitive && (
                          <span className="inline-flex items-center gap-0.5 text-[10px] px-1.5 py-0.5 rounded-full bg-amber-100 text-amber-700 dark:bg-amber-500/15 dark:text-amber-300">
                            <AlertTriangle className="w-2.5 h-2.5" /> 敏感端口
                          </span>
                        )}
                      </div>
                      <p className="mt-1 text-[11px] text-slate-500 dark:text-slate-400 leading-relaxed">
                        {pkg.description}
                      </p>
                      <div className="mt-2 flex items-center gap-3 flex-wrap text-[10px] text-slate-500 dark:text-slate-400 font-mono">
                        {pkg.ports.length > 0 && <span>端口: {pkg.ports.join(', ')}</span>}
                        <span>约 {pkg.sizeMB} MB</span>
                        {pkg.serviceName && <span>服务: {pkg.serviceName}</span>}
                      </div>
                    </div>
                    <div className="flex items-center gap-1.5 shrink-0">
                      {!inst ? (
                        <Button
                          size="sm"
                          variant="primary"
                          icon={<Download className="w-3 h-3" />}
                          disabled={busy || jobRunning || depMissing || hasConflict}
                          title={depMissing ? '请先安装依赖' : hasConflict ? '与已安装组件冲突' : '安装'}
                          onClick={(e) => {
                            e.stopPropagation();
                            setSelectedId(pkg.id);
                            void runAction('install', pkg);
                          }}
                        >
                          安装
                        </Button>
                      ) : (
                        <>
                          {pkg.serviceName && (
                            <Button
                              size="sm"
                              variant="secondary"
                              icon={inst.status === 'running' ? <Square className="w-3 h-3" /> : <Play className="w-3 h-3" />}
                              disabled={busy || jobRunning}
                              onClick={(e) => {
                                e.stopPropagation();
                                setSelectedId(pkg.id);
                                void runAction(inst.status === 'running' ? 'stop' : 'start', pkg);
                              }}
                            >
                              {inst.status === 'running' ? '停止' : '启动'}
                            </Button>
                          )}
                          {pkg.configPath && (
                            <Button
                              size="sm"
                              variant="ghost"
                              icon={<Settings2 className="w-3 h-3" />}
                              disabled={busy || jobRunning}
                              onClick={(e) => {
                                e.stopPropagation();
                                setSelectedId(pkg.id);
                                void openConfig(pkg);
                              }}
                            >
                              配置
                            </Button>
                          )}
                          <Button
                            size="sm"
                            variant="ghost"
                            icon={<Trash2 className="w-3 h-3" />}
                            disabled={busy || jobRunning}
                            onClick={(e) => {
                              e.stopPropagation();
                              setSelectedId(pkg.id);
                              setConfirmUninstall(pkg);
                            }}
                          >
                            卸载
                          </Button>
                        </>
                      )}
                    </div>
                  </div>
                </div>
              );
            })
          )}
        </div>

        {/* Detail panel */}
        <aside className="w-72 shrink-0 border-l border-slate-200/80 dark:border-slate-700/70 p-4 overflow-y-auto bg-slate-50/40 dark:bg-slate-900/20">
          {selected ? (
            <div className="flex flex-col gap-4">
              <div>
                <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100">
                  {selected.name}
                </h2>
                <p className="text-[11px] text-slate-500 dark:text-slate-400 mt-1 font-mono">
                  {selected.id}
                </p>
              </div>

              <dl className="flex flex-col gap-2.5 text-[11px]">
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">安装路径</dt>
                  <dd className="font-mono break-all mt-0.5">{selected.installDir || '-'}</dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">配置文件</dt>
                  <dd className="font-mono break-all mt-0.5">{selected.configPath || '无'}</dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">运行日志</dt>
                  <dd className="font-mono break-all mt-0.5">{selected.logPath || '-'}</dd>
                </div>
                {selected.dataPath && (
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">数据目录（卸载保留）</dt>
                    <dd className="font-mono break-all mt-0.5">{selected.dataPath}</dd>
                  </div>
                )}
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">解锁终端命令</dt>
                  <dd className="mt-1 flex flex-wrap gap-1">
                    {selected.commands.map((cmd) => (
                      <span key={cmd} className="px-1.5 py-0.5 rounded bg-slate-200/70 dark:bg-slate-700/70 font-mono text-[10px]">
                        {cmd}
                      </span>
                    ))}
                  </dd>
                </div>
                {Object.keys(selected.env).length > 0 && (
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">环境变量</dt>
                    <dd className="mt-1 flex flex-col gap-1 font-mono text-[10px]">
                      {Object.entries(selected.env).map(([k, v]) => (
                        <span key={k} className="break-all">{k}={v}</span>
                      ))}
                    </dd>
                  </div>
                )}
                {selected.dependsOn.length > 0 && (
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">依赖</dt>
                    <dd className="mt-0.5">
                      {selected.dependsOn.map((id) => (
                        <span
                          key={id}
                          className={`mr-1.5 text-[10px] ${installedMap[id] ? 'text-emerald-600 dark:text-emerald-400' : 'text-amber-600 dark:text-amber-400'}`}
                        >
                          {packageMap[id]?.name ?? id}{installedMap[id] ? ' ✓' : ' (未装)'}
                        </span>
                      ))}
                    </dd>
                  </div>
                )}
                {selected.conflictsWith.length > 0 && (
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">冲突组件</dt>
                    <dd className="mt-0.5 text-[10px] text-amber-600 dark:text-amber-400">
                      {selected.conflictsWith.map((id) => packageMap[id]?.name ?? id).join('、')}
                    </dd>
                  </div>
                )}
              </dl>

              {missingDeps.length > 0 && !installedMap[selected.id] && (
                <div className="flex items-start gap-2 rounded-lg p-2.5 text-[11px] bg-amber-50 dark:bg-amber-500/10 border border-amber-200/80 dark:border-amber-700/50 text-amber-800 dark:text-amber-300">
                  <AlertTriangle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  <span>请先安装依赖：{missingDeps.map((id) => packageMap[id]?.name ?? id).join('、')}</span>
                </div>
              )}
              {conflicts.length > 0 && !installedMap[selected.id] && (
                <div className="flex items-start gap-2 rounded-lg p-2.5 text-[11px] bg-rose-50 dark:bg-rose-500/10 border border-rose-200/80 dark:border-rose-700/50 text-rose-700 dark:text-rose-300">
                  <XCircle className="w-3.5 h-3.5 shrink-0 mt-0.5" />
                  <span>与已安装组件冲突：{conflicts.map((id) => packageMap[id]?.name ?? id).join('、')}</span>
                </div>
              )}

              {selected.configPath && installedMap[selected.id] && (
                <Button
                  variant="secondary"
                  icon={<FileCode2 className="w-3.5 h-3.5" />}
                  onClick={() => void openConfig(selected)}
                >
                  编辑配置文件
                </Button>
              )}

              {latestJob && (
                <div className="border-t border-slate-200/80 dark:border-slate-700/70 pt-3">
                  <div className="flex items-center justify-between text-[11px] font-medium">
                    <span>最近任务 · {ACTION_LABEL[latestJob.action]}</span>
                    <span
                      className={
                        latestJob.status === 'succeeded'
                          ? 'text-emerald-600 dark:text-emerald-400'
                          : latestJob.status === 'failed'
                            ? 'text-rose-600 dark:text-rose-400'
                            : 'text-sky-600 dark:text-sky-400'
                      }
                    >
                      {latestJob.status}
                    </span>
                  </div>
                  <pre className="mt-2 max-h-40 overflow-y-auto rounded-md bg-slate-900 text-slate-100 text-[10px] leading-relaxed p-2 font-mono whitespace-pre-wrap">
                    {latestJob.logs.length > 0 ? latestJob.logs.join('\n') : '暂无日志'}
                  </pre>
                </div>
              )}

              <div className="mt-auto flex items-center gap-1.5 text-[10px] text-slate-500 dark:text-slate-400">
                <HardDrive className="w-3 h-3 shrink-0" />
                <span>所有变更均写入审计日志</span>
              </div>
            </div>
          ) : (
            <p className="text-xs text-slate-500 dark:text-slate-400">选择左侧组件查看详情</p>
          )}
        </aside>
      </div>

      <ConfirmDialog
        open={Boolean(confirmUninstall)}
        title="确认卸载组件"
        confirmText="确认卸载"
        danger
        targetLabel={
          confirmUninstall
            ? `将卸载 ${confirmUninstall.name}${confirmUninstall.dataPath ? `；数据目录 ${confirmUninstall.dataPath} 将被保留` : ''}。`
            : ''
        }
        onCancel={() => setConfirmUninstall(null)}
        onConfirm={() => {
          if (confirmUninstall) void runAction('uninstall', confirmUninstall);
        }}
      />

      <Modal
        open={Boolean(configModal)}
        title={configModal ? `配置 · ${configModal.pkg.name}` : '配置'}
        widthClass="max-w-2xl"
        onClose={() => setConfigModal(null)}
        footer={
          <>
            <Button variant="secondary" disabled={configSaving} onClick={() => setConfigModal(null)}>
              取消
            </Button>
            <Button variant="primary" disabled={configSaving} onClick={() => void saveConfig()}>
              {configSaving ? '保存中…' : '保存配置'}
            </Button>
          </>
        }
      >
        {configModal && (
          <div className="flex flex-col gap-2">
            <p className="font-mono text-[11px] text-slate-500 dark:text-slate-400">
              {configModal.path}
            </p>
            <textarea
              value={configModal.content}
              onChange={(e) =>
                setConfigModal((prev) => (prev ? { ...prev, content: e.target.value } : prev))
              }
              spellCheck={false}
              rows={16}
              className="w-full rounded-lg border border-slate-300/80 dark:border-slate-600/80 bg-white dark:bg-slate-900 p-2.5 font-mono text-[11px] leading-relaxed text-slate-800 dark:text-slate-100 focus:outline-none focus:border-[#0067C0] dark:focus:border-[#4CC2FF]"
            />
          </div>
        )}
      </Modal>
    </div>
  );
}
