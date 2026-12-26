import { useMemo, useState, type MouseEvent } from 'react';
import { FolderOpen, Layers3, Moon, Package, Palette, RefreshCw, Sun } from 'lucide-react';
import {
  AppIcon,
  ContextMenu,
  ToastStack,
  WindowFrame,
  type ContextMenuItem,
} from '../../components';
import { APP_LIST, WALLPAPERS } from '../../config/osConfig';
import { useOs } from '../../store/osContext';
import type { AppId, WindowInstance } from '../../types/os';
import { TASKBAR_HEIGHT, saveWindowSize } from '../../utils/window';
import { AppManagerView } from '../app-manager/AppManagerView';
import { CodeEditorView } from '../code-editor/CodeEditorView';
import { FileManagerView } from '../file-manager/FileManagerView';
import { FirewallView } from '../firewall/FirewallView';
import { SettingsView } from '../settings/SettingsView';
import { SoftwareCenterView } from '../software-center/SoftwareCenterView';
import { SystemStatusView } from '../system-status/SystemStatusView';
import { StartMenu } from '../start-menu/StartMenu';
import { Taskbar } from '../taskbar/Taskbar';
import { TerminalView } from '../terminal/TerminalView';

function renderWindowBody(win: WindowInstance) {
  switch (win.appId) {
    case 'file-manager':
      return <FileManagerView initialPath={win.launchParams?.path} />;
    case 'code-editor':
      return <CodeEditorView initialFilePath={win.launchParams?.path} />;
    case 'terminal':
      return <TerminalView />;
    case 'settings':
      return <SettingsView />;
    case 'firewall':
      return <FirewallView />;
    case 'software-center':
      return <SoftwareCenterView />;
    case 'app-manager':
      return <AppManagerView />;
    case 'system-status':
      return <SystemStatusView />;
    default:
      return null;
  }
}

export function DesktopView() {
  const {
    windows,
    activeWindowId,
    theme,
    wallpaperId,
    toasts,
    setStartOpen,
    openApp,
    focusWindow,
    closeWindow,
    minimizeWindow,
    toggleMaximizeWindow,
    snapWindow,
    updateWindowRect,
    toggleTheme,
    dismissToast,
    notifyFsChanged,
  } = useOs();

  const [boundsEl, setBoundsEl] = useState<HTMLDivElement | null>(null);
  const [selectedDesktopApp, setSelectedDesktopApp] = useState<AppId | null>(null);
  const [desktopMenu, setDesktopMenu] = useState<{ open: boolean; x: number; y: number }>({
    open: false,
    x: 0,
    y: 0,
  });

  const wallpaper = useMemo(
    () => WALLPAPERS.find((w) => w.id === wallpaperId) || WALLPAPERS[0],
    [wallpaperId]
  );

  const handleDesktopContextMenu = (e: MouseEvent<HTMLDivElement>) => {
    if (e.target !== e.currentTarget) return;
    e.preventDefault();
    setStartOpen(false);
    setDesktopMenu({ open: true, x: e.clientX, y: e.clientY });
  };

  const desktopMenuItems: ContextMenuItem[] = [
    {
      id: 'open-fm',
      label: '打开文件管理器',
      icon: <FolderOpen className="w-3.5 h-3.5" />,
      onClick: () => openApp('file-manager'),
    },
    {
      id: 'open-software-center',
      label: '打开软件中心',
      icon: <Package className="w-3.5 h-3.5" />,
      onClick: () => openApp('software-center'),
    },
    {
      id: 'open-app-manager',
      label: '打开应用管理器',
      icon: <Layers3 className="w-3.5 h-3.5" />,
      onClick: () => openApp('app-manager'),
    },
    {
      id: 'refresh',
      label: '刷新',
      icon: <RefreshCw className="w-3.5 h-3.5" />,
      onClick: () => notifyFsChanged(),
    },
    {
      id: 'theme',
      label: theme === 'dark' ? '切换浅色主题' : '切换深色主题',
      icon: theme === 'dark' ? <Sun className="w-3.5 h-3.5" /> : <Moon className="w-3.5 h-3.5" />,
      dividerBefore: true,
      onClick: toggleTheme,
    },
    {
      id: 'personalize',
      label: '个性化',
      icon: <Palette className="w-3.5 h-3.5" />,
      onClick: () => openApp('settings'),
    },
  ];

  const isLightWallpaper = wallpaper.defaultTheme === 'light' && theme === 'light';

  return (
    <div
      className="relative w-full h-full overflow-hidden bg-slate-200 dark:bg-slate-950"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) {
          setSelectedDesktopApp(null);
          setStartOpen(false);
        }
      }}
      onContextMenu={handleDesktopContextMenu}
    >
      {/* Wallpaper Backdrop */}
      <img
        src={wallpaper.src}
        alt=""
        aria-hidden="true"
        referrerPolicy="no-referrer"
        className="pointer-events-none select-none fixed inset-0 w-full h-full object-cover"
      />

      {/* Subtle readability veil */}
      <div
        aria-hidden="true"
        className={`pointer-events-none fixed inset-0 transition-colors duration-200 ${
          theme === 'dark' ? 'bg-slate-950/20' : 'bg-white/5'
        }`}
      />

      <div
        ref={setBoundsEl}
        aria-hidden="true"
        className="pointer-events-none fixed inset-x-0 top-0"
        style={{ bottom: TASKBAR_HEIGHT }}
      />

      {/* Desktop Shortcut Grid */}
      <div
        className="relative z-10 inline-flex flex-col gap-3 p-4"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) {
            setSelectedDesktopApp(null);
            setStartOpen(false);
          }
        }}
      >
        {APP_LIST.map((app) => {
          const selected = selectedDesktopApp === app.id;
          return (
            <button
              key={app.id}
              type="button"
              onClick={(e) => {
                e.stopPropagation();
                setSelectedDesktopApp(app.id);
              }}
              onDoubleClick={(e) => {
                e.stopPropagation();
                openApp(app.id);
              }}
              className={`w-[86px] flex flex-col items-center gap-1.5 py-2.5 px-1.5 rounded-lg transition-colors duration-150 cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0067C0] ${
                selected
                  ? isLightWallpaper
                    ? 'bg-slate-900/12 ring-1 ring-slate-900/20'
                    : 'bg-white/20 ring-1 ring-white/30'
                  : isLightWallpaper
                    ? 'hover:bg-slate-900/8'
                    : 'hover:bg-white/12'
              }`}
            >
              <AppIcon appId={app.id} size="lg" />
              <span
                className={`text-xs font-medium leading-tight text-center ${
                  isLightWallpaper
                    ? 'text-slate-900 drop-shadow-[0_1px_1px_rgba(255,255,255,0.85)]'
                    : 'text-white drop-shadow-[0_1px_3px_rgba(0,0,0,0.8)]'
                }`}
              >
                {app.title}
              </span>
            </button>
          );
        })}
      </div>

      {/* Windows Stack */}
      {windows.map((win) => (
        <WindowFrame
          key={win.id}
          id={win.id}
          title={win.title}
          icon={<AppIcon appId={win.appId} size="xs" />}
          rect={win.rect}
          minWidth={win.minWidth}
          minHeight={win.minHeight}
          zIndex={win.zIndex}
          active={win.id === activeWindowId}
          minimized={win.minimized}
          snap={win.snap}
          bounds={boundsEl}
          onFocus={() => focusWindow(win.id)}
          onMoveResize={(next) => updateWindowRect(win.id, next)}
          onSizePersist={(size) => saveWindowSize(win.appId, size)}
          onMinimize={() => minimizeWindow(win.id)}
          onToggleMaximize={() => toggleMaximizeWindow(win.id)}
          onSnap={(snap) => snapWindow(win.id, snap)}
          onClose={() => closeWindow(win.id)}
        >
          {renderWindowBody(win)}
        </WindowFrame>
      ))}

      {/* Start Menu, Taskbar, Toasts, Context Menu */}
      <StartMenu />
      <Taskbar />
      <ToastStack items={toasts} onDismiss={dismissToast} />
      <ContextMenu
        open={desktopMenu.open}
        x={desktopMenu.x}
        y={desktopMenu.y}
        items={desktopMenuItems}
        onClose={() => setDesktopMenu((prev) => ({ ...prev, open: false }))}
      />
    </div>
  );
}
