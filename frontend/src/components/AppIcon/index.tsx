import { Activity, Code2, FolderOpen, Layers3, Package, Settings, ShieldCheck, Terminal } from 'lucide-react';
import type { AppId } from '../../types/os';

export interface AppIconProps {
  appId: AppId;
  size?: 'xs' | 'sm' | 'md' | 'lg';
  variant?: 'tile' | 'plain';
}

const TILE_BG: Record<AppId, string> = {
  'file-manager': 'bg-amber-500 text-white shadow-sm',
  'code-editor': 'bg-[#0067C0] text-white shadow-sm',
  terminal: 'bg-slate-800 text-emerald-400 shadow-sm dark:bg-slate-900 dark:ring-1 dark:ring-slate-700',
  settings: 'bg-slate-600 text-white shadow-sm dark:bg-slate-700',
  firewall: 'bg-emerald-600 text-white shadow-sm dark:bg-emerald-500',
  'software-center': 'bg-violet-600 text-white shadow-sm dark:bg-violet-500',
  'app-manager': 'bg-sky-600 text-white shadow-sm dark:bg-sky-500',
  'system-status': 'bg-teal-600 text-white shadow-sm dark:bg-teal-500',
};

const ICON_MAP: Record<AppId, typeof FolderOpen> = {
  'file-manager': FolderOpen,
  'code-editor': Code2,
  terminal: Terminal,
  settings: Settings,
  firewall: ShieldCheck,
  'software-center': Package,
  'app-manager': Layers3,
  'system-status': Activity,
};

const TILE_SIZE = {
  xs: 'w-4.5 h-4.5 rounded',
  sm: 'w-6 h-6 rounded-md',
  md: 'w-8 h-8 rounded-lg',
  lg: 'w-11 h-11 rounded-xl',
};

const ICON_SIZE = {
  xs: 'w-3 h-3',
  sm: 'w-3.5 h-3.5',
  md: 'w-4.5 h-4.5',
  lg: 'w-6 h-6',
};

export function AppIcon({ appId, size = 'md', variant = 'tile' }: AppIconProps) {
  const Icon = ICON_MAP[appId];
  if (variant === 'plain') {
    return <Icon className={ICON_SIZE[size]} strokeWidth={1.8} />;
  }
  return (
    <span
      className={`inline-flex items-center justify-center shrink-0 ${TILE_SIZE[size]} ${TILE_BG[appId]}`}
    >
      <Icon className={ICON_SIZE[size]} strokeWidth={1.9} />
    </span>
  );
}
