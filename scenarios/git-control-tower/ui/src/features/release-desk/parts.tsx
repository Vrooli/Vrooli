// Small presentational parts shared by the Release Desk panes. Classes follow
// GCT's existing panels, file rows and status letters so the desk reads as the
// same app (see docs/mockups/release-desk-concept.html).
import type { ReactNode } from "react";
import { AlertTriangle, Ban, Check, ChevronDown, Clock, Loader2, PenLine } from "lucide-react";
import { statusLetter, changeLabel, type StepState } from "./model";

const STATUS_TONE: Record<"A" | "M" | "D", string> = {
  A: "text-emerald-300 border-emerald-500/40 bg-emerald-500/10",
  M: "text-amber-300 border-app-warning/40 bg-app-warning/10",
  D: "text-rose-300 border-rose-500/40 bg-rose-500/10",
};

export function StatusBadge({ change, size = "sm" }: { change: string; size?: "sm" | "md" }) {
  const letter = statusLetter(change);
  const box = size === "md" ? "h-6 w-6 text-xs" : "h-5 w-5 text-[10px]";
  return (
    <span className={`flex shrink-0 items-center justify-center rounded border font-bold ${STATUS_TONE[letter]} ${box}`} title={changeLabel(change)} aria-label={changeLabel(change)}>
      {letter}
    </span>
  );
}

export type ChipTone = "slate" | "sky" | "emerald" | "amber" | "rose" | "violet" | "cyan";
const CHIP_TONE: Record<ChipTone, string> = {
  slate: "border-app-border bg-app-surface-muted/80 text-slate-300",
  sky: "border-sky-500/40 bg-sky-500/10 text-sky-200",
  emerald: "border-emerald-500/40 bg-emerald-500/10 text-emerald-300",
  amber: "border-app-warning/40 bg-app-warning/10 text-amber-200",
  rose: "border-rose-500/40 bg-rose-500/10 text-rose-300",
  violet: "border-violet-500/40 bg-violet-500/10 text-violet-200",
  cyan: "border-cyan-700/60 bg-cyan-950/40 text-cyan-200",
};

export function Chip({ children, tone = "slate", title }: { children: ReactNode; tone?: ChipTone; title?: string }) {
  return <span title={title} className={`inline-flex shrink-0 items-center gap-1 rounded border px-1.5 py-0.5 text-[10px] font-medium ${CHIP_TONE[tone]}`}>{children}</span>;
}

export function Ref({ children }: { children: ReactNode }) {
  return <span className="rounded border border-app-border bg-app-surface-muted px-1.5 py-0.5 font-mono text-[11px] text-slate-300">{children}</span>;
}

export function Panel({ header, children, className = "", bodyClassName = "flex-1 min-h-0 overflow-auto scrollbar-thin scrollbar-thumb-slate-700", testId }: { header: ReactNode; children: ReactNode; className?: string; bodyClassName?: string; testId?: string }) {
  return (
    <section className={`flex h-full min-w-0 flex-col rounded-lg border border-slate-800 bg-app-surface/50 backdrop-blur ${className}`} data-testid={testId}>
      <div className="flex min-w-0 flex-row items-center justify-between gap-2 border-b border-slate-800 bg-app-surface/90 px-3 py-2">{header}</div>
      <div className={bodyClassName}>{children}</div>
    </section>
  );
}

export function PanelTitle({ icon, title, count, collapsed, onToggle }: { icon?: ReactNode; title: string; count?: number | string; collapsed?: boolean; onToggle?: () => void }) {
  return (
    <h3 className="flex min-w-0 flex-1 items-center gap-2 text-sm font-semibold tracking-tight text-slate-200">
      {onToggle && (
        <button type="button" onClick={onToggle} aria-label={collapsed ? `Expand ${title}` : `Collapse ${title}`} aria-expanded={!collapsed} className="grid h-7 w-7 place-items-center rounded text-app-muted-foreground hover:bg-app-surface-muted hover:text-slate-200">
          <ChevronDown className={`h-3 w-3 transition-transform ${collapsed ? "-rotate-90" : ""}`} />
        </button>
      )}
      {icon}
      <span className="truncate">{title}</span>
      {count !== undefined && <span className="shrink-0 rounded bg-app-surface-muted/80 px-1.5 py-0.5 font-mono text-[10px] tabular-nums text-app-muted-foreground">{count}</span>}
    </h3>
  );
}

export function SectionLabel({ children, right }: { children: ReactNode; right?: ReactNode }) {
  return (
    <div className="mb-2 flex items-center justify-between gap-2">
      <span className="text-[11px] font-semibold uppercase tracking-[0.09em] text-app-muted-foreground">{children}</span>
      {right && <span className="text-[11px] text-app-muted-foreground">{right}</span>}
    </div>
  );
}

export function Card({ children, className = "" }: { children: ReactNode; className?: string }) {
  return <div className={`rounded-lg border border-slate-800 bg-app-background/40 p-4 ${className}`}>{children}</div>;
}

/** Summary state of one area row: an icon with its meaning in the title. */
export function SummaryStateIcon({ state }: { state: string }) {
  switch (state) {
    case "summarized":
      return <span className="text-emerald-400" title="Summarized"><Check className="h-3.5 w-3.5" aria-label="Summarized" /></span>;
    case "manual":
      return <span className="text-sky-300" title="Your summary"><PenLine className="h-3.5 w-3.5" aria-label="Your summary" /></span>;
    case "running":
      return <span className="text-cyan-300" title="Summarizing"><Loader2 className="h-3.5 w-3.5 animate-spin" aria-label="Summarizing" /></span>;
    case "queued":
      return <span className="text-app-muted-foreground" title="Queued"><Clock className="h-3.5 w-3.5" aria-label="Queued" /></span>;
    case "failed":
      return <span className="text-rose-400" title="Summary failed"><AlertTriangle className="h-3.5 w-3.5" aria-label="Summary failed" /></span>;
    case "stale":
      return <span className="text-amber-400" title="Branch moved; summary is from an older version"><Clock className="h-3.5 w-3.5" aria-label="Summary out of date" /></span>;
    case "excluded":
      return <span className="text-app-muted-foreground" title="Excluded from the text"><Ban className="h-3.5 w-3.5" aria-label="Excluded" /></span>;
    default:
      return null;
  }
}

export function StepDot({ state, n }: { state: StepState; n: number }) {
  if (state === "done") return <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-emerald-500/15 text-emerald-400"><Check className="h-3 w-3" /></span>;
  if (state === "running") return <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full border border-cyan-500/60 text-cyan-300"><Loader2 className="h-3 w-3 animate-spin" /></span>;
  if (state === "failed") return <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full border border-rose-500/60 text-rose-300"><AlertTriangle className="h-3 w-3" /></span>;
  if (state === "active") return <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full border border-cyan-500/60 bg-cyan-950/50 text-[10px] font-bold text-cyan-200">{n}</span>;
  return <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full border border-app-border text-[10px] text-app-muted-foreground">{n}</span>;
}

export const buttonClass = {
  primary: "inline-flex items-center justify-center gap-1.5 rounded-md border border-cyan-500 bg-cyan-500 px-3 py-1.5 text-xs font-semibold text-slate-950 hover:bg-app-primary disabled:cursor-not-allowed disabled:border-slate-800 disabled:bg-app-surface disabled:text-slate-500",
  secondary: "inline-flex items-center justify-center gap-1.5 rounded-md border border-app-border bg-app-surface-muted px-3 py-1.5 text-xs text-slate-300 transition-colors hover:bg-slate-700 hover:text-slate-200 disabled:cursor-not-allowed disabled:opacity-50",
  ai: "inline-flex min-h-9 items-center justify-center gap-1.5 rounded-lg border border-cyan-800/70 bg-cyan-950/30 px-3 text-xs text-cyan-200 hover:bg-cyan-950/60 disabled:cursor-not-allowed disabled:opacity-50",
  ghost: "inline-flex items-center gap-1.5 rounded-md border border-transparent px-2 py-1.5 text-xs text-app-muted-foreground hover:bg-app-surface-muted hover:text-slate-200 disabled:cursor-not-allowed disabled:opacity-50",
  mode: "inline-flex items-center gap-1.5 rounded-md border border-sky-600/50 px-3 py-1.5 text-xs text-sky-200 hover:bg-sky-900/30",
  warn: "inline-flex items-center gap-1.5 rounded-md border border-amber-600/50 px-3 py-1.5 text-xs text-amber-200 hover:bg-amber-900/30 disabled:opacity-50",
};

export function ReadError({ message, label, retry, retrying }: { message: string; label: string; retry: () => void; retrying?: boolean }) {
  return (
    <div className="flex flex-wrap items-center gap-2 p-2 text-xs">
      <span role="alert" className="text-rose-300">{message}</span>
      <button type="button" className={buttonClass.secondary} onClick={retry} disabled={retrying}>{label}</button>
    </div>
  );
}
