import type { AppDefinition, AppId, WallpaperOption } from '../types/os';

export const APP_REGISTRY: Record<AppId, AppDefinition> = {
  'file-manager': {
    id: 'file-manager',
    title: '文件管理器',
    defaultWidth: 1020,
    defaultHeight: 650,
    minWidth: 640,
    minHeight: 420,
  },
  'code-editor': {
    id: 'code-editor',
    title: '代码编辑器',
    defaultWidth: 1120,
    defaultHeight: 700,
    minWidth: 680,
    minHeight: 440,
    singleton: true,
  },
  terminal: {
    id: 'terminal',
    title: '终端',
    defaultWidth: 820,
    defaultHeight: 520,
    minWidth: 520,
    minHeight: 320,
  },
  settings: {
    id: 'settings',
    title: '系统设置',
    defaultWidth: 860,
    defaultHeight: 580,
    minWidth: 600,
    minHeight: 420,
    singleton: true,
  },
  firewall: {
    id: 'firewall',
    title: '防火墙',
    defaultWidth: 980,
    defaultHeight: 640,
    minWidth: 720,
    minHeight: 460,
    singleton: true,
  },
  'software-center': {
    id: 'software-center',
    title: '软件中心',
    defaultWidth: 1080,
    defaultHeight: 680,
    minWidth: 760,
    minHeight: 480,
    singleton: true,
  },
  'app-manager': {
    id: 'app-manager',
    title: '应用管理器',
    defaultWidth: 1100,
    defaultHeight: 680,
    minWidth: 760,
    minHeight: 480,
    singleton: true,
  },
  'system-status': {
    id: 'system-status',
    title: '系统状态',
    defaultWidth: 1020,
    defaultHeight: 660,
    minWidth: 720,
    minHeight: 480,
    singleton: true,
  },
};

export const APP_LIST: AppDefinition[] = [
  APP_REGISTRY['file-manager'],
  APP_REGISTRY['code-editor'],
  APP_REGISTRY.terminal,
  APP_REGISTRY['software-center'],
  APP_REGISTRY['app-manager'],
  APP_REGISTRY.firewall,
  APP_REGISTRY['system-status'],
  APP_REGISTRY.settings,
];

export const WALLPAPERS: WallpaperOption[] = [
  {
    id: 'bloom-light',
    name: '浅蓝绽放',
    src: '/src/assets/images/win11_bloom_light_1798316949643.jpg',
    defaultTheme: 'light',
  },
  {
    id: 'bloom-dark',
    name: '深邃琉璃',
    src: '/src/assets/images/win11_bloom_dark_1798316950442.jpg',
    defaultTheme: 'dark',
  },
  {
    id: 'alpine-dusk',
    name: '暮色雪岭',
    src: '/src/assets/images/linux_alpine_dusk_1798316950076.jpg',
    defaultTheme: 'dark',
  },
];

export const LINUX_QUICK_PLACES = [
  { label: '主目录', path: '/home/dev' },
  { label: '项目', path: '/home/dev/projects' },
  { label: '脚本', path: '/home/dev/scripts' },
  { label: '文档', path: '/home/dev/documents' },
];

export const LINUX_SYSTEM_PLACES = [
  { label: '根目录', path: '/' },
  { label: '配置', path: '/etc' },
  { label: '日志', path: '/var/log' },
  { label: '应用', path: '/opt' },
  { label: '临时', path: '/tmp' },
];
