import { useRef, useState, type PointerEvent as ReactPointerEvent, type ReactNode } from 'react';
import { Copy, Minus, Square, X, PanelLeft, PanelRight } from 'lucide-react';
import type { SnapState, WindowRect } from '../../types/os';
import { clampWindowRect } from '../../utils/window';

export interface WindowFrameProps {
  id: string;
  title: string;
  icon: ReactNode;
  rect: WindowRect;
  minWidth: number;
  minHeight: number;
  zIndex: number;
  active: boolean;
  minimized: boolean;
  snap: SnapState;
  onFocus: () => void;
  onMoveResize: (next: WindowRect) => void;
  onMinimize: () => void;
  onToggleMaximize: () => void;
  onSnap: (snap: Exclude<SnapState, 'none'>) => void;
  onClose: () => void;
  children: ReactNode;
}

type ResizeDir = 'n' | 's' | 'e' | 'w' | 'ne' | 'nw' | 'se' | 'sw';

export function WindowFrame({
  id,
  title,
  icon,
  rect,
  minWidth,
  minHeight,
  zIndex,
  active,
  minimized,
  snap,
  onFocus,
  onMoveResize,
  onMinimize,
  onToggleMaximize,
  onSnap,
  onClose,
  children,
}: WindowFrameProps) {
  const [snapFlyout, setSnapFlyout] = useState(false);
  const dragState = useRef<{
    mode: 'drag' | ResizeDir;
    startX: number;
    startY: number;
    origin: WindowRect;
  } | null>(null);

  if (minimized) return null;

  const isMaximized = snap === 'maximized';

  const startInteraction = (mode: 'drag' | ResizeDir) => (e: ReactPointerEvent) => {
    if (e.button !== 0) return;
    if (mode === 'drag' && isMaximized) return;
    e.stopPropagation();
    onFocus();
    dragState.current = {
      mode,
      startX: e.clientX,
      startY: e.clientY,
      origin: rect,
    };
    (e.currentTarget as HTMLElement).setPointerCapture(e.pointerId);
  };

  const handlePointerMove = (e: ReactPointerEvent) => {
    const ds = dragState.current;
    if (!ds) return;
    const dx = e.clientX - ds.startX;
    const dy = e.clientY - ds.startY;
    const vw = window.innerWidth;
    const vh = window.innerHeight;

    if (ds.mode === 'drag') {
      const next = clampWindowRect(
        {
          x: ds.origin.x + dx,
          y: ds.origin.y + dy,
          width: ds.origin.width,
          height: ds.origin.height,
        },
        vw,
        vh,
        minWidth,
        minHeight
      );
      onMoveResize(next);
      return;
    }

    let { x, y, width, height } = ds.origin;
    if (ds.mode.includes('e')) width = Math.max(minWidth, ds.origin.width + dx);
    if (ds.mode.includes('s')) height = Math.max(minHeight, ds.origin.height + dy);
    if (ds.mode.includes('w')) {
      const nextW = Math.max(minWidth, ds.origin.width - dx);
      x = ds.origin.x + (ds.origin.width - nextW);
      width = nextW;
    }
    if (ds.mode.includes('n')) {
      const nextH = Math.max(minHeight, ds.origin.height - dy);
      y = ds.origin.y + (ds.origin.height - nextH);
      height = nextH;
    }

    onMoveResize(clampWindowRect({ x, y, width, height }, vw, vh, minWidth, minHeight));
  };

  const endInteraction = (e: ReactPointerEvent) => {
    if (!dragState.current) return;
    dragState.current = null;
    try {
      (e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId);
    } catch {
      // ignore release if lost
    }
  };

  const resizeHandles: Array<{ dir: ResizeDir; className: string }> = isMaximized
    ? []
    : [
        { dir: 'n', className: 'top-0 left-2 right-2 h-1.5 cursor-ns-resize' },
        { dir: 's', className: 'bottom-0 left-2 right-2 h-1.5 cursor-ns-resize' },
        { dir: 'w', className: 'left-0 top-2 bottom-2 w-1.5 cursor-ew-resize' },
        { dir: 'e', className: 'right-0 top-2 bottom-2 w-1.5 cursor-ew-resize' },
        { dir: 'nw', className: 'top-0 left-0 w-3 h-3 cursor-nwse-resize' },
        { dir: 'ne', className: 'top-0 right-0 w-3 h-3 cursor-nesw-resize' },
        { dir: 'sw', className: 'bottom-0 left-0 w-3 h-3 cursor-nesw-resize' },
        { dir: 'se', className: 'bottom-0 right-0 w-3 h-3 cursor-nwse-resize' },
      ];

  return (
    <section
      data-testid={`window-${id}`}
      aria-label={title}
      onMouseDown={onFocus}
      style={{
        left: rect.x,
        top: rect.y,
        width: rect.width,
        height: rect.height,
        zIndex,
      }}
      className={`fixed flex flex-col overflow-hidden mica-surface border transition-shadow duration-150 animate-win-pop ${
        isMaximized ? 'rounded-none border-x-0 border-t-0' : 'rounded-xl'
      } ${
        active
          ? 'border-slate-300/90 dark:border-slate-600/80 shadow-[0_20px_50px_-12px_rgba(15,23,42,0.35)]'
          : 'border-slate-300/60 dark:border-slate-700/60 shadow-[0_10px_28px_-12px_rgba(15,23,42,0.22)] opacity-[0.985]'
      }`}
    >
      {/* Title Bar */}
      <div
        onPointerDown={startInteraction('drag')}
        onPointerMove={handlePointerMove}
        onPointerUp={endInteraction}
        onDoubleClick={onToggleMaximize}
        className="h-9 shrink-0 flex items-center justify-between pl-3 pr-0.5 select-none border-b border-slate-200/75 dark:border-slate-700/65 bg-white/45 dark:bg-slate-900/35 cursor-default"
      >
        <div className="flex items-center gap-2 min-w-0 pr-3">
          <span className="shrink-0 flex items-center text-slate-700 dark:text-slate-200">
            {icon}
          </span>
          <span className="text-xs font-medium text-slate-800 dark:text-slate-100 truncate">
            {title}
          </span>
        </div>

        <div
          className="flex items-center h-full shrink-0"
          onPointerDown={(e) => e.stopPropagation()}
        >
          <button
            type="button"
            aria-label={`最小化 ${title}`}
            onClick={onMinimize}
            className="w-11 h-full flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-200/75 dark:hover:bg-slate-700/70 transition-colors cursor-pointer"
          >
            <Minus className="w-3.5 h-3.5" />
          </button>

          <div
            className="relative h-full"
            onMouseEnter={() => setSnapFlyout(true)}
            onMouseLeave={() => setSnapFlyout(false)}
          >
            <button
              type="button"
              aria-label={isMaximized ? `还原 ${title}` : `最大化 ${title}`}
              onClick={onToggleMaximize}
              className="w-11 h-full flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-slate-200/75 dark:hover:bg-slate-700/70 transition-colors cursor-pointer"
            >
              {isMaximized ? <Copy className="w-3 h-3" /> : <Square className="w-3 h-3" />}
            </button>
            {snapFlyout && (
              <div className="absolute right-0 top-full pt-1 z-50">
                <div className="flex items-center gap-1 p-1 rounded-lg border border-slate-200 dark:border-slate-700 acrylic-panel shadow-lg">
                  <button
                    type="button"
                    aria-label="靠左分屏"
                    onClick={() => {
                      setSnapFlyout(false);
                      onSnap('left');
                    }}
                    className="w-8 h-7 rounded flex items-center justify-center text-slate-700 dark:text-slate-200 hover:bg-[#0067C0]/15 hover:text-[#0067C0] dark:hover:text-[#4CC2FF] cursor-pointer"
                  >
                    <PanelLeft className="w-4 h-4" />
                  </button>
                  <button
                    type="button"
                    aria-label="靠右分屏"
                    onClick={() => {
                      setSnapFlyout(false);
                      onSnap('right');
                    }}
                    className="w-8 h-7 rounded flex items-center justify-center text-slate-700 dark:text-slate-200 hover:bg-[#0067C0]/15 hover:text-[#0067C0] dark:hover:text-[#4CC2FF] cursor-pointer"
                  >
                    <PanelRight className="w-4 h-4" />
                  </button>
                </div>
              </div>
            )}
          </div>

          <button
            type="button"
            aria-label={`关闭 ${title}`}
            onClick={onClose}
            className={`w-11 h-full flex items-center justify-center text-slate-600 dark:text-slate-300 hover:bg-rose-600 hover:text-white transition-colors cursor-pointer ${
              isMaximized ? '' : 'rounded-tr-xl'
            }`}
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
      </div>

      {/* Content */}
      <div className="flex-1 min-h-0 overflow-hidden bg-white/75 dark:bg-[#191d24]/85">
        {children}
      </div>

      {/* Resize Handles */}
      {resizeHandles.map((h) => (
        <div
          key={h.dir}
          onPointerDown={startInteraction(h.dir)}
          onPointerMove={handlePointerMove}
          onPointerUp={endInteraction}
          className={`absolute ${h.className}`}
        />
      ))}
    </section>
  );
}
