import type { ReactNode } from "react";

export type SurfaceStatusKind = "loading" | "unavailable" | "revoked" | "blocked" | "error";

interface SurfaceStatusProps {
  kind: SurfaceStatusKind;
  title: string;
  description?: string;
  actions?: ReactNode;
  className?: string;
}

const motionStyles = `
@keyframes surface-status-dash { to { stroke-dashoffset: -24; } }
@keyframes surface-status-float {
  0%, 100% { transform: translateY(0); }
  50% { transform: translateY(-5px); }
}
@keyframes surface-status-pulse {
  0%, 100% { opacity: 0.35; }
  50% { opacity: 1; }
}
.surface-status-dash { animation: surface-status-dash 1.6s linear infinite; }
.surface-status-float { animation: surface-status-float 3.2s ease-in-out infinite; transform-box: fill-box; transform-origin: center; }
.surface-status-pulse { animation: surface-status-pulse 1.8s ease-in-out infinite; }
@media (prefers-reduced-motion: reduce) {
  .surface-status-dash, .surface-status-float, .surface-status-pulse { animation: none; }
}
`;

function BrowserStatusArt({ kind }: { kind: SurfaceStatusKind }) {
  const danger = kind === "revoked" || kind === "error";
  const accent = danger ? "rgb(var(--wc-error-detail))" : "rgb(var(--wc-accent))";
  const accentSoft = danger ? "rgb(var(--wc-error-detail) / 0.14)" : "rgb(var(--wc-accent) / 0.14)";
  const raised = "rgb(var(--wc-surface-raised))";
  const base = "rgb(var(--wc-surface-base))";
  const line = "rgb(var(--wc-border-default))";
  const muted = "rgb(var(--wc-text-muted))";
  const faint = "rgb(var(--wc-text-faint))";
  return <div className="relative mx-auto w-full max-w-[15rem]" aria-hidden="true">
    <style>{motionStyles}</style>
    <svg viewBox="0 0 248 164" className="block w-full">
      <ellipse cx="124" cy="148" rx="96" ry="7" fill={muted} opacity="0.12" />
      <g className="surface-status-float">
        <rect x="42" y="20" width="164" height="112" rx="15" fill={raised} stroke={line} strokeWidth="2" />
        <rect x="54" y="32" width="140" height="88" rx="9" fill={base} />
        <circle cx="61" cy="27" r="2.5" fill={danger ? accent : muted} opacity="0.65" />
        <circle cx="69" cy="27" r="2.5" fill={muted} opacity="0.4" />
        <circle cx="77" cy="27" r="2.5" fill={muted} opacity="0.25" />
        <rect x="86" y="23" width="74" height="8" rx="4" fill={line} opacity="0.55" />
        <rect x="64" y="46" width="48" height="7" rx="3.5" fill={line} opacity="0.7" />
        <rect x="64" y="59" width="94" height="6" rx="3" fill={line} opacity="0.38" />
        <rect x="64" y="70" width="76" height="6" rx="3" fill={line} opacity="0.38" />
        <rect x="64" y="87" width="44" height="17" rx="6" fill={accentSoft} />
        <rect x="120" y="87" width="44" height="17" rx="6" fill={line} opacity="0.28" />
        <path d="M150 128c12 4 22 10 30 19" fill="none" stroke={line} strokeWidth="2" strokeLinecap="round" strokeDasharray="4 8" className="surface-status-dash" />
      </g>
      <g>
        <circle cx="190" cy="126" r="29" fill={raised} stroke={line} strokeWidth="2" />
        <circle cx="190" cy="126" r="21" fill={accentSoft} />
        {kind === "loading" ? (
          <g fill={accent}>
            <circle cx="180" cy="126" r="3.3" className="surface-status-pulse" />
            <circle cx="190" cy="126" r="3.3" className="surface-status-pulse" style={{ animationDelay: "0.2s" }} />
            <circle cx="200" cy="126" r="3.3" className="surface-status-pulse" style={{ animationDelay: "0.4s" }} />
          </g>
        ) : kind === "blocked" ? (
          <path d="M190 114l11 4v8c0 6.8-4.5 11.6-11 14-6.5-2.4-11-7.2-11-14v-8l11-4z" fill="none" stroke={accent} strokeWidth="2.4" strokeLinejoin="round" />
        ) : kind === "revoked" ? (
          <g fill="none" stroke={accent} strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round">
            <rect x="183" y="121" width="14" height="12" rx="2.5" />
            <path d="M186 121v-3.2a4 4 0 018 0V121" />
            <path d="M177 138l26-24" strokeWidth="2.8" />
          </g>
        ) : (
          <g fill="none" stroke={accent} strokeWidth="2.4" strokeLinecap="round">
            <path d="M180 121l-2 5h6l-2 5" />
            <path d="M198 121l-2 5h6l-2 5" />
            <path d="M178 136l24-20" strokeWidth="2.8" />
          </g>
        )}
      </g>
      <circle cx="58" cy="103" r="3" fill={faint} opacity="0.6" />
      <circle cx="72" cy="112" r="2" fill={faint} opacity="0.4" />
    </svg>
  </div>;
}

/** One centered, actionable presentation for loading, unavailable and terminal surface states. */
export function SurfaceStatus({ kind, title, description, actions, className }: SurfaceStatusProps) {
  const alert = kind === "unavailable" || kind === "revoked" || kind === "blocked" || kind === "error";
  return <div role={alert ? "alert" : "status"} data-surface-status={kind}
    className={["flex h-full min-h-[13rem] w-full flex-col items-center justify-center gap-4 px-5 py-7 text-center", className].filter(Boolean).join(" ")}>
    <BrowserStatusArt kind={kind} />
    <div className="max-w-sm space-y-1.5">
      <h3 className="text-base font-semibold leading-snug text-wc-text-primary">{title}</h3>
      {description && <p className="text-sm leading-relaxed text-wc-text-secondary">{description}</p>}
    </div>
    {actions && <div className="flex flex-wrap items-center justify-center gap-2">{actions}</div>}
  </div>;
}
