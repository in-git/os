import type { ReactNode } from 'react';

export interface EmptyStateProps {
  icon: ReactNode;
  title: string;
  action?: ReactNode;
}

export function EmptyState({ icon, title, action }: EmptyStateProps) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 py-14 px-6 text-center select-none">
      <div className="w-11 h-11 rounded-xl bg-slate-200/70 dark:bg-slate-800/80 text-slate-500 dark:text-slate-400 flex items-center justify-center">
        {icon}
      </div>
      <p className="text-xs font-medium text-slate-600 dark:text-slate-400">{title}</p>
      {action}
    </div>
  );
}
