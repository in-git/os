import { forwardRef, type InputHTMLAttributes, type ReactNode } from 'react';

export interface InputProps extends InputHTMLAttributes<HTMLInputElement> {
  label?: string;
  error?: string | null;
  leadingIcon?: ReactNode;
  trailing?: ReactNode;
}

export const Input = forwardRef<HTMLInputElement, InputProps>(function Input(
  { label, error, leadingIcon, trailing, className = '', id, ...rest },
  ref
) {
  const inputId = id || (label ? `input-${label}` : undefined);

  return (
    <div className="flex flex-col gap-1 w-full">
      {label && (
        <label
          htmlFor={inputId}
          className="text-xs font-medium text-slate-700 dark:text-slate-300"
        >
          {label}
          {rest.required && <span className="ml-0.5 text-rose-500">*</span>}
        </label>
      )}
      <div
        className={`flex items-center gap-2 h-8.5 px-2.5 rounded-md border bg-white/90 dark:bg-slate-900/75 transition-colors duration-150 focus-within:border-[#0067C0] dark:focus-within:border-[#4CC2FF] ${
          error
            ? 'border-rose-500 dark:border-rose-400'
            : 'border-slate-300/90 dark:border-slate-700'
        }`}
      >
        {leadingIcon && (
          <span className="text-slate-400 dark:text-slate-500 shrink-0 flex items-center">
            {leadingIcon}
          </span>
        )}
        <input
          ref={ref}
          id={inputId}
          className={`w-full bg-transparent text-xs text-slate-900 dark:text-slate-100 placeholder:text-slate-400 dark:placeholder:text-slate-500 focus:outline-none ${className}`}
          aria-invalid={Boolean(error)}
          {...rest}
        />
        {trailing}
      </div>
      {error && (
        <span role="alert" className="text-xs text-rose-600 dark:text-rose-400">
          {error}
        </span>
      )}
    </div>
  );
});
