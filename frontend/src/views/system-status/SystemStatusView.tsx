import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react';
import {
  Activity,
  AlertTriangle,
  CheckCircle2,
  Cpu,
  HardDrive,
  MemoryStick,
  Network,
  RefreshCw,
  Server,
  ShieldCheck,
  XCircle,
} from 'lucide-react';
import { systemApi, type DiskMount, type HealthCheck, type SystemStatus } from '../../api';
import { Button, Skeleton } from '../../components';
import { useOs } from '../../store/osContext';
import { formatBytes } from '../../utils/file';

type Tone = 'ok' | 'warning' | 'critical';

const REFRESH_OPTIONS = [
  { label: '5 秒', value: 5000 },
  { label: '10 秒', value: 10000 },
  { label: '暂停', value: 0 },
];

const TONE_BAR: Record<Tone, string> = {
  ok: 'bg-emerald-500',
  warning: 'bg-amber-500',
  critical: 'bg-rose-500',
};

const TONE_TEXT: Record<Tone, string> = {
  ok: 'text-emerald-600 dark:text-emerald-400',
  warning: 'text-amber-600 dark:text-amber-400',
  critical: 'text-rose-600 dark:text-rose-400',
};

const OVERALL_META: Record<
  SystemStatus['status'],
  { label: string; icon: typeof CheckCircle2; badge: string }
> = {
  healthy: {
    label: '运行正常',
    icon: CheckCircle2,
    badge: 'bg-emerald-500/12 text-emerald-700 dark:text-emerald-300 ring-1 ring-emerald-500/25',
  },
  warning: {
    label: '存在警告',
    icon: AlertTriangle,
    badge: 'bg-amber-500/12 text-amber-700 dark:text-amber-300 ring-1 ring-amber-500/25',
  },
  critical: {
    label: '连接异常',
    icon: XCircle,
    badge: 'bg-rose-500/12 text-rose-700 dark:text-rose-300 ring-1 ring-rose-500/25',
  },
};

function toneForPercent(v: number): Tone {
  if (v >= 90) return 'critical';
  if (v >= 75) return 'warning';
  return 'ok';
}

function formatUptime(sec: number): string {
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = sec % 60;
  if (d > 0) return `${d} 天 ${h} 小时`;
  if (h > 0) return `${h} 小时 ${m} 分`;
  if (m > 0) return `${m} 分 ${s} 秒`;
  return `${s} 秒`;
}

function formatClock(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '-';
  return date.toLocaleTimeString('zh-CN', { hour12: false });
}

function UsageBar({ percent, tone }: { percent: number; tone?: Tone }) {
  const resolved = tone ?? toneForPercent(percent);
  return (
    <div className="h-1.5 rounded-full bg-slate-200/80 dark:bg-slate-700/70 overflow-hidden shrink-0">
      <div
        className={`h-full rounded-full transition-all duration-300 ${TONE_BAR[resolved]}`}
        style={{ width: `${Math.min(100, Math.max(0, percent))}%` }}
      />
    </div>
  );
}

function Sparkline({ values, tone }: { values: number[]; tone: Tone }) {
  if (values.length < 2) return <div className="w-[116px] h-9 shrink-0" />;
  const w = 116;
  const h = 36;
  const min = Math.max(0, Math.min(...values) - 5);
  const max = Math.min(100, Math.max(...values) + 5);
  const range = Math.max(max - min, 1);
  const points = values
    .map((v, i) => `${(i / (values.length - 1)) * w},${h - ((v - min) / range) * h}`)
    .join(' ');
  const stroke = tone === 'ok' ? '#10b981' : tone === 'warning' ? '#f59e0b' : '#f43f5e';
  return (
    <svg viewBox={`0 0 ${w} ${h}`} className="w-[116px] h-9 shrink-0" aria-hidden="true">
      <polyline
        points={points}
        fill="none"
        stroke={stroke}
        strokeWidth="1.8"
        strokeLinecap="round"
        strokeLinejoin="round"
      />
    </svg>
  );
}

function MetricCard({
  label,
  value,
  sub,
  percent,
  history,
}: {
  label: string;
  value: string;
  sub: string;
  percent?: number;
  history?: number[];
}) {
  const tone = percent === undefined ? 'ok' : toneForPercent(percent);
  return (
    <div className="rounded-xl border border-slate-200/80 dark:border-slate-700/70 bg-white/70 dark:bg-slate-900/40 p-4 flex flex-col gap-2.5 min-w-0">
      <div className="flex items-center justify-between gap-2">
        <span className="text-xs text-slate-500 dark:text-slate-400">{label}</span>
        {percent !== undefined && (
          <span className={`text-[11px] font-semibold tabular-nums ${TONE_TEXT[tone]}`}>
            {percent.toFixed(0)}%
          </span>
        )}
      </div>
      <div className="flex items-end justify-between gap-2">
        <div className="min-w-0">
          <div className="text-xl font-semibold tabular-nums text-slate-900 dark:text-slate-50 truncate">
            {value}
          </div>
          <div className="text-[11px] text-slate-500 dark:text-slate-400 mt-0.5 truncate">{sub}</div>
        </div>
        {history && <Sparkline values={history} tone={tone} />}
      </div>
      {percent !== undefined && <UsageBar percent={percent} tone={tone} />}
    </div>
  );
}

function Panel({
  title,
  icon,
  action,
  children,
  className = '',
}: {
  title: string;
  icon: ReactNode;
  action?: ReactNode;
  children: ReactNode;
  className?: string;
}) {
  return (
    <section
      className={`rounded-xl border border-slate-200/80 dark:border-slate-700/70 bg-white/70 dark:bg-slate-900/40 p-4 flex flex-col gap-3 ${className}`}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 text-xs font-semibold text-slate-800 dark:text-slate-100">
          <span className="text-slate-500 dark:text-slate-400">{icon}</span>
          <span>{title}</span>
        </div>
        {action}
      </div>
      {children}
    </section>
  );
}

function UsageRow({
  label,
  detail,
  value,
  percent,
}: {
  label: string;
  detail: string;
  value: string;
  percent: number;
}) {
  const tone = toneForPercent(percent);
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <span className="font-medium text-slate-800 dark:text-slate-100">{label}</span>
        <span className={`font-semibold tabular-nums ${TONE_TEXT[tone]}`}>{value}</span>
      </div>
      <UsageBar percent={percent} tone={tone} />
      <div className="text-[11px] text-slate-500 dark:text-slate-400 truncate">{detail}</div>
    </div>
  );
}

function DiskRow({ disk }: { disk: DiskMount }) {
  const tone = toneForPercent(disk.usage);
  return (
    <div className="flex flex-col gap-1.5">
      <div className="flex items-baseline justify-between gap-3 text-xs">
        <div className="flex items-center gap-2 min-w-0">
          <span className="font-medium text-slate-800 dark:text-slate-100">{disk.path}</span>
          <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400 truncate">
            {disk.device} · {disk.fsType}
          </span>
        </div>
        <span className={`font-semibold tabular-nums shrink-0 ${TONE_TEXT[tone]}`}>{disk.usage}%</span>
      </div>
      <UsageBar percent={disk.usage} tone={tone} />
      <div className="text-[11px] text-slate-500 dark:text-slate-400 tabular-nums">
        {formatBytes(disk.used)} / {formatBytes(disk.total)} · 可用 {formatBytes(disk.free)}
      </div>
    </div>
  );
}

function CheckIcon({ status }: { status: HealthCheck['status'] }) {
  if (status === 'ok') return <CheckCircle2 className="w-3.5 h-3.5 text-emerald-500 shrink-0" />;
  if (status === 'warning') return <AlertTriangle className="w-3.5 h-3.5 text-amber-500 shrink-0" />;
  return <XCircle className="w-3.5 h-3.5 text-rose-500 shrink-0" />;
}

export function SystemStatusView() {
  const { connected, checkConnection, openApp } = useOs();
  const [status, setStatus] = useState<SystemStatus | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const [intervalMs, setIntervalMs] = useState(5000);
  const [cpuHistory, setCpuHistory] = useState<number[]>([]);
  const [memHistory, setMemHistory] = useState<number[]>([]);
  const [processSort, setProcessSort] = useState<'cpu' | 'memory'>('cpu');
  const busyRef = useRef(false);

  const load = useCallback(async () => {
    if (busyRef.current) return;
    busyRef.current = true;
    setLoading(true);
    try {
      const next = await systemApi.getStatus();
      setStatus(next);
      setError('');
      setCpuHistory((prev) => [...prev.slice(-19), next.cpu.usage]);
      setMemHistory((prev) => [...prev.slice(-19), next.memory.usage]);
    } catch (err) {
      setError(err instanceof Error ? err.message : '获取系统状态失败');
      void checkConnection();
    } finally {
      busyRef.current = false;
      setLoading(false);
    }
  }, [checkConnection]);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (intervalMs <= 0) return;
    const timer = window.setInterval(() => void load(), intervalMs);
    return () => window.clearInterval(timer);
  }, [intervalMs, load]);

  const overallKey: SystemStatus['status'] = status?.status ?? (error ? 'critical' : 'healthy');
  const overall = OVERALL_META[overallKey];
  const OverallIcon = overall.icon;
  const rootDisk = status?.disks.find((d) => d.path === '/') ?? status?.disks[0];
  const processes = status
    ? [...status.processes].sort((a, b) =>
        processSort === 'cpu' ? b.cpu - a.cpu : b.memory - a.memory
      )
    : [];

  return (
    <div className="h-full flex flex-col overflow-hidden bg-slate-50/60 dark:bg-slate-950/30 text-slate-800 dark:text-slate-100">
      <header className="shrink-0 flex items-center justify-between gap-3 px-5 py-3 border-b border-slate-200/75 dark:border-slate-700/65">
        <div className="flex items-center gap-3 min-w-0">
          <span className="text-sm font-semibold text-slate-900 dark:text-slate-50">系统状态</span>
          <span
            className={`inline-flex items-center gap-1.5 px-2.5 py-1 rounded-full text-[11px] font-medium shrink-0 ${overall.badge}`}
          >
            <OverallIcon className="w-3.5 h-3.5" />
            {overall.label}
          </span>
          {status && (
            <span className="text-[11px] text-slate-500 dark:text-slate-400 tabular-nums truncate">
              更新于 {formatClock(status.updatedAt)}
            </span>
          )}
        </div>
        <div className="flex items-center gap-2 shrink-0">
          <select
            aria-label="自动刷新间隔"
            value={intervalMs}
            onChange={(e) => setIntervalMs(Number(e.target.value))}
            className="h-7 px-2 rounded-md border border-slate-300/80 dark:border-slate-700 bg-white/80 dark:bg-slate-800/80 text-xs text-slate-700 dark:text-slate-200 focus:outline-none focus-visible:ring-2 focus-visible:ring-[#0067C0] dark:focus-visible:ring-[#4CC2FF] cursor-pointer"
          >
            {REFRESH_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </select>
          <Button
            size="sm"
            icon={<RefreshCw className={`w-3.5 h-3.5 ${loading ? 'animate-spin' : ''}`} />}
            onClick={() => void load()}
          >
            刷新
          </Button>
        </div>
      </header>

      <div className="flex-1 min-h-0 overflow-y-auto p-5 flex flex-col gap-4">
        {error && (
          <div
            role="alert"
            className="flex items-center justify-between gap-3 rounded-lg border border-rose-300/70 dark:border-rose-500/40 bg-rose-50 dark:bg-rose-950/30 px-3 py-2 text-xs text-rose-700 dark:text-rose-300"
          >
            <span>{error}</span>
            <Button size="sm" variant="secondary" onClick={() => void load()}>
              重试
            </Button>
          </div>
        )}

        {!status ? (
          loading ? (
            <Skeleton rows={10} />
          ) : null
        ) : (
          <>
            <div className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-3">
              <MetricCard
                label="CPU"
                value={`${status.cpu.usage.toFixed(1)}%`}
                sub={`${status.cpu.cores} 核 · 负载 ${status.cpu.load1} / ${status.cpu.load5} / ${status.cpu.load15}`}
                percent={status.cpu.usage}
                history={cpuHistory}
              />
              <MetricCard
                label="内存"
                value={formatBytes(status.memory.used)}
                sub={`共 ${formatBytes(status.memory.total)} · 可用 ${formatBytes(status.memory.available)}`}
                percent={status.memory.usage}
                history={memHistory}
              />
              <MetricCard
                label="根分区 /"
                value={`${rootDisk?.usage ?? 0}%`}
                sub={
                  rootDisk
                    ? `${formatBytes(rootDisk.used)} / ${formatBytes(rootDisk.total)}`
                    : '-'
                }
                percent={rootDisk?.usage}
              />
              <MetricCard
                label="运行时间"
                value={formatUptime(status.host.uptime)}
                sub={`${status.host.hostname} · ${status.host.os}`}
              />
            </div>

            <div className="grid grid-cols-1 lg:grid-cols-2 gap-4 items-start">
              <div className="flex flex-col gap-4 min-w-0">
                <Panel title="资源使用" icon={<Cpu className="w-4 h-4" />}>
                  <div className="flex flex-col gap-4">
                    <UsageRow
                      label="处理器"
                      detail={`${status.cpu.model} · ${status.cpu.cores} 核`}
                      value={`${status.cpu.usage.toFixed(1)}%`}
                      percent={status.cpu.usage}
                    />
                    <UsageRow
                      label="内存"
                      detail={`可用 ${formatBytes(status.memory.available)} · 缓存 ${formatBytes(status.memory.cached)}`}
                      value={`${formatBytes(status.memory.used)} / ${formatBytes(status.memory.total)}`}
                      percent={status.memory.usage}
                    />
                    <UsageRow
                      label="交换分区"
                      detail={`共 ${formatBytes(status.swap.total)}`}
                      value={`${formatBytes(status.swap.used)} / ${formatBytes(status.swap.total)}`}
                      percent={status.swap.usage}
                    />
                    <div className="border-t border-slate-200/75 dark:border-slate-700/65 pt-3 flex flex-col gap-3">
                      <div className="flex items-center gap-1.5 text-[11px] font-semibold text-slate-600 dark:text-slate-300">
                        <HardDrive className="w-3.5 h-3.5" />
                        <span>磁盘挂载</span>
                      </div>
                      {status.disks.map((disk) => (
                        <DiskRow key={disk.path} disk={disk} />
                      ))}
                    </div>
                  </div>
                </Panel>

                <Panel
                  title="进程"
                  icon={<Activity className="w-4 h-4" />}
                  action={
                    <div className="flex items-center gap-1 rounded-md bg-slate-100/80 dark:bg-slate-800/80 p-0.5">
                      {(['cpu', 'memory'] as const).map((key) => (
                        <button
                          key={key}
                          type="button"
                          onClick={() => setProcessSort(key)}
                          className={`px-2 py-0.5 rounded text-[11px] font-medium transition-colors cursor-pointer ${
                            processSort === key
                              ? 'bg-white dark:bg-slate-700 text-slate-900 dark:text-slate-50 shadow-sm'
                              : 'text-slate-500 dark:text-slate-400 hover:text-slate-800 dark:hover:text-slate-200'
                          }`}
                        >
                          {key === 'cpu' ? 'CPU' : '内存'}
                        </button>
                      ))}
                    </div>
                  }
                >
                  <div className="overflow-x-auto">
                    <table className="w-full text-xs border-collapse">
                      <thead>
                        <tr className="text-slate-500 dark:text-slate-400 text-left border-b border-slate-200/75 dark:border-slate-700/65">
                          <th className="py-1.5 pr-3 font-medium">PID</th>
                          <th className="py-1.5 pr-3 font-medium">名称</th>
                          <th className="py-1.5 pr-3 font-medium">用户</th>
                          <th className="py-1.5 pr-3 font-medium text-right">CPU</th>
                          <th className="py-1.5 pr-3 font-medium text-right">内存</th>
                          <th className="py-1.5 font-medium text-right">状态</th>
                        </tr>
                      </thead>
                      <tbody>
                        {processes.map((p) => (
                          <tr
                            key={p.pid}
                            className="border-b border-slate-100/80 dark:border-slate-800/70 last:border-0"
                          >
                            <td className="py-1.5 pr-3 font-mono text-slate-500 dark:text-slate-400">
                              {p.pid}
                            </td>
                            <td className="py-1.5 pr-3 font-medium text-slate-800 dark:text-slate-100">
                              {p.name}
                            </td>
                            <td className="py-1.5 pr-3 text-slate-500 dark:text-slate-400">{p.user}</td>
                            <td className="py-1.5 pr-3 text-right tabular-nums">{p.cpu.toFixed(1)}%</td>
                            <td className="py-1.5 pr-3 text-right tabular-nums">
                              {formatBytes(p.memory)}
                            </td>
                            <td className="py-1.5 text-right text-slate-500 dark:text-slate-400">
                              {p.state === 'running' ? '运行中' : '休眠'}
                            </td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                </Panel>
              </div>

              <div className="flex flex-col gap-4 min-w-0">
                <Panel title="健康检查" icon={<ShieldCheck className="w-4 h-4" />}>
                  <div className="flex flex-col gap-2.5">
                    {status.checks.map((check) => (
                      <div
                        key={check.name}
                        className="flex items-center justify-between gap-3 text-xs rounded-lg bg-slate-50/80 dark:bg-slate-800/45 px-3 py-2"
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <CheckIcon status={check.status} />
                          <span className="font-medium text-slate-800 dark:text-slate-100 shrink-0">
                            {check.name}
                          </span>
                          <span className="text-slate-500 dark:text-slate-400 truncate">
                            {check.detail}
                          </span>
                        </div>
                        <span className="text-[11px] tabular-nums text-slate-500 dark:text-slate-400 shrink-0">
                          {check.latencyMs} ms
                        </span>
                      </div>
                    ))}
                  </div>
                </Panel>

                <Panel
                  title="服务"
                  icon={<Server className="w-4 h-4" />}
                  action={
                    <button
                      type="button"
                      onClick={() => openApp('software-center')}
                      className="text-[11px] font-medium text-[#0067C0] dark:text-[#4CC2FF] hover:underline cursor-pointer"
                    >
                      管理服务
                    </button>
                  }
                >
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2">
                    {status.services.map((svc) => {
                      const running = svc.state === 'running';
                      return (
                        <div
                          key={svc.name}
                          className="flex items-center justify-between gap-2 rounded-lg bg-slate-50/80 dark:bg-slate-800/45 px-3 py-2 text-xs"
                        >
                          <div className="flex items-center gap-2 min-w-0">
                            <span
                              className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                                running ? 'bg-emerald-500' : 'bg-slate-400 dark:bg-slate-500'
                              }`}
                            />
                            <div className="min-w-0">
                              <div className="font-medium font-mono text-slate-800 dark:text-slate-100 truncate">
                                {svc.name}
                              </div>
                              <div className="text-[11px] text-slate-500 dark:text-slate-400 truncate">
                                {svc.description}
                              </div>
                            </div>
                          </div>
                          <span
                            className={`text-[11px] shrink-0 ${
                              running
                                ? 'text-emerald-600 dark:text-emerald-400'
                                : 'text-slate-500 dark:text-slate-400'
                            }`}
                          >
                            {running ? '运行中' : svc.state === 'installed' ? '已安装' : '已停止'}
                          </span>
                        </div>
                      );
                    })}
                  </div>
                </Panel>

                <Panel title="网络" icon={<Network className="w-4 h-4" />}>
                  <div className="flex flex-col gap-2.5">
                    {status.network.interfaces.map((iface) => (
                      <div
                        key={iface.name}
                        className="flex items-center justify-between gap-3 rounded-lg bg-slate-50/80 dark:bg-slate-800/45 px-3 py-2 text-xs"
                      >
                        <div className="flex items-center gap-2 min-w-0">
                          <span
                            className={`w-1.5 h-1.5 rounded-full shrink-0 ${
                              iface.state === 'up' ? 'bg-emerald-500' : 'bg-rose-500'
                            }`}
                          />
                          <span className="font-mono font-medium text-slate-800 dark:text-slate-100">
                            {iface.name}
                          </span>
                          <span className="font-mono text-[11px] text-slate-500 dark:text-slate-400 truncate">
                            {iface.address}
                          </span>
                        </div>
                        <div className="text-right tabular-nums shrink-0">
                          <div className="text-slate-700 dark:text-slate-200">
                            ↓ {iface.rxSpeed} KB/s · ↑ {iface.txSpeed} KB/s
                          </div>
                          <div className="text-[11px] text-slate-500 dark:text-slate-400">
                            累计 {formatBytes(iface.rxBytes)} / {formatBytes(iface.txBytes)}
                          </div>
                        </div>
                      </div>
                    ))}
                  </div>
                </Panel>

                <Panel
                  title="系统信息"
                  icon={<MemoryStick className="w-4 h-4" />}
                >
                  <dl className="grid grid-cols-2 gap-x-5 gap-y-2.5 text-xs">
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">主机名</dt>
                      <dd className="font-mono font-medium mt-0.5">{status.host.hostname}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">系统</dt>
                      <dd className="font-medium mt-0.5">{status.host.os}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">内核</dt>
                      <dd className="font-mono font-medium mt-0.5">{status.host.kernel}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">架构</dt>
                      <dd className="font-mono font-medium mt-0.5">{status.host.arch}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">当前用户</dt>
                      <dd className="font-mono font-medium mt-0.5">{status.host.user}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">主目录</dt>
                      <dd className="font-mono font-medium mt-0.5">{status.host.home}</dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">后端连接</dt>
                      <dd
                        className={`font-medium mt-0.5 ${
                          connected
                            ? 'text-emerald-600 dark:text-emerald-400'
                            : 'text-rose-600 dark:text-rose-400'
                        }`}
                      >
                        {connected ? '已连接' : '未连接'}
                      </dd>
                    </div>
                    <div>
                      <dt className="text-slate-500 dark:text-slate-400">运行时间</dt>
                      <dd className="font-medium mt-0.5">{formatUptime(status.host.uptime)}</dd>
                    </div>
                  </dl>
                </Panel>
              </div>
            </div>
          </>
        )}
      </div>
    </div>
  );
}
