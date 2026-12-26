import type { ButtonHTMLAttributes, ReactNode } from 'react';

export interface IconButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  label: string;
  active?: boolean;
  size?: 'sm' | 'md' | 'lg';
  tone?: 'default' | 'danger';
  children: ReactNode;
}

const SIZE_MAP = {
  sm: 'w-7 h-7 rounded-md',
  md: 'w-8 h-8 rounded-md',
  lg: 'w-10 h-10 rounded-lg',
};

export function IconButton({
  label,
  active = false,
  size = 'md',
  tone = 'default',
  className = '',
  type = 'button',
  children,
  ...rest
}: IconButtonProps) {
  const toneClass =
    tone === 'danger'
      ? 'hover:bg-rose-600 hover:text-white text-slate-600 dark:text-slate-300'
      : active
        ? 'bg-slate-200/85 text-slate-900 dark:bg-slate-700/80 dark:text-white'
        : 'text-slate-700 hover:bg-slate-200/70 dark:text-slate-200 dark:hover:bg-slate-700/60';

  return (
    <button
      type={type}
      aria-label={label}
      title={label}
      className={`inline-flex items-center justify-center shrink-0 transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-[#0067C0] dark:focus-visible:ring-[#4CC2FF] disabled:opacity-40 disabled:pointer-events-none cursor-pointer ${SIZE_MAP[size]} ${toneClass} ${className}`}
      {...rest}
    >
      {children}
    </button>
  );
}
