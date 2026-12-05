/**
 * @libraryId react-component-library:StatusIndicator
 * @displayName StatusIndicator
 * @description The compact status component combining icon, text, shape, and animation policy to express certainty and urgency independently rather than as one flat variant set.
 * @version 1.0.8
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:StatusIndicator
 * @vrooliComponentSourceSlot feedback.status-indicator */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";

const statusIndicatorStyles = `
[data-rcl-status-indicator] { --rcl-status-tone: var(--color-muted-foreground); --rcl-status-border-width: var(--border-hairline); display: inline-flex; align-items: center; gap: var(--space-2xs); max-inline-size: 100%; min-inline-size: 0; box-sizing: border-box; border: var(--rcl-status-border-width) solid var(--rcl-status-tone); border-radius: var(--radius-pill); color: var(--color-foreground); padding: var(--space-3xs) var(--space-xs); font-size: var(--text-body-sm-size); line-height: var(--text-body-sm-line); font-weight: 650; }
[data-rcl-status-label] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
[data-rcl-status-indicator][data-status="success"] { --rcl-status-tone: var(--color-success); }
[data-rcl-status-indicator][data-status="error"] { --rcl-status-tone: var(--color-danger); }
[data-rcl-status-indicator][data-status="pending"] { --rcl-status-tone: var(--color-warning); }
[data-rcl-status-dot] { inline-size: var(--space-2xs); block-size: var(--space-2xs); flex: 0 0 auto; box-sizing: border-box; border-radius: 50%; background: var(--rcl-status-tone); }
[data-rcl-status-indicator][data-status="pending"] [data-rcl-status-dot] { animation: rcl-status-pulse var(--dur-deliberate) var(--ease-standard) infinite; }
[data-rcl-status-indicator][data-certainty="estimated"] [data-rcl-status-dot], [data-rcl-status-indicator][data-certainty="predicted"] [data-rcl-status-dot], [data-rcl-status-indicator][data-certainty="scheduled"] [data-rcl-status-dot] { border: var(--border-strong) solid var(--rcl-status-tone); background: transparent; }
[data-rcl-status-indicator][data-certainty="predicted"] { border-style: dashed; }
[data-rcl-status-indicator][data-certainty="scheduled"] { border-style: dotted; }
[data-rcl-status-indicator][data-certainty="confirmed"] { background: color-mix(in srgb, var(--rcl-status-tone) 14%, transparent); }
[data-rcl-status-indicator][data-urgency="actionable"], [data-rcl-status-indicator][data-urgency="critical"] { --rcl-status-border-width: var(--border-strong); font-weight: 750; }
[data-rcl-status-certainty] { min-inline-size: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--color-muted-foreground); font-size: var(--text-caption-size); font-weight: 500; }
@keyframes rcl-status-pulse { 0%, 100% { opacity: .55; transform: scale(.84); } 50% { opacity: 1; transform: scale(1); } }
`;
export type StatusCertainty = "scheduled" | "estimated" | "predicted" | "observed" | "confirmed";
export type StatusUrgency = "ambient" | "informational" | "actionable" | "critical";

export interface StatusIndicatorProps {
  status?: "idle" | "pending" | "success" | "error" | "offline";
  label?: string;
  /** How sure the status is: shapes the pill and, unless observed, names itself in text. */
  certainty?: StatusCertainty;
  /** How loudly it speaks: sets the live-region politeness and the border weight. */
  urgency?: StatusUrgency;
}

const liveByUrgency: Record<StatusUrgency, "off" | "polite" | "assertive"> = {
  ambient: "off",
  informational: "polite",
  actionable: "polite",
  critical: "assertive",
};

export const StatusIndicator = withClassName(function StatusIndicator({
  status = "idle",
  label,
  certainty = "observed",
  urgency = "ambient",
}: StatusIndicatorProps) {
  const libraryStrings = useStrings();
  const certaintyText: Partial<Record<StatusCertainty, string>> = {
    scheduled: libraryStrings("feedback.status-indicator.scheduled", "Scheduled"),
    estimated: libraryStrings("feedback.status-indicator.estimated", "Estimated"),
    predicted: libraryStrings("feedback.status-indicator.predicted", "Predicted"),
    confirmed: libraryStrings("feedback.status-indicator.confirmed", "Confirmed"),
  };
  return (
    <>
      <StyleSheet
        libraryId="react-component-library:StatusIndicator"
        version="1.0.8"
        css={statusIndicatorStyles}
      />
      <span
        data-testid="primitives.status-indicator"
        role={urgency === "critical" ? "alert" : "status"}
        aria-live={liveByUrgency[urgency]}
        data-rcl-status-indicator="true"
        data-status={status}
        data-certainty={certainty}
        data-urgency={urgency}
      >
        <span aria-hidden data-rcl-status-dot="true" />
        <span data-rcl-status-label>{label ?? status}</span>
        {certaintyText[certainty] && (
          <span data-rcl-status-certainty>({certaintyText[certainty]})</span>
        )}
      </span>
    </>
  );
});
