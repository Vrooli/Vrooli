import { cn } from "../../lib/utils";

export interface ProgressProps extends React.HTMLAttributes<HTMLDivElement> {
  value?: number;
  max?: number;
}

export function Progress({
  className,
  value = 0,
  max = 100,
  ...props
}: ProgressProps) {
  const percentage = Math.min(100, Math.max(0, (value / max) * 100));

  return (
    <div
      className={cn(
        "relative h-2 w-full overflow-hidden rounded-full bg-[color:var(--color-contrast-light)]/10",
        className,
      )}
      {...props}
    >
      <div
        className="h-full bg-gradient-to-r from-[color:var(--color-primary-blue-500)] to-[color:var(--color-accent-indigo-500)] transition-all duration-300"
        style={{ width: `${String(percentage)}%` }}
      />
    </div>
  );
}
