/**
 * Badge component showing coverage status for a validation aspect.
 */

interface CoverageBadgeProps {
  label: string;
  active: boolean;
}

export function CoverageBadge({ label, active }: CoverageBadgeProps) {
  return (
    <div
      className={`rounded-md border px-2 py-1 text-[10px] ${active ? "border-[color:var(--color-primary-sky-800)]/70 bg-[color:var(--color-primary-sky-950)]/40 text-[color:var(--color-primary-sky-200)]" : "border-[color:var(--color-neutral-slate-800)]/70 bg-[color:var(--color-neutral-slate-950)]/60 text-app-muted-foreground"}`}
    >
      <div className="flex items-center justify-between gap-2">
        <span className="uppercase tracking-wide">{label}</span>
        <span className="text-[9px]">{active ? "On" : "Off"}</span>
      </div>
    </div>
  );
}
