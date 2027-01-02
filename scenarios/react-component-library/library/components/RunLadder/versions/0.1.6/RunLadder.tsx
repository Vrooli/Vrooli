/**
 * @libraryId react-component-library:RunLadder
 * @displayName RunLadder
 * @description A resumable phased-operation surface with per-item outcomes, reconnection state, and a copyable run identifier.
 * @version 0.1.6
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { forwardRef } from "react";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import { ProgressLadder } from "@vrooli/react-component-library/ProgressLadder/1";
import { StatusBadge, type StatusTone } from "@vrooli/react-component-library/StatusBadge/1";

export interface RunPhase {
  id: string;
  label: string;
  state: "pending" | "active" | "complete" | "failed";
  detail?: string;
  durationMs?: number;
}
export interface RunItem {
  name: string;
  outcome: "pending" | "running" | "succeeded" | "failed" | "skipped";
  error?: string;
}
export interface RunLadderProps {
  runId?: string;
  phases: RunPhase[];
  items?: RunItem[];
  reconnecting?: boolean;
  resumeNote?: string;
}

/** ProgressLadder's contract: at most eight rungs, labels of at most 32 characters. */
const MAX_RUNGS = 8;
const MAX_LABEL = 32;

function truncate(label: string) {
  return label.length > MAX_LABEL ? `${label.slice(0, MAX_LABEL - 1)}…` : label;
}

/**
 * Keeps the rung count inside the ladder's contract. A longer run shows the window that holds the
 * active or failed phase (else the first unfinished one), so the operator sees where the run is.
 */
function windowPhases(phases: RunPhase[]) {
  if (phases.length <= MAX_RUNGS) return { shown: phases, hidden: 0 };
  const focus = phases.findIndex((phase) => phase.state === "active" || phase.state === "failed");
  const unfinished = phases.findIndex((phase) => phase.state !== "complete");
  const centre = focus >= 0 ? focus : unfinished >= 0 ? unfinished : phases.length - 1;
  const start = Math.min(
    Math.max(centre - Math.floor(MAX_RUNGS / 2), 0),
    phases.length - MAX_RUNGS,
  );
  return { shown: phases.slice(start, start + MAX_RUNGS), hidden: phases.length - MAX_RUNGS };
}

const styles = `
[data-rcl-run-ladder] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-sm); min-inline-size: min(100%, calc(var(--control-size-md) * 6)); color: var(--color-foreground); }
[data-rcl-run-ladder] p { margin: 0; overflow-wrap: break-word; }
[data-rcl-run-heading] { display: flex; flex-wrap: wrap; align-items: baseline; gap: var(--space-xs); min-inline-size: 0; }
[data-rcl-run-heading] > * { min-inline-size: 0; max-inline-size: 100%; overflow-wrap: break-word; }
[data-rcl-run-heading] span { color: var(--color-muted-foreground); }
[data-rcl-run-items] { display: grid; gap: var(--space-xs); margin: 0; padding: 0; list-style: none; }
[data-rcl-run-items] li { display: grid; grid-template-columns: minmax(0, 1fr) auto; align-items: baseline; gap: var(--space-2xs) var(--space-sm); min-inline-size: 0; }
[data-rcl-run-items] code { min-inline-size: 0; overflow-wrap: break-word; }
[data-rcl-run-items] li > p { grid-column: 1 / -1; color: var(--color-muted-foreground); font: var(--text-caption); }
`;

const tones: Record<RunItem["outcome"], StatusTone> = {
  pending: "neutral",
  running: "info",
  succeeded: "success",
  failed: "danger",
  skipped: "warning",
};

export const RunLadder = withClassName(
  forwardRef<HTMLElement, RunLadderProps>(function RunLadder(
    { runId, phases, items = [], reconnecting = false, resumeNote },
    ref,
  ) {
    const strings = useStrings();
    const busy = phases.some((phase) => phase.state === "active");
    const { shown, hidden } = windowPhases(phases);
    return (
      <section
        ref={ref}
        aria-live="polite"
        aria-busy={busy}
        data-rcl-run-ladder
        data-testid="run-ladder"
      >
        <StyleSheet libraryId="react-component-library:RunLadder" version="0.1.6" css={styles} />
        {reconnecting && (
          <p role="status" data-testid="run-reconnecting">
            {strings(
              "data-display.run-ladder.reconnecting",
              "Connection dropped. Retrying; current progress is preserved.",
            )}
          </p>
        )}
        <div data-rcl-run-heading>
          <strong>{strings("data-display.run-ladder.run", "Run")}</strong>
          {runId && <code data-testid="run-id">{runId}</code>}
          {resumeNote && <span>{resumeNote}</span>}
        </div>
        <ProgressLadder
          rungs={shown.map((phase) => ({
            ...phase,
            label: truncate(phase.label),
            complete: phase.state === "complete",
            current: phase.state === "active",
          }))}
        />
        {hidden > 0 && (
          <p data-testid="run-hidden-phases">
            {hidden} {strings("data-display.run-ladder.hidden", "more phases are not shown.")}
          </p>
        )}
        {items.length > 0 && (
          <ul data-testid="run-items" data-rcl-run-items>
            {items.map((item) => (
              <li key={item.name}>
                <code>{item.name}</code>
                <StatusBadge tone={tones[item.outcome]}>{item.outcome}</StatusBadge>
                {item.error && <p>{item.error}</p>}
              </li>
            ))}
          </ul>
        )}
      </section>
    );
  }),
);
