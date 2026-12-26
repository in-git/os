import { useEffect, type ReactNode } from 'react';
import { X } from 'lucide-react';
import { IconButton } from '../IconButton';

export interface ModalProps {
  open: boolean;
  title: string;
  widthClass?: string;
  panelClassName?: string;
  bodyClassName?: string;
  solid?: boolean;
  onClose: () => void;
  footer?: ReactNode;
  children: ReactNode;
}

export function Modal({
  open,
  title,
  widthClass = 'max-w-md',
  panelClassName = '',
  bodyClassName = '',
  onClose,
  footer,
  children,
}: ModalProps) {
  useEffect(() => {
    if (!open) return;
    const handleKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', handleKey);
    return () => window.removeEventListener('keydown', handleKey);
  }, [open, onClose]);

  if (!open) return null;

  return (
    <div
      className="fixed inset-0 z-[9000] flex items-center justify-center bg-slate-950/35 backdrop-blur-[2px] p-4"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={title}
        className={`${panelClassName || `w-full ${widthClass}`} rounded-xl border border-slate-200/90 dark:border-slate-700/80 mica-surface shadow-2xl overflow-hidden animate-win-pop`}
      >
        <div className="shrink-0 flex items-center justify-between px-4 py-3 border-b border-slate-200/80 dark:border-slate-700/70">
          <h2 className="text-sm font-semibold text-slate-900 dark:text-slate-100 truncate">
            {title}
          </h2>
          <IconButton label="关闭" size="sm" onClick={onClose}>
            <X className="w-4 h-4" />
          </IconButton>
        </div>
        <div className={`p-4 text-xs text-slate-700 dark:text-slate-200 ${bodyClassName}`}>{children}</div>
        {footer && (
          <div className="shrink-0 flex items-center justify-end gap-2 px-4 py-3 border-t border-slate-200/80 dark:border-slate-700/70 bg-slate-50/60 dark:bg-slate-900/40">
            {footer}
          </div>
        )}
      </div>
    </div>
  );
}
