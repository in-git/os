import { useEffect, useState, type FormEvent } from 'react';
import { Check, Moon, Palette, RefreshCw, Server, Sun } from 'lucide-react';
import {
  getConnectionConfig,
  saveConnectionConfig,
  setRuntimeAuthToken,
  systemApi,
  type SystemInfo,
} from '../../api';
import { Button, Input } from '../../components';
import { WALLPAPERS } from '../../config/osConfig';
import { useOs } from '../../store/osContext';
import { formatBytes } from '../../utils/file';

type SettingsSection = 'appearance' | 'connection';

export function SettingsView() {
  const {
    theme,
    wallpaperId,
    setTheme,
    setWallpaperId,
    checkConnection,
    pushToast,
    connected,
  } = useOs();

  const [section, setSection] = useState<SettingsSection>('appearance');
  const [baseUrl, setBaseUrl] = useState('');
  const [wsUrl, setWsUrl] = useState('');
  const [token, setToken] = useState('');
  const [timeoutMs, setTimeoutMs] = useState('15000');
  const [errors, setErrors] = useState<{ baseUrl?: string; wsUrl?: string; timeoutMs?: string }>({});
  const [testing, setTesting] = useState(false);
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);

  useEffect(() => {
    const cfg = getConnectionConfig();
    setBaseUrl(cfg.baseUrl);
    setWsUrl(cfg.wsUrl);
    setTimeoutMs(String(cfg.timeoutMs));
    void systemApi
      .getInfo()
      .then((info) => setSysInfo(info))
      .catch(() => setSysInfo(null));
  }, []);

  const validateAndSave = (e: FormEvent) => {
    e.preventDefault();
    const nextErr: { baseUrl?: string; wsUrl?: string; timeoutMs?: string } = {};
    const trimmedBase = baseUrl.trim();
    const trimmedWs = wsUrl.trim();
    const numTimeout = Number(timeoutMs);

    if (trimmedBase && !/^https?:\/\/.+/.test(trimmedBase)) {
      nextErr.baseUrl = '请输入有效 HTTP/HTTPS 地址';
    }
    if (trimmedWs && !/^wss?:\/\/.+/.test(trimmedWs)) {
      nextErr.wsUrl = '请输入有效 WS/WSS 地址';
    }
    if (!Number.isFinite(numTimeout) || numTimeout < 1000 || numTimeout > 60000) {
      nextErr.timeoutMs = '范围 1000–60000 ms';
    }

    setErrors(nextErr);
    if (Object.keys(nextErr).length > 0) return;

    saveConnectionConfig({
      baseUrl: trimmedBase,
      wsUrl: trimmedWs,
      timeoutMs: numTimeout,
    });
    setRuntimeAuthToken(token);
    pushToast('success', '连接配置已保存');
    void handleTestConnection();
  };

  const handleTestConnection = async () => {
    setTesting(true);
    const ok = await checkConnection();
    setTesting(false);
    if (ok) {
      pushToast('success', '连接正常');
      try {
        setSysInfo(await systemApi.getInfo());
      } catch {
        // keep current info
      }
    } else {
      pushToast('error', '无法连接目标主机');
    }
  };

  const navItems: Array<{ id: SettingsSection; label: string; icon: typeof Palette }> = [
    { id: 'appearance', label: '外观', icon: Palette },
    { id: 'connection', label: '主机连接', icon: Server },
  ];

  return (
    <div className="h-full flex text-slate-800 dark:text-slate-100">
      {/* Sidebar */}
      <aside className="w-44 shrink-0 border-r border-slate-200/75 dark:border-slate-700/65 bg-slate-50/50 dark:bg-slate-900/25 p-2 flex flex-col gap-1">
        {navItems.map((item) => {
          const Icon = item.icon;
          const active = section === item.id;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => setSection(item.id)}
              className={`flex items-center gap-2.5 px-3 h-9 rounded-lg text-xs font-medium text-left transition-colors cursor-pointer ${
                active
                  ? 'bg-[#0067C0]/12 text-[#0067C0] dark:bg-[#4CC2FF]/15 dark:text-[#4CC2FF]'
                  : 'text-slate-700 dark:text-slate-200 hover:bg-slate-200/60 dark:hover:bg-slate-700/50'
              }`}
            >
              <Icon className="w-4 h-4 shrink-0" />
              <span>{item.label}</span>
            </button>
          );
        })}
      </aside>

      {/* Main Content */}
      <main className="flex-1 min-w-0 overflow-y-auto p-6">
        {section === 'appearance' ? (
          <div className="max-w-xl flex flex-col gap-6">
            <h2 className="text-base font-semibold text-slate-900 dark:text-slate-100">
              外观
            </h2>

            {/* Theme Selector */}
            <div className="flex flex-col gap-2.5">
              <span className="text-xs font-medium text-slate-600 dark:text-slate-300">
                主题模式
              </span>
              <div className="grid grid-cols-2 gap-3 max-w-sm">
                <button
                  type="button"
                  onClick={() => setTheme('light')}
                  className={`flex items-center gap-2.5 px-4 h-12 rounded-xl border text-xs font-medium transition-colors cursor-pointer ${
                    theme === 'light'
                      ? 'border-[#0067C0] bg-[#0067C0]/8 text-[#0067C0]'
                      : 'border-slate-200 dark:border-slate-700 hover:bg-slate-100/70 dark:hover:bg-slate-800/60'
                  }`}
                >
                  <Sun className="w-4 h-4" />
                  <span>浅色</span>
                </button>
                <button
                  type="button"
                  onClick={() => setTheme('dark')}
                  className={`flex items-center gap-2.5 px-4 h-12 rounded-xl border text-xs font-medium transition-colors cursor-pointer ${
                    theme === 'dark'
                      ? 'border-[#4CC2FF] bg-[#4CC2FF]/12 text-[#4CC2FF]'
                      : 'border-slate-200 dark:border-slate-700 hover:bg-slate-100/70 dark:hover:bg-slate-800/60'
                  }`}
                >
                  <Moon className="w-4 h-4" />
                  <span>深色</span>
                </button>
              </div>
            </div>

            {/* Wallpaper Selector */}
            <div className="flex flex-col gap-2.5">
              <span className="text-xs font-medium text-slate-600 dark:text-slate-300">
                桌面壁纸
              </span>
              <div className="grid grid-cols-3 gap-3">
                {WALLPAPERS.map((wp) => {
                  const selected = wallpaperId === wp.id;
                  return (
                    <button
                      key={wp.id}
                      type="button"
                      onClick={() => {
                        setWallpaperId(wp.id);
                        setTheme(wp.defaultTheme);
                      }}
                      className={`group relative rounded-xl overflow-hidden border-2 transition-all cursor-pointer text-left ${
                        selected
                          ? 'border-[#0067C0] dark:border-[#4CC2FF]'
                          : 'border-transparent hover:border-slate-300 dark:hover:border-slate-600'
                      }`}
                    >
                      <div className="aspect-video w-full overflow-hidden bg-slate-200 dark:bg-slate-800">
                        <img
                          src={wp.src}
                          alt={wp.name}
                          referrerPolicy="no-referrer"
                          className="w-full h-full object-cover group-hover:scale-105 transition-transform duration-200"
                        />
                      </div>
                      <div className="flex items-center justify-between px-2.5 py-1.5 bg-white/85 dark:bg-slate-900/80 text-[11px] font-medium">
                        <span>{wp.name}</span>
                        {selected && <Check className="w-3.5 h-3.5 text-[#0067C0] dark:text-[#4CC2FF]" />}
                      </div>
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        ) : (
          <div className="max-w-lg flex flex-col gap-6">
            <div className="flex items-center justify-between">
              <h2 className="text-base font-semibold text-slate-900 dark:text-slate-100">
                主机连接
              </h2>
              <span
                className={`text-xs font-medium ${
                  connected
                    ? 'text-emerald-600 dark:text-emerald-400'
                    : 'text-rose-600 dark:text-rose-400'
                }`}
              >
                {connected ? '已连接' : '未连接'}
              </span>
            </div>

            {sysInfo && (
              <dl className="grid grid-cols-2 gap-y-2.5 gap-x-6 p-4 rounded-xl border border-slate-200/80 dark:border-slate-700/70 bg-slate-50/70 dark:bg-slate-900/35 text-xs">
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">主机名</dt>
                  <dd className="font-mono font-medium mt-0.5">{sysInfo.hostname}</dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">系统</dt>
                  <dd className="font-medium mt-0.5">{sysInfo.os}</dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">内核</dt>
                  <dd className="font-mono mt-0.5">{sysInfo.kernel}</dd>
                </div>
                <div>
                  <dt className="text-slate-500 dark:text-slate-400">内存</dt>
                  <dd className="font-mono tabular-nums mt-0.5">
                    {formatBytes(sysInfo.memoryTotal - sysInfo.memoryFree)} / {formatBytes(sysInfo.memoryTotal)}
                  </dd>
                </div>
              </dl>
            )}

            <form onSubmit={validateAndSave} className="flex flex-col gap-3.5">
              <Input
                label="API 服务地址"
                value={baseUrl}
                placeholder="https://linux-host:8080"
                error={errors.baseUrl}
                className="font-mono"
                onChange={(e) => {
                  setBaseUrl(e.target.value);
                  if (errors.baseUrl) setErrors((p) => ({ ...p, baseUrl: undefined }));
                }}
              />
              <Input
                label="PTY WebSocket 地址"
                value={wsUrl}
                placeholder="wss://linux-host:8080/api/terminal/ws"
                error={errors.wsUrl}
                className="font-mono"
                onChange={(e) => {
                  setWsUrl(e.target.value);
                  if (errors.wsUrl) setErrors((p) => ({ ...p, wsUrl: undefined }));
                }}
              />
              <Input
                label="访问令牌"
                type="password"
                value={token}
                placeholder="Bearer Token"
                className="font-mono"
                onChange={(e) => setToken(e.target.value)}
              />
              <Input
                label="请求超时 (ms)"
                type="number"
                min={1000}
                max={60000}
                value={timeoutMs}
                error={errors.timeoutMs}
                className="font-mono tabular-nums"
                onChange={(e) => {
                  setTimeoutMs(e.target.value);
                  if (errors.timeoutMs) setErrors((p) => ({ ...p, timeoutMs: undefined }));
                }}
              />

              <div className="flex items-center gap-2 pt-2">
                <Button variant="primary" type="submit">
                  保存并应用
                </Button>
                <Button
                  variant="secondary"
                  disabled={testing}
                  icon={<RefreshCw className={`w-3.5 h-3.5 ${testing ? 'animate-spin' : ''}`} />}
                  onClick={() => void handleTestConnection()}
                >
                  测试连接
                </Button>
              </div>
            </form>
          </div>
        )}
      </main>
    </div>
  );
}
