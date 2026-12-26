export type AppId = 'file-manager' | 'code-editor' | 'terminal' | 'settings' | 'firewall' | 'software-center' | 'app-manager' | 'system-status';

export type ThemeMode = 'light' | 'dark';

export type SnapState = 'none' | 'maximized' | 'left' | 'right';

export interface WindowRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

export interface WindowInstance {
  id: string;
  appId: AppId;
  title: string;
  rect: WindowRect;
  restoreRect?: WindowRect;
  minWidth: number;
  minHeight: number;
  zIndex: number;
  minimized: boolean;
  snap: SnapState;
  launchParams?: Record<string, string>;
}

export interface AppDefinition {
  id: AppId;
  title: string;
  defaultWidth: number;
  defaultHeight: number;
  minWidth: number;
  minHeight: number;
  singleton?: boolean;
}

export interface WallpaperOption {
  id: string;
  name: string;
  src: string;
  defaultTheme: ThemeMode;
}

export interface ToastItem {
  id: string;
  type: 'success' | 'error' | 'info';
  message: string;
}

export interface ClipboardState {
  mode: 'copy' | 'cut';
  paths: string[];
}

export interface RecentFileItem {
  path: string;
  name: string;
  openedAt: string;
}
