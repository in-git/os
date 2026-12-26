import { useState, type ReactNode } from 'react';
import { Rnd, type DraggableData, type RndDragEvent, type RndResizeCallback } from 'react-rnd';
import { Copy, Minus, Square, X, PanelLeft, PanelRight } from 'lucide-react';
import type { SnapState, WindowRect } from '../../types/os';
import type { WindowSize } from '../../utils/window';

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
  bounds?: HTMLElement | null;
  onFocus: () => void;
  onMoveResize: (next: WindowRect) => void;
  onSizePersist?: (size: WindowSize) => void;
  onMinimize: () => void;
  onToggleMaximize: () => void;
  onSnap: (snap: Exclude<SnapState, 'none'>) => void;
  onClose: () => void;
  children: ReactNode;
}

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
  bounds,
  onFocus,
  onMoveResize,
  onSizePersist,
  onMinimize,
  onToggleMaximize,
  onSnap,
  onClose,
  children,
}: WindowFrameProps) {
  const [snapFlyout, setSnapFlyout] = useState(false);

  if (minimized) return null;

  const isMaximized = snap === 'maximized';

  const handleDrag = (_e: RndDragEvent, data: DraggableData) => {
    onMoveResize({ x: data.x, y: data.y, width: rect.width, height: rect.height });
  };

  const handleResize: RndResizeCallback = (_e, _dir, elementRef, _delta, position) => {
    onMoveResize({
      x: position.x,
      y: position.y,
      width: elementRef.offsetWidth,
      height: elementRef.offsetHeight,
    });
  };

  const handleResizeStop: RndResizeCallback = (_e, _dir, elementRef, _delta, position) => {
    const size = { width: elementRef.offsetWidth, height: elementRef.offsetHeight };
    onMoveResize({ x: position.x, y: position.y, ...size });
    onSizePersist?.(size);
  };

  return (
    <Rnd
      data-testid={`window-${id}`}
      aria-label={title}
      size={{ width: rect.width, height: rect.height }}
      position={{ x: rect.x, y: rect.y }}
      minWidth={minWidth}
      minHeight={minHeight}
      bounds={bounds ?? undefined}
      dragHandleClassName="window-drag-handle"
      cancel=".window-no-drag"
      disableDragging={isMaximized}
      enableResizing={isMaximized ? false : undefined}
      onMouseDown={onFocus}
      onDrag={handleDrag}
      onResize={handleResize}
      onResizeStop={handleResizeStop}
      style={{ zIndex }}
      className={`flex flex-col overflow-hidden mica-surface border transition-shadow duration-150 ${
        isMaximized ? 'rounded-none border-x-0 border-t-0' : 'rounded-xl'
      } ${
        active
          ? 'border-slate-300/90 dark:border-slate-600/80 shadow-[0_20px_50px_-12px_rgba(15,23,42,0.35)]'
          : 'border-slate-300/60 dark:border-slate-700/60 shadow-[0_10px_28px_-12px_rgba(15,23,42,0.22)] opacity-[0.985]'
      }`}
    >
      {/* Title Bar */}
      <div
        onDoubleClick={onToggleMaximize}
        className="window-drag-handle h-9 shrink-0 flex items-center justify-between pl-3 pr-0.5 select-none border-b border-slate-200/75 dark:border-slate-700/65 bg-white/45 dark:bg-slate-900/35 cursor-default"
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
          className="window-no-drag flex items-center h-full shrink-0"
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
      <div className="flex-1 h-full min-h-0 overflow-hidden bg-white/75 dark:bg-[#191d24]/85">
        {children}
      </div>
    </Rnd>
  );
}
