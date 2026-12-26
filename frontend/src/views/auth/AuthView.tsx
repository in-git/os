import { useEffect, useState, type FormEvent } from 'react';
import { Eye, EyeOff, KeyRound, LockKeyhole, Moon, ShieldCheck, Sun, UserRound } from 'lucide-react';
import { Button, Input } from '../../components';
import { WALLPAPERS } from '../../config/osConfig';
import { login, setupAccount, type Account } from '../../store/auth';
import type { ThemeMode } from '../../types/os';

const THEME_KEY = 'os.theme';
const WALLPAPER_KEY = 'os.wallpaper';

interface AuthViewProps {
  initialized: boolean | null;
  serverError?: string;
  onRetry: () => void;
  onAuthenticated: (account: Account) => void;
}

function readTheme(): ThemeMode {
  try {
    return localStorage.getItem(THEME_KEY) === 'dark' ? 'dark' : 'light';
  } catch {
    return 'light';
  }
}

function readWallpaper(): string {
  try {
    const saved = localStorage.getItem(WALLPAPER_KEY);
    if (saved && WALLPAPERS.some((w) => w.id === saved)) return saved;
  } catch {
    // ignore
  }
  return WALLPAPERS[0].id;
}

export function AuthView({ initialized, serverError, onRetry, onAuthenticated }: AuthViewProps) {
  const [theme, setTheme] = useState<ThemeMode>(readTheme);
  const wallpaper = WALLPAPERS.find((w) => w.id === readWallpaper()) || WALLPAPERS[0];

  const [username, setUsername] = useState('');
  const [password, setPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [setupKey, setSetupKey] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [showConfirm, setShowConfirm] = useState(false);
  const [errors, setErrors] = useState<{
    username?: string;
    password?: string;
    confirm?: string;
    setupKey?: string;
    form?: string;
  }>({});
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    document.documentElement.classList.toggle('dark', theme === 'dark');
    try {
      localStorage.setItem(THEME_KEY, theme);
    } catch {
      // ignore
    }
  }, [theme]);

  const toggleTheme = () => setTheme((prev) => (prev === 'dark' ? 'light' : 'dark'));
  const isSetup = initialized === false;

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (busy || initialized === null) return;

    const name = username.trim();
    const next: typeof errors = {};
    if (isSetup) {
      if (!/^[A-Za-z0-9_-]{2,24}$/.test(name)) {
        next.username = '用户名需为 2-24 位字母、数字、下划线或连字符';
      }
      if (password.length < 12 || password.length > 128) {
        next.password = '密码需为 12-128 位';
      }
      if (confirmPassword !== password) {
        next.confirm = '两次输入的密码不一致';
      }
      if (!setupKey.trim()) {
        next.setupKey = '请输入初始化密钥';
      }
    } else {
      if (!name) next.username = '请输入用户名';
      if (!password) next.password = '请输入密码';
    }

    setErrors(next);
    if (Object.keys(next).length > 0) return;

    setBusy(true);
    try {
      const account = isSetup
        ? await setupAccount({ username: name, password, confirmPassword, setupKey: setupKey.trim() })
        : await login({ username: name, password });
      onAuthenticated(account);
    } catch (err) {
      setErrors({ form: err instanceof Error ? err.message : '操作失败' });
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="relative w-full h-full overflow-hidden bg-slate-200 dark:bg-slate-950">
      <img
        src={wallpaper.src}
        alt=""
        aria-hidden="true"
        referrerPolicy="no-referrer"
        className="pointer-events-none select-none fixed inset-0 w-full h-full object-cover"
      />
      <div
        aria-hidden="true"
        className={`pointer-events-none fixed inset-0 ${
          theme === 'dark' ? 'bg-slate-950/35' : 'bg-white/15'
        }`}
      />

      <button
        type="button"
        aria-label={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}
        title={theme === 'dark' ? '浅色主题' : '深色主题'}
        onClick={toggleTheme}
        className="fixed top-4 right-4 z-10 w-9 h-9 rounded-lg acrylic-panel border border-slate-200/80 dark:border-slate-700/75 flex items-center justify-center text-slate-700 dark:text-slate-200 hover:bg-slate-200/70 dark:hover:bg-slate-700/60 transition-colors cursor-pointer"
      >
        {theme === 'dark' ? <Sun className="w-4 h-4" /> : <Moon className="w-4 h-4" />}
      </button>

      <div className="relative z-10 w-full h-full flex items-center justify-center p-4">
        <div
          role="dialog"
          aria-label={isSetup ? '初始化系统' : '登录'}
          className="w-[400px] max-w-full rounded-2xl border border-slate-200/80 dark:border-slate-700/75 acrylic-panel shadow-2xl overflow-hidden animate-win-pop"
        >
          <div className="px-8 pt-8 pb-6 flex flex-col items-center gap-3">
            <div className="w-12 h-12 rounded-xl bg-[#0067C0] dark:bg-[#4CC2FF] text-white dark:text-slate-950 flex items-center justify-center shadow-sm">
              <ShieldCheck className="w-6 h-6" strokeWidth={2} />
            </div>
            <h1 className="text-lg font-semibold tracking-tight text-slate-900 dark:text-slate-100">
              {isSetup ? '初始化系统' : '登录系统'}
            </h1>
          </div>

          <form onSubmit={handleSubmit} noValidate className="px-8 pb-8 flex flex-col gap-4">
            <Input
              label="用户名"
              autoFocus
              autoComplete="username"
              value={username}
              disabled={initialized === null}
              onChange={(e) => {
                setUsername(e.target.value);
                setErrors((prev) => ({ ...prev, username: undefined, form: undefined }));
              }}
              placeholder="用户名"
              maxLength={24}
              leadingIcon={<UserRound className="w-3.5 h-3.5" />}
              error={errors.username}
            />

            <Input
              label="密码"
              type={showPassword ? 'text' : 'password'}
              autoComplete={isSetup ? 'new-password' : 'current-password'}
              value={password}
              disabled={initialized === null}
              onChange={(e) => {
                setPassword(e.target.value);
                setErrors((prev) => ({ ...prev, password: undefined, confirm: undefined, form: undefined }));
              }}
              placeholder="密码"
              maxLength={128}
              leadingIcon={<LockKeyhole className="w-3.5 h-3.5" />}
              trailing={
                <button
                  type="button"
                  aria-label={showPassword ? '隐藏密码' : '显示密码'}
                  onClick={() => setShowPassword((prev) => !prev)}
                  className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-300 cursor-pointer"
                >
                  {showPassword ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                </button>
              }
              error={errors.password}
            />

            {isSetup && (
              <>
                <Input
                  label="确认密码"
                  type={showConfirm ? 'text' : 'password'}
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => {
                    setConfirmPassword(e.target.value);
                    setErrors((prev) => ({ ...prev, confirm: undefined, form: undefined }));
                  }}
                  placeholder="确认密码"
                  maxLength={128}
                  leadingIcon={<LockKeyhole className="w-3.5 h-3.5" />}
                  trailing={
                    <button
                      type="button"
                      aria-label={showConfirm ? '隐藏密码' : '显示密码'}
                      onClick={() => setShowConfirm((prev) => !prev)}
                      className="text-slate-400 hover:text-slate-600 dark:hover:text-slate-300 cursor-pointer"
                    >
                      {showConfirm ? <EyeOff className="w-3.5 h-3.5" /> : <Eye className="w-3.5 h-3.5" />}
                    </button>
                  }
                  error={errors.confirm}
                />

                <Input
                  label="初始化密钥"
                  type="password"
                  autoComplete="off"
                  value={setupKey}
                  onChange={(e) => {
                    setSetupKey(e.target.value);
                    setErrors((prev) => ({ ...prev, setupKey: undefined, form: undefined }));
                  }}
                  placeholder="初始化密钥"
                  maxLength={128}
                  leadingIcon={<KeyRound className="w-3.5 h-3.5" />}
                  error={errors.setupKey}
                />
              </>
            )}

            {(errors.form || serverError) && (
              <span role="alert" className="text-xs text-rose-600 dark:text-rose-400">
                {errors.form || serverError}
              </span>
            )}

            {serverError ? (
              <Button type="button" variant="secondary" onClick={onRetry} className="h-9 w-full mt-1">
                重试
              </Button>
            ) : (
              <Button type="submit" variant="primary" disabled={busy} className="h-9 w-full mt-1">
                {isSetup ? '完成初始化' : '登录'}
              </Button>
            )}
          </form>
        </div>
      </div>
    </div>
  );
}
