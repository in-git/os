import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useRef,
  useState,
  type ReactNode,
} from 'react';
import { systemApi } from '../api';
import { logout as logoutRequest } from './auth';
import { APP_REGISTRY, WALLPAPERS } from '../config/osConfig';
import type { Account } from './auth';
import type {
  AppId,
  ClipboardState,
  RecentFileItem,
  SnapState,
  ThemeMode,
  ToastItem,
  WindowInstance,
  WindowRect,
} from '../types/os';
import { getBaseName } from '../utils/path';
import { computeCascadePosition, getSnapRect, getStoredWindowSize } from '../utils/window';

const THEME_KEY = 'os.theme';
const WALLPAPER_KEY = 'os.wallpaper';
const RECENT_KEY = 'os.recent.files';

interface OsContextValue {
  account: Account | null;
  windows: WindowInstance[];
  activeWindowId: string | null;
  theme: ThemeMode;
  wallpaperId: string;
  startOpen: boolean;
  toasts: ToastItem[];
  clipboard: ClipboardState | null;
  recentFiles: RecentFileItem[];
  connected: boolean;
  openFileRequest: { path: string; nonce: number } | null;
  fsRevision: number;
  setTheme: (next: ThemeMode) => void;
  toggleTheme: () => void;
  setWallpaperId: (id: string) => void;
  setStartOpen: (open: boolean) => void;
  toggleStart: () => void;
  openApp: (appId: AppId, launchParams?: Record<string, string>) => void;
  openFileInEditor: (filePath: string) => void;
  focusWindow: (id: string) => void;
  closeWindow: (id: string) => void;
  minimizeWindow: (id: string) => void;
  toggleMaximizeWindow: (id: string) => void;
  snapWindow: (id: string, snap: Exclude<SnapState, 'none'>) => void;
  updateWindowRect: (id: string, rect: WindowRect) => void;
  toggleTaskbarApp: (appId: AppId) => void;
  minimizeAll: () => void;
  setClipboard: (clip: ClipboardState | null) => void;
  notifyFsChanged: () => void;
  pushToast: (type: ToastItem['type'], message: string) => void;
  dismissToast: (id: string) => void;
  checkConnection: () => Promise<boolean>;
  logout: () => Promise<void>;
}

const OsContext = createContext<OsContextValue | null>(null);

function readInitialTheme(): ThemeMode {
  try {
    const saved = localStorage.getItem(THEME_KEY);
    if (saved === 'dark' || saved === 'light') return saved;
  } catch {
    // ignore
  }
  return 'light';
}

function readInitialWallpaper(): string {
  try {
    const saved = localStorage.getItem(WALLPAPER_KEY);
    if (saved && WALLPAPERS.some((w) => w.id === saved)) return saved;
  } catch {
    // ignore
  }
  return WALLPAPERS[0].id;
}

function readRecentFiles(): RecentFileItem[] {
  try {
    const raw = localStorage.getItem(RECENT_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw) as RecentFileItem[];
    return Array.isArray(parsed) ? parsed.slice(0, 8) : [];
  } catch {
    return [];
  }
}

export function OsProvider({
  account,
  onUnauthenticated,
  children,
}: {
  account: Account | null;
  onUnauthenticated: () => void;
  children: ReactNode;
}) {
  const [theme, setThemeState] = useState<ThemeMode>(readInitialTheme);
  const [wallpaperId, setWallpaperState] = useState<string>(readInitialWallpaper);
  const [windows, setWindows] = useState<WindowInstance[]>([]);
  const [startOpen, setStartOpen] = useState(false);
  const [toasts, setToasts] = useState<ToastItem[]>([]);
  const [clipboard, setClipboard] = useState<ClipboardState | null>(null);
  const [recentFiles, setRecentFiles] = useState<RecentFileItem[]>(readRecentFiles);
  const [connected, setConnected] = useState(true);
  const [openFileRequest, setOpenFileRequest] = useState<{ path: string; nonce: number } | null>(null);
  const [fsRevision, setFsRevision] = useState(0);

  const zCounter = useRef(100);
  const winSeq = useRef(1);
  const toastSeq = useRef(1);
  const nonceSeq = useRef(1);

  useEffect(() => {
    const root = document.documentElement;
    if (theme === 'dark') {
      root.classList.add('dark');
    } else {
      root.classList.remove('dark');
    }
    try {
      localStorage.setItem(THEME_KEY, theme);
    } catch {
      // ignore
    }
  }, [theme]);

  const setTheme = useCallback((next: ThemeMode) => {
    setThemeState(next);
    setWallpaperState((prev) => {
      if (next === 'dark' && prev === 'bloom-light') {
        try {
          localStorage.setItem(WALLPAPER_KEY, 'bloom-dark');
        } catch {
          // ignore
        }
        return 'bloom-dark';
      }
      if (next === 'light' && prev === 'bloom-dark') {
        try {
          localStorage.setItem(WALLPAPER_KEY, 'bloom-light');
        } catch {
          // ignore
        }
        return 'bloom-light';
      }
      return prev;
    });
  }, []);

  const toggleTheme = useCallback(() => {
    setTheme(theme === 'light' ? 'dark' : 'light');
  }, [theme, setTheme]);

  const setWallpaperId = useCallback((id: string) => {
    setWallpaperState(id);
    try {
      localStorage.setItem(WALLPAPER_KEY, id);
    } catch {
      // ignore
    }
  }, []);

  const dismissToast = useCallback((id: string) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  }, []);

  const pushToast = useCallback((type: ToastItem['type'], message: string) => {
    const id = `toast-${toastSeq.current++}`;
    setToasts((prev) => [...prev.slice(-3), { id, type, message }]);
    window.setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 3200);
  }, []);

  const checkConnection = useCallback(async () => {
    try {
      await systemApi.ping();
      setConnected(true);
      return true;
    } catch {
      setConnected(false);
      return false;
    }
  }, []);

  useEffect(() => {
    void checkConnection();
  }, [checkConnection]);

  const notifyFsChanged = useCallback(() => {
    setFsRevision((n) => n + 1);
  }, []);

  const logout = useCallback(async () => {
    await logoutRequest();
    onUnauthenticated();
  }, [onUnauthenticated]);

  const recordRecentFile = useCallback((filePath: string) => {
    setRecentFiles((prev) => {
      const next = [
        { path: filePath, name: getBaseName(filePath), openedAt: new Date().toISOString() },
        ...prev.filter((item) => item.path !== filePath),
      ].slice(0, 8);
      try {
        localStorage.setItem(RECENT_KEY, JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  const activeWindowId = useMemo(() => {
    const visible = windows.filter((w) => !w.minimized);
    if (visible.length === 0) return null;
    return visible.reduce((top, cur) => (cur.zIndex > top.zIndex ? cur : top)).id;
  }, [windows]);

  const focusWindow = useCallback((id: string) => {
    zCounter.current += 1;
    const nextZ = zCounter.current;
    setWindows((prev) =>
      prev.map((w) => (w.id === id ? { ...w, zIndex: nextZ, minimized: false } : w))
    );
    setStartOpen(false);
  }, []);

  const openApp = useCallback((appId: AppId, launchParams?: Record<string, string>) => {
    setStartOpen(false);
    const def = APP_REGISTRY[appId];
    zCounter.current += 1;
    const nextZ = zCounter.current;

    setWindows((prev) => {
      if (def.singleton) {
        const existing = prev.find((w) => w.appId === appId);
        if (existing) {
          return prev.map((w) =>
            w.id === existing.id
              ? { ...w, zIndex: nextZ, minimized: false, launchParams: launchParams ?? w.launchParams }
              : w
          );
        }
      }
      const savedSize = getStoredWindowSize(
        appId,
        def,
        window.innerWidth,
        window.innerHeight
      );
      const rect = computeCascadePosition(
        prev.length,
        savedSize.width,
        savedSize.height,
        window.innerWidth,
        window.innerHeight
      );
      const instance: WindowInstance = {
        id: `${appId}-${winSeq.current++}`,
        appId,
        title: def.title,
        rect,
        minWidth: def.minWidth,
        minHeight: def.minHeight,
        zIndex: nextZ,
        minimized: false,
        snap: 'none',
        launchParams,
      };
      return [...prev, instance];
    });
  }, []);

  const openFileInEditor = useCallback(
    (filePath: string) => {
      recordRecentFile(filePath);
      setOpenFileRequest({ path: filePath, nonce: nonceSeq.current++ });
      openApp('code-editor', { path: filePath });
    },
    [openApp, recordRecentFile]
  );

  const closeWindow = useCallback((id: string) => {
    setWindows((prev) => prev.filter((w) => w.id !== id));
  }, []);

  const minimizeWindow = useCallback((id: string) => {
    setWindows((prev) => prev.map((w) => (w.id === id ? { ...w, minimized: true } : w)));
  }, []);

  const toggleMaximizeWindow = useCallback((id: string) => {
    zCounter.current += 1;
    const nextZ = zCounter.current;
    setWindows((prev) =>
      prev.map((w) => {
        if (w.id !== id) return w;
        if (w.snap === 'maximized') {
          return {
            ...w,
            snap: 'none',
            zIndex: nextZ,
            rect:
              w.restoreRect ??
              computeCascadePosition(0, w.minWidth + 240, w.minHeight + 180, window.innerWidth, window.innerHeight),
          };
        }
        return {
          ...w,
          snap: 'maximized',
          zIndex: nextZ,
          restoreRect: w.snap === 'none' ? w.rect : w.restoreRect,
          rect: getSnapRect('maximized', window.innerWidth, window.innerHeight),
        };
      })
    );
  }, []);

  const snapWindow = useCallback((id: string, snap: Exclude<SnapState, 'none'>) => {
    zCounter.current += 1;
    const nextZ = zCounter.current;
    setWindows((prev) =>
      prev.map((w) => {
        if (w.id !== id) return w;
        return {
          ...w,
          snap,
          minimized: false,
          zIndex: nextZ,
          restoreRect: w.snap === 'none' ? w.rect : w.restoreRect,
          rect: getSnapRect(snap, window.innerWidth, window.innerHeight),
        };
      })
    );
  }, []);

  const updateWindowRect = useCallback((id: string, rect: WindowRect) => {
    setWindows((prev) => prev.map((w) => (w.id === id ? { ...w, rect, snap: 'none' } : w)));
  }, []);

  const toggleTaskbarApp = useCallback(
    (appId: AppId) => {
      const matching = windows.filter((w) => w.appId === appId);
      if (matching.length === 0) {
        openApp(appId);
        return;
      }
      const top = matching.reduce((a, b) => (b.zIndex > a.zIndex ? b : a));
      if (!top.minimized && top.id === activeWindowId) {
        minimizeWindow(top.id);
      } else {
        focusWindow(top.id);
      }
    },
    [windows, activeWindowId, openApp, minimizeWindow, focusWindow]
  );

  const minimizeAll = useCallback(() => {
    setStartOpen(false);
    setWindows((prev) => prev.map((w) => ({ ...w, minimized: true })));
  }, []);

  const toggleStart = useCallback(() => {
    setStartOpen((prev) => !prev);
  }, []);

  // Re-clamp windows on viewport resize
  useEffect(() => {
    const handleResize = () => {
      setWindows((prev) =>
        prev.map((w) => {
          if (w.snap !== 'none') {
            return { ...w, rect: getSnapRect(w.snap, window.innerWidth, window.innerHeight) };
          }
          return w;
        })
      );
    };
    window.addEventListener('resize', handleResize);
    return () => window.removeEventListener('resize', handleResize);
  }, []);

  const value = useMemo<OsContextValue>(
    () => ({
      account,
      windows,
      activeWindowId,
      theme,
      wallpaperId,
      startOpen,
      toasts,
      clipboard,
      recentFiles,
      connected,
      openFileRequest,
      fsRevision,
      setTheme,
      toggleTheme,
      setWallpaperId,
      setStartOpen,
      toggleStart,
      openApp,
      openFileInEditor,
      focusWindow,
      closeWindow,
      minimizeWindow,
      toggleMaximizeWindow,
      snapWindow,
      updateWindowRect,
      toggleTaskbarApp,
      minimizeAll,
      setClipboard,
      notifyFsChanged,
      pushToast,
      dismissToast,
      checkConnection,
      logout,
    }),
    [
      account,
      windows,
      activeWindowId,
      theme,
      wallpaperId,
      startOpen,
      toasts,
      clipboard,
      recentFiles,
      connected,
      openFileRequest,
      fsRevision,
      setTheme,
      toggleTheme,
      setWallpaperId,
      toggleStart,
      openApp,
      openFileInEditor,
      focusWindow,
      closeWindow,
      minimizeWindow,
      toggleMaximizeWindow,
      snapWindow,
      updateWindowRect,
      toggleTaskbarApp,
      minimizeAll,
      notifyFsChanged,
      pushToast,
      dismissToast,
      checkConnection,
      logout,
    ]
  );

  return <OsContext.Provider value={value}>{children}</OsContext.Provider>;
}

export function useOs(): OsContextValue {
  const ctx = useContext(OsContext);
  if (!ctx) throw new Error('useOs must be used within OsProvider');
  return ctx;
}
