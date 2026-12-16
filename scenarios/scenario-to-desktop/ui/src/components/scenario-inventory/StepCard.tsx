import { ReactNode } from "react";
import { CheckCircle, Circle } from "lucide-react";
import { cn } from "../../lib/utils";

interface StepCardProps {
  step: number;
  title: string;
  description: string;
  complete?: boolean;
  disabled?: boolean;
  children: ReactNode;
}

export function StepCard({
  step,
  title,
  description,
  complete,
  disabled,
  children,
}: StepCardProps) {
  return (
    <div
      className={cn(
        "rounded-xl border p-4",
        complete
          ? "border-[color:var(--color-success-green-700)] bg-[color:var(--color-success-green-950)]/5"
          : "border-app-border bg-app-surface/30",
        disabled && "opacity-50",
      )}
    >
      <div className="flex items-start gap-3">
        <div className="flex h-8 w-8 items-center justify-center rounded-full border border-[color:var(--color-neutral-slate-600)] bg-app-surface text-sm font-semibold">
          {complete ? (
            <CheckCircle className="h-4 w-4 text-[color:var(--color-success-green-400)]" />
          ) : (
            <Circle className="h-4 w-4 text-[color:var(--color-neutral-slate-500)]" />
          )}
        </div>
        <div className="flex-1 space-y-1">
          <div className="flex items-center justify-between">
            <div>
              <p className="text-xs uppercase tracking-wide text-app-muted-foreground">
                Step {step}
              </p>
              <p className="font-semibold text-[color:var(--color-neutral-slate-100)]">{title}</p>
            </div>
          </div>
          <p className="text-xs text-app-muted-foreground">{description}</p>
          <div className="pt-3">{children}</div>
        </div>
      </div>
    </div>
  );
}
