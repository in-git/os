import { useEffect, useState, type FormEvent } from 'react';
import { Check, LogOut, Moon, Palette, ShieldCheck, Sun } from 'lucide-react';
import { authApi, envApi, systemApi, type SystemInfo } from '../../api';
import { Button, Input } from '../../components';
import { WALLPAPERS } from '../../config/osConfig';
import { useOs } from '../../store/osContext';
import { formatBytes } from '../../utils/file';

type SettingsSection = 'appearance' | 'account';

export function SettingsView() {
  const {
    account,
    theme,
    wallpaperId,
    setTheme,
    setWallpaperId,
    checkConnection,
    pushToast,
    connected,
    logout,
  } = useOs();

  const [section, setSection] = useState<SettingsSection>('appearance');
  const [oldPassword, setOldPassword] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [errors, setErrors] = useState<{
    oldPassword?: string;
    newPassword?: string;
    confirmPassword?: string;
    form?: string;
  }>({});
  const [busy, setBusy] = useState(false);
  const [sysInfo, setSysInfo] = useState<SystemInfo | null>(null);
  const [envBackend, setEnvBackend] = useState<{ backend: string; host: string } | null>(null);

  useEffect(() => {
    void systemApi
      .getInfo()
      .then((info) => setSysInfo(info))
      .catch(() => setSysInfo(null));
    void envApi
      .getStatus()
      .then((res) => setEnvBackend({ backend: res.backend, host: res.host }))
      .catch(() => setEnvBackend(null));
  }, []);

  const handleChangePassword = async (e: FormEvent) => {
    e.preventDefault();
    if (busy) return;
    const next: typeof errors = {};
    if (!oldPassword) next.oldPassword = '请输入当前密码';
    if (newPassword.length < 12 || newPassword.length > 128) {
      next.newPassword = '密码需为 12-128 位';
    }
    if (confirmPassword !== newPassword) {
      next.confirmPassword = '两次输入的密码不一致';
    }
    setErrors(next);
    if (Object.keys(next).length > 0) return;

    setBusy(true);
    try {
      await authApi.changePassword({ oldPassword, newPassword, confirmPassword });
      setOldPassword('');
      setNewPassword('');
      setConfirmPassword('');
      pushToast('success', '密码已更新');
    } catch (err) {
      setErrors({ form: err instanceof Error ? err.message : '修改失败' });
    } finally {
      setBusy(false);
    }
  };

  const handleLogout = async () => {
    try {
      await logout();
    } catch {
      pushToast('error', '退出失败');
    }
  };

  const navItems: Array<{ id: SettingsSection; label: string; icon: typeof Palette }> = [
    { id: 'appearance', label: '外观', icon: Palette },
    { id: 'account', label: '账户与安全', icon: ShieldCheck },
  ];

  return (
    <div className="h-full flex text-slate-800 dark:text-slate-100">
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

      <main className="flex-1 min-w-0 overflow-y-auto p-6">
        {section === 'appearance' ? (
          <div className="max-w-xl flex flex-col gap-6">
            <h2 className="text-base font-semibold text-slate-900 dark:text-slate-100">外观</h2>

            <div className="flex flex-col gap-2.5">
              <span className="text-xs font-medium text-slate-600 dark:text-slate-300">主题模式</span>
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

            <div className="flex flex-col gap-2.5">
              <span className="text-xs font-medium text-slate-600 dark:text-slate-300">桌面壁纸</span>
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
              <h2 className="text-base font-semibold text-slate-900 dark:text-slate-100">账户与安全</h2>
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

            <dl className="grid grid-cols-2 gap-y-2.5 gap-x-6 p-4 rounded-xl border border-slate-200/80 dark:border-slate-700/70 bg-slate-50/70 dark:bg-slate-900/35 text-xs">
              <div>
                <dt className="text-slate-500 dark:text-slate-400">当前账户</dt>
                <dd className="font-medium mt-0.5">{account?.username ?? '-'}</dd>
              </div>
              <div>
                <dt className="text-slate-500 dark:text-slate-400">角色</dt>
                <dd className="font-medium mt-0.5">{account?.role ?? '-'}</dd>
              </div>
              {sysInfo && (
                <>
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">主机名</dt>
                    <dd className="font-mono font-medium mt-0.5">{sysInfo.hostname}</dd>
                  </div>
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">系统</dt>
                    <dd className="font-medium mt-0.5">{sysInfo.os}</dd>
                  </div>
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">内存</dt>
                    <dd className="font-mono tabular-nums mt-0.5">
                      {formatBytes(sysInfo.memoryTotal - sysInfo.memoryFree)} / {formatBytes(sysInfo.memoryTotal)}
                    </dd>
                  </div>
                </>
              )}
              {envBackend && (
                <>
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">环境安装引擎</dt>
                    <dd className="font-medium mt-0.5">
                      {envBackend.backend === 'ssh-apt' ? 'SSH 真实主机' : '虚拟环境模拟'}
                    </dd>
                  </div>
                  <div>
                    <dt className="text-slate-500 dark:text-slate-400">环境目标主机</dt>
                    <dd className="font-mono font-medium mt-0.5">{envBackend.host}</dd>
                  </div>
                </>
              )}
            </dl>

            <form onSubmit={handleChangePassword} className="flex flex-col gap-3.5">
              <Input
                label="当前密码"
                type="password"
                autoComplete="current-password"
                value={oldPassword}
                maxLength={128}
                error={errors.oldPassword}
                onChange={(e) => {
                  setOldPassword(e.target.value);
                  setErrors((p) => ({ ...p, oldPassword: undefined, form: undefined }));
                }}
              />
              <Input
                label="新密码"
                type="password"
                autoComplete="new-password"
                value={newPassword}
                maxLength={128}
                error={errors.newPassword}
                onChange={(e) => {
                  setNewPassword(e.target.value);
                  setErrors((p) => ({ ...p, newPassword: undefined, form: undefined }));
                }}
              />
              <Input
                label="确认新密码"
                type="password"
                autoComplete="new-password"
                value={confirmPassword}
                maxLength={128}
                error={errors.confirmPassword}
                onChange={(e) => {
                  setConfirmPassword(e.target.value);
                  setErrors((p) => ({ ...p, confirmPassword: undefined, form: undefined }));
                }}
              />
              {errors.form && (
                <span role="alert" className="text-xs text-rose-600 dark:text-rose-400">
                  {errors.form}
                </span>
              )}
              <div className="flex items-center gap-2 pt-2">
                <Button variant="primary" type="submit" disabled={busy}>
                  修改密码
                </Button>
                <Button
                  variant="secondary"
                  icon={<LogOut className="w-3.5 h-3.5" />}
                  onClick={() => void handleLogout()}
                >
                  退出登录
                </Button>
                <Button
                  variant="secondary"
                  onClick={() => void checkConnection()}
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
