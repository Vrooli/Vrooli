import { Info } from "lucide-react";
import { useId, useCallback, useEffect, useRef, type FocusEvent, type KeyboardEvent, type ReactNode } from "react";
import { WorkspaceHeader } from "@vrooli/react-component-library/WorkspaceHeader/1";
import { useTranslation } from "react-i18next";
import { isWorkspaceNavigationKey, workspaceSurfacePresentationAttributes, type WorkspacePaneState, type WorkspaceSurfaceOwner } from "./workspaceSurfaceContract";

const paneStateTone: Record<WorkspacePaneState, string> = {
  loading: "bg-wc-warning motion-safe:animate-pulse",
  ready: "bg-wc-success",
  observe: "bg-wc-accent",
  controlling: "bg-wc-success",
  "permission-blocked": "bg-wc-warning",
  choosing: "bg-wc-accent",
  offline: "bg-wc-error-detail",
  revoked: "bg-wc-error-detail",
  reconnecting: "bg-wc-warning motion-safe:animate-pulse",
  failed: "bg-wc-error-detail",
  closed: "bg-wc-text-muted",
  unsupported: "bg-wc-text-muted",
};

/**
 * A status dot, not a labelled pill: the pane's job is the content, and a
 * permanent "Ready" chip beside the title was one more thing competing with
 * the file name. The label stays available to a pointer and to a screen
 * reader, and the state is announced only when it changes.
 */
export function WorkspacePaneStateStatus({ state, label, announceOnly }: { state: WorkspacePaneState; label: string; announceOnly?: boolean }) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const stateLabel = t(`workspaceSurface.state.${state}`);
  const announcement = t(`workspaceSurface.announcement.${state}`);
  if (announceOnly) return <span className="sr-only" role="status" aria-live="polite" data-testid="workspace-pane-state" data-pane-state={state}>{label}: {announcement}</span>;
  return <span data-testid="workspace-pane-state" data-pane-state={state} className="inline-flex h-6 w-3 shrink-0 items-center justify-center" title={`${label}: ${stateLabel}`} aria-label={`${label}: ${stateLabel}`}>
    <span aria-hidden="true" className={`h-2 w-2 rounded-full ${paneStateTone[state]}`} />
    <span className="sr-only">{stateLabel}</span>
    <span className="sr-only" role="status" aria-live="polite">{label}: {announcement}</span>
  </span>;
}

/** Shared toolbar semantics: native tab order, Tab exits, arrows move between actions. */
export function WorkspacePaneToolbar({ label, state, children, nowrap = false }: { label: string; state: WorkspacePaneState; children: ReactNode; nowrap?: boolean }) {
  const toolbarRef = useRef<HTMLDivElement>(null);
  const controls = useCallback((toolbar: HTMLDivElement) => Array.from(toolbar.querySelectorAll<HTMLElement>("button:not(:disabled), [role=button]:not([aria-disabled=true])")), []);
  const setRovingTabStop = useCallback((toolbar: HTMLDivElement, active?: HTMLElement) => {
    const available = controls(toolbar);
    const tabStop = active && available.includes(active) ? active : available[0];
    available.forEach((control) => { control.tabIndex = control === tabStop ? 0 : -1; });
  }, [controls]);
  useEffect(() => {
    const toolbar = toolbarRef.current;
    if (toolbar) setRovingTabStop(toolbar, toolbar.contains(document.activeElement) ? document.activeElement as HTMLElement : undefined);
  }, [children, setRovingTabStop]);
  const handleKeyDown = useCallback((event: KeyboardEvent<HTMLDivElement>) => {
    if (isWorkspaceNavigationKey(event)) return;
    if (!["ArrowLeft", "ArrowRight", "Home", "End"].includes(event.key)) return;
    const buttons = controls(event.currentTarget);
    if (!buttons.length) return;
    const current = buttons.indexOf(document.activeElement as HTMLElement);
    const next = event.key === "Home" ? 0 : event.key === "End" ? buttons.length - 1 :
      (current + (event.key === "ArrowRight" ? 1 : -1) + buttons.length) % buttons.length;
    event.preventDefault();
    buttons[next]?.focus();
  }, [controls]);
  const handleFocusCapture = useCallback((event: FocusEvent<HTMLDivElement>) => {
    if ((event.target as HTMLElement).matches("button:not(:disabled), [role=button]:not([aria-disabled=true])")) {
      setRovingTabStop(event.currentTarget, event.target as HTMLElement);
    }
  }, [setRovingTabStop]);
  return <div ref={toolbarRef} role="toolbar" aria-label={label} aria-orientation="horizontal" data-pane-state={state} onKeyDown={handleKeyDown} onFocusCapture={handleFocusCapture} className={nowrap ? "flex min-h-11 flex-nowrap items-center gap-2 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden" : "flex min-h-11 flex-wrap items-center gap-2"}>
    {children}
  </div>;
}

/** Shared RCL header, state announcement and bounded workspace layout for remote owners. */
export function WorkspaceSurfacePane({ label, title, state, summary, stats, statsLabel, footerActions, owner, canControl = false, onFocusChange, children, compact = false, showHeader = true, className }: {
  label: string;
  title: string;
  state: WorkspacePaneState;
  summary?: string;
  stats?: string;
  statsLabel?: string;
  footerActions?: ReactNode;
  compact?: boolean;
  showHeader?: boolean;
  owner: Exclude<WorkspaceSurfaceOwner, "file-preview">;
  canControl?: boolean;
  onFocusChange?: (focused: boolean) => void;
  children: ReactNode;
  className?: string;
}) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const contractAttributes = workspaceSurfacePresentationAttributes(owner, state, false, canControl);
  const tooltipId = useId();
  const details = compact && stats && owner === "device-control.browser" ? <div className="group relative ms-auto w-fit">
    <button type="button" aria-label={t("workspaceSurface.connectionDetails")} aria-describedby={tooltipId}
      className="grid size-10 place-items-center rounded-full text-app-muted hover:bg-wc-surface-raised">
      <Info size={17} aria-hidden="true" />
    </button>
    <p id={tooltipId} role="tooltip" data-testid="workspace-pane-telemetry"
      className="absolute bottom-full end-0 z-20 hidden w-64 max-w-[80vw] rounded-lg border border-app-border bg-app-surface p-3 text-xs leading-relaxed shadow-lg group-hover:block group-focus-within:block">{stats}</p>
  </div> : compact && stats && <details className={footerActions ? "min-w-0 break-words px-1 text-xs text-app-muted open:basis-full" : "px-1 text-xs text-app-muted"}>
    <summary className="min-h-9 cursor-pointer leading-9">{t("workspaceSurface.connectionDetails")}</summary>
    <p aria-label={statsLabel} data-testid="workspace-pane-telemetry">{stats}</p>
  </details>;
  return <section {...contractAttributes} aria-label={label} data-testid="workspace-surface-pane" data-state={state} data-surface-focused={state === "failed" || state === "revoked" || state === "closed" ? "false" : undefined} tabIndex={-1} onFocusCapture={(event) => { event.currentTarget.dataset.surfaceFocused = "true"; onFocusChange?.(true); }} onBlurCapture={(event) => { if (!event.currentTarget.contains(event.relatedTarget as Node | null)) { event.currentTarget.dataset.surfaceFocused = "false"; onFocusChange?.(false); } }} className={[compact ? "flex w-full min-w-0 flex-col gap-2" : "flex min-h-64 min-w-0 w-full flex-col gap-3 rounded-lg border border-app-border bg-app-surface p-3", className].filter(Boolean).join(" ")}>
    {showHeader && (compact ? <div className="flex min-w-0 items-center justify-between gap-2 px-1"><h2 className="text-sm font-semibold">{title}</h2><span className="flex items-center gap-1 text-xs text-app-muted"><WorkspacePaneStateStatus state={state} label={title} />{t(`workspaceSurface.state.${state}`)}</span></div> : <WorkspaceHeader as="div" title={title} primaryAction={<WorkspacePaneStateStatus state={state} label={title} />} />)}
    {summary && <p className="min-w-0 break-words text-sm leading-relaxed text-app-muted">{summary}</p>}
    {!compact && stats && <p aria-label={statsLabel ?? `${title} ${t("workspaceSurface.transportStatistics")}`} data-testid="workspace-pane-telemetry" className="min-w-0 break-words border-y border-app-border py-1 text-xs text-app-muted">{stats}</p>}
    {children}
    {footerActions ? <div className="flex shrink-0 flex-wrap items-center justify-between gap-x-2 px-2 pb-1">
      {footerActions}
      {details}
    </div> : details}
  </section>;
}
