import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react';
import type { ToastItem } from '../../types/os';

export interface ToastStackProps {
  items: ToastItem[];
  onDismiss: (id: string) => void;
}

export function ToastStack({ items, onDismiss }: ToastStackProps) {
  if (items.length === 0) return null;

  return (
    <div
      aria-live="polite"
      className="fixed bottom-14 right-4 z-[9800] flex flex-col gap-2 max-w-xs w-full pointer-events-none"
    >
      {items.map((item) => {
        const Icon =
          item.type === 'success'
            ? CheckCircle2
            : item.type === 'error'
              ? AlertCircle
              : Info;
        const iconColor =
          item.type === 'success'
            ? 'text-emerald-600 dark:text-emerald-400'
            : item.type === 'error'
              ? 'text-rose-600 dark:text-rose-400'
              : 'text-[#0067C0] dark:text-[#4CC2FF]';

        return (
          <div
            key={item.id}
            role="status"
            className="pointer-events-auto flex items-center gap-2.5 px-3 py-2.5 rounded-lg border border-slate-200/90 dark:border-slate-700/80 acrylic-panel shadow-lg animate-flyout-up"
          >
            <Icon className={`w-4 h-4 shrink-0 ${iconColor}`} />
            <span className="text-xs text-slate-800 dark:text-slate-100 flex-1 break-words">
              {item.message}
            </span>
            <button
              type="button"
              aria-label="关闭通知"
              onClick={() => onDismiss(item.id)}
              className="text-slate-400 hover:text-slate-700 dark:hover:text-slate-200 shrink-0 cursor-pointer"
            >
              <X className="w-3.5 h-3.5" />
            </button>
          </div>
        );
      })}
    </div>
  );
}
