import type { AppDefinition, AppId, SnapState, WindowRect } from '../types/os';

export const TASKBAR_HEIGHT = 48;
const WINDOW_SIZES_KEY = 'os.window.sizes';

export interface WindowSize {
  width: number;
  height: number;
}

export type WindowSizeMap = Partial<Record<AppId, WindowSize>>;

export function readWindowSizes(): WindowSizeMap {
  try {
    const raw = localStorage.getItem(WINDOW_SIZES_KEY);
    if (!raw) return {};
    const parsed: unknown = JSON.parse(raw);
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {};
    const result: WindowSizeMap = {};
    for (const [key, value] of Object.entries(parsed as Record<string, unknown>)) {
      if (!value || typeof value !== 'object') continue;
      const { width, height } = value as Record<string, unknown>;
      if (
        typeof width === 'number' && Number.isFinite(width) && width > 0 &&
        typeof height === 'number' && Number.isFinite(height) && height > 0
      ) {
        result[key as AppId] = { width, height };
      }
    }
    return result;
  } catch {
    return {};
  }
}

export function saveWindowSize(appId: AppId, size: WindowSize): void {
  try {
    const sizes = readWindowSizes();
    sizes[appId] = { width: Math.round(size.width), height: Math.round(size.height) };
    localStorage.setItem(WINDOW_SIZES_KEY, JSON.stringify(sizes));
  } catch {
    // ignore
  }
}

export function getStoredWindowSize(
  appId: AppId,
  def: Pick<AppDefinition, 'defaultWidth' | 'defaultHeight' | 'minWidth' | 'minHeight'>,
  viewportW: number,
  viewportH: number
): WindowSize {
  const saved = readWindowSizes()[appId];
  const width = saved?.width ?? def.defaultWidth;
  const height = saved?.height ?? def.defaultHeight;
  const clamped = clampWindowRect(
    { x: 0, y: 0, width, height },
    viewportW,
    viewportH,
    def.minWidth,
    def.minHeight
  );
  return { width: clamped.width, height: clamped.height };
}

export function clampWindowRect(
  rect: WindowRect,
  viewportW: number,
  viewportH: number,
  minW: number,
  minH: number
): WindowRect {
  const maxUsableH = Math.max(240, viewportH - TASKBAR_HEIGHT);
  const width = Math.max(Math.min(minW, viewportW), Math.min(rect.width, viewportW));
  const height = Math.max(Math.min(minH, maxUsableH), Math.min(rect.height, maxUsableH));
  const x = Math.max(0, Math.min(rect.x, Math.max(0, viewportW - width)));
  const y = Math.max(0, Math.min(rect.y, Math.max(0, maxUsableH - height)));
  return { x, y, width, height };
}

export function getSnapRect(
  snap: Exclude<SnapState, 'none'>,
  viewportW: number,
  viewportH: number
): WindowRect {
  const usableH = Math.max(240, viewportH - TASKBAR_HEIGHT);
  if (snap === 'maximized') {
    return { x: 0, y: 0, width: viewportW, height: usableH };
  }
  const halfW = Math.floor(viewportW / 2);
  if (snap === 'left') {
    return { x: 0, y: 0, width: halfW, height: usableH };
  }
  return { x: halfW, y: 0, width: viewportW - halfW, height: usableH };
}

export function computeCascadePosition(
  existingCount: number,
  width: number,
  height: number,
  viewportW: number,
  viewportH: number
): WindowRect {
  const usableH = Math.max(300, viewportH - TASKBAR_HEIGHT);
  const safeW = Math.min(width, Math.max(320, viewportW - 24));
  const safeH = Math.min(height, Math.max(260, usableH - 24));
  const baseX = Math.max(16, Math.round((viewportW - safeW) / 2));
  const baseY = Math.max(16, Math.round((usableH - safeH) / 2));
  const offset = (existingCount % 6) * 28;
  return clampWindowRect(
    { x: baseX + offset - 28, y: baseY + offset - 20, width: safeW, height: safeH },
    viewportW,
    viewportH,
    320,
    240
  );
}
