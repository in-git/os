import { useEffect, useRef, type ReactNode } from 'react';

export interface ContextMenuItem {
  id: string;
  label: string;
  icon?: ReactNode;
  shortcut?: string;
  danger?: boolean;
  disabled?: boolean;
  dividerBefore?: boolean;
  onClick: () => void;
}

export interface ContextMenuProps {
  open: boolean;
  x: number;
  y: number;
  items: ContextMenuItem[];
  onClose: () => void;
}

export function ContextMenu({ open, x, y, items, onClose }: ContextMenuProps) {
  const ref = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const handleOutside = (e: MouseEvent) => {
      if (ref.current && !ref.current.contains(e.target as Node)) {
        onClose();
      }
    };
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    window.addEventListener('mousedown', handleOutside);
    window.addEventListener('keydown', handleKey);
    window.addEventListener('resize', onClose);
    return () => {
      window.removeEventListener('mousedown', handleOutside);
      window.removeEventListener('keydown', handleKey);
      window.removeEventListener('resize', onClose);
    };
  }, [open, onClose]);

  if (!open || items.length === 0) return null;

  const estW = 196;
  const estH = items.length * 32 + 12;
  const safeX = Math.max(8, Math.min(x, window.innerWidth - estW - 8));
  const safeY = Math.max(8, Math.min(y, window.innerHeight - estH - 54));

  return (
    <div
      ref={ref}
      role="menu"
      style={{ left: safeX, top: safeY }}
      className="fixed z-[9500] min-w-[188px] py-1.5 px-1 rounded-lg border border-slate-200/90 dark:border-slate-700/80 acrylic-panel shadow-xl animate-win-pop"
    >
      {items.map((item) => (
        <div key={item.id}>
          {item.dividerBefore && (
            <div className="my-1 mx-2 h-px bg-slate-200/90 dark:bg-slate-700/80" />
          )}
          <button
            type="button"
            role="menuitem"
            disabled={item.disabled}
            onClick={() => {
              onClose();
              item.onClick();
            }}
            className={`w-full flex items-center justify-between gap-4 px-2.5 h-7.5 rounded-md text-xs transition-colors duration-100 disabled:opacity-40 disabled:pointer-events-none cursor-pointer ${
              item.danger
                ? 'text-rose-600 dark:text-rose-400 hover:bg-rose-500/10'
                : 'text-slate-800 dark:text-slate-100 hover:bg-slate-200/75 dark:hover:bg-slate-700/70'
            }`}
          >
            <span className="inline-flex items-center gap-2 truncate">
              {item.icon && <span className="shrink-0 w-3.5 h-3.5 flex items-center justify-center">{item.icon}</span>}
              <span className="truncate">{item.label}</span>
            </span>
            {item.shortcut && (
              <span className="text-[11px] font-mono text-slate-400 dark:text-slate-500 shrink-0">
                {item.shortcut}
              </span>
            )}
          </button>
        </div>
      ))}
    </div>
  );
}
