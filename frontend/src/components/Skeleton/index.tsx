export interface SkeletonProps {
  rows?: number;
  className?: string;
}

export function Skeleton({ rows = 6, className = '' }: SkeletonProps) {
  return (
    <div className={`flex flex-col gap-2 p-3 ${className}`} aria-hidden="true">
      {Array.from({ length: rows }).map((_, i) => (
        <div
          key={i}
          className="h-8 rounded-md bg-slate-200/70 dark:bg-slate-800/70 animate-pulse"
        />
      ))}
    </div>
  );
}
