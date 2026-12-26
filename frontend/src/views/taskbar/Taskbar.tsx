import { useEffect, useState } from 'react';
import { LayoutGrid, Moon, Sun, Wifi, WifiOff } from 'lucide-react';
import { AppIcon } from '../../components';
import { APP_LIST } from '../../config/osConfig';
import { useOs } from '../../store/osContext';

function formatClock(now: Date) {
  const time = now.toLocaleTimeString('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  });
  const date = now.toLocaleDateString('zh-CN', {
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
  });
  return { time, date };
}

export function Taskbar() {
  const {
    windows,
    activeWindowId,
    theme,
    startOpen,
    connected,
    toggleStart,
    toggleTaskbarApp,
    toggleTheme,
    minimizeAll,
    openApp,
  } = useOs();

  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 15000);
    return () => window.clearInterval(timer);
  }, []);

  const clock = formatClock(now);

  return (
    <footer
      aria-label="任务栏"
      className="fixed bottom-0 inset-x-0 h-12 z-[8500] acrylic-panel border-t border-slate-200/75 dark:border-slate-700/70 flex items-center justify-between px-3"
    >
      {/* Left spacer to keep main icons truly centered on desktop */}
      <div className="hidden sm:flex items-center w-36 shrink-0" />

      {/* Centered dock */}
      <nav className="flex items-center gap-1.5 mx-auto">
        <button
          type="button"
          aria-label="开始"
          aria-expanded={startOpen}
          onClick={toggleStart}
          className={`w-10 h-10 rounded-lg flex items-center justify-center transition-colors duration-150 cursor-pointer ${
            startOpen
              ? 'bg-slate-200/90 dark:bg-slate-700/80 text-[#0067C0] dark:text-[#4CC2FF]'
              : 'text-[#0067C0] dark:text-[#4CC2FF] hover:bg-slate-200/70 dark:hover:bg-slate-700/60'
          }`}
        >
          <LayoutGrid className="w-5 h-5" strokeWidth={2.2} />
        </button>

        {APP_LIST.map((app) => {
          const openInstances = windows.filter((w) => w.appId === app.id);
          const isOpen = openInstances.length > 0;
          const isActive = openInstances.some((w) => w.id === activeWindowId && !w.minimized);

          return (
            <button
              key={app.id}
              type="button"
              aria-label={app.title}
              title={app.title}
              onClick={() => toggleTaskbarApp(app.id)}
              className={`relative w-10 h-10 rounded-lg flex items-center justify-center transition-all duration-150 cursor-pointer ${
                isActive
                  ? 'bg-white/80 dark:bg-slate-700/75 shadow-sm'
                  : 'hover:bg-slate-200/65 dark:hover:bg-slate-700/50'
              }`}
            >
              <AppIcon appId={app.id} size="md" />
              {isOpen && (
                <span
                  aria-hidden="true"
                  className={`absolute bottom-1 h-[3px] rounded-full transition-all duration-150 ${
                    isActive
                      ? 'w-4 bg-[#0067C0] dark:bg-[#4CC2FF]'
                      : 'w-1.5 bg-slate-500/75 dark:bg-slate-400/75'
                  }`}
                />
              )}
            </button>
          );
        })}
      </nav>

      {/* System Tray */}
      <div className="flex items-center gap-1 shrink-0 w-36 justify-end">
        <button
          type="button"
          aria-label={connected ? '已连接' : '连接断开'}
          title={connected ? '已连接' : '连接断开'}
          onClick={() => openApp('settings')}
          className="w-8 h-8 rounded-md flex items-center justify-center text-slate-700 dark:text-slate-200 hover:bg-slate-200/65 dark:hover:bg-slate-700/60 transition-colors cursor-pointer"
        >
          {connected ? (
            <Wifi className="w-3.5 h-3.5 text-emerald-600 dark:text-emerald-400" />
          ) : (
            <WifiOff className="w-3.5 h-3.5 text-rose-600 dark:text-rose-400" />
          )}
        </button>

        <button
          type="button"
          aria-label={theme === 'dark' ? '切换浅色主题' : '切换深色主题'}
          title={theme === 'dark' ? '浅色主题' : '深色主题'}
          onClick={toggleTheme}
          className="w-8 h-8 rounded-md flex items-center justify-center text-slate-700 dark:text-slate-200 hover:bg-slate-200/65 dark:hover:bg-slate-700/60 transition-colors cursor-pointer"
        >
          {theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />}
        </button>

        <button
          type="button"
          aria-label="显示桌面"
          title="显示桌面"
          onClick={minimizeAll}
          className="flex flex-col items-end justify-center px-2 h-9 rounded-md hover:bg-slate-200/65 dark:hover:bg-slate-700/60 transition-colors cursor-pointer tabular-nums leading-tight"
        >
          <span className="text-[11px] font-medium text-slate-800 dark:text-slate-100">
            {clock.time}
          </span>
          <span className="text-[10px] text-slate-600 dark:text-slate-400">
            {clock.date}
          </span>
        </button>
      </div>
    </footer>
  );
}
