/**
 * @libraryId react-component-library:ApprovalPrompt
 * @displayName ApprovalPrompt
 * @description The human-in-the-loop decision surface presenting the proposed action, its target, scope, consequences, alternatives, expiry, and resulting approval state.
 * @version 1.2.6-draft.1
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:ApprovalPrompt
 * @vrooliComponentSourceSlot ai.approval-prompt */
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import {
  useEffect,
  useId,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from "react";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ButtonGroup } from "@vrooli/react-component-library/ButtonGroup/1";
import {
  StatusIndicator,
  type StatusCertainty,
  type StatusUrgency,
} from "@vrooli/react-component-library/StatusIndicator/1";

export type ApprovalPromptStatus =
  | "default"
  | "submitting"
  | "success"
  | "denied"
  | "expired"
  | "request-error"
  | "permission-denied"
  | "retry";

export interface ApprovalPromptProps {
  density?: "comfortable" | "compact";
  action: string;
  target: string;
  scope: string;
  title?: string;
  description?: ReactNode;
  consequences?: ReactNode;
  alternatives?: ReactNode;
  expiresAt?: Date | number | string;
  expiresLabel?: string;
  status?: ApprovalPromptStatus;
  defaultStatus?: ApprovalPromptStatus;
  certainty?: StatusCertainty;
  urgency?: StatusUrgency;
  approveLabel?: string;
  denyLabel?: string;
  retryLabel?: string;
  pendingLabel?: string;
  permissionLabel?: string;
  onApprove?: () => void | Promise<void>;
  onDeny?: () => void | Promise<void>;
  onRetry?: () => void | Promise<void>;
  disabled?: boolean;
  className?: string;
  style?: CSSProperties;
}

const styles = `
[data-rcl-approval-prompt] { display: grid; gap: var(--space-md); min-inline-size: 0; padding: var(--space-lg); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface-raised); color: var(--color-foreground); box-shadow: var(--elev-raised); }
/* One shrinkable column per stack: an auto track grows to the longest unbroken word, which break-word does not lower. */
[data-rcl-approval-prompt], [data-rcl-approval-header], [data-rcl-approval-section], [data-rcl-approval-consent], [data-rcl-approval-fact] { grid-template-columns: minmax(0, 1fr); overflow-wrap: break-word; }
[data-rcl-approval-header] { display: grid; gap: var(--space-2xs); min-inline-size: 0; }
[data-rcl-approval-eyebrow] { color: var(--color-muted-foreground); font: var(--text-overline); letter-spacing: .1em; text-transform: uppercase; }
[data-rcl-approval-title] { margin: 0; color: var(--color-foreground); font: var(--text-title); letter-spacing: -.015em; }
[data-rcl-approval-description] { margin: 0; color: var(--color-muted-foreground); font: var(--text-body); line-height: 1.55; }
[data-rcl-approval-facts] { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: var(--space-2xs); margin: 0; }
[data-rcl-approval-fact] { display: grid; gap: var(--space-3xs); min-inline-size: 0; padding: var(--space-sm); border: var(--border-hairline) solid var(--color-border); border-radius: var(--radius-panel); background: var(--color-surface); }
[data-rcl-approval-fact] dt { color: var(--color-muted-foreground); font: var(--text-overline); letter-spacing: .08em; text-transform: uppercase; }
[data-rcl-approval-fact] dd { min-inline-size: 0; margin: 0; color: var(--color-foreground); font: var(--text-body-sm); overflow-wrap: break-word; }
[data-rcl-approval-section] { display: grid; gap: var(--space-2xs); }
[data-rcl-approval-section] h3 { margin: 0; color: var(--color-foreground); font: var(--text-label); letter-spacing: .02em; }
[data-rcl-approval-section] p, [data-rcl-approval-section] ul { margin: 0; color: var(--color-muted-foreground); font: var(--text-body-sm); line-height: 1.5; }
[data-rcl-approval-section] ul { display: grid; gap: var(--space-3xs); padding-inline-start: var(--space-md); }
[data-rcl-approval-consent] { display: grid; gap: var(--space-3xs); padding: var(--space-sm); border: var(--border-strong) solid color-mix(in srgb, var(--color-primary) 36%, var(--color-border)); border-radius: var(--radius-panel); background: color-mix(in srgb, var(--color-primary) 7%, var(--color-surface)); }
[data-rcl-approval-consent-label] { color: var(--color-foreground); font: var(--text-overline); letter-spacing: .08em; text-transform: uppercase; }
[data-rcl-approval-consent-line] { margin: 0; color: var(--color-foreground); font: var(--text-body); line-height: 1.5; }
[data-rcl-approval-consent-line] strong { color: var(--color-primary); font-weight: 750; }
[data-rcl-approval-expiry] { display: block; min-inline-size: 0; color: var(--color-muted-foreground); font: var(--text-caption); }
[data-rcl-approval-expiry][data-expired="true"] { color: var(--color-danger); }
[data-rcl-approval-actions] { justify-content: end; }
[data-rcl-approval-actions] [data-control-slot="label"] { overflow: visible; text-overflow: clip; white-space: nowrap; }
[data-rcl-approval-prompt][data-status="submitting"] [data-rcl-approval-consent], [data-rcl-approval-prompt][data-status="success"] [data-rcl-approval-consent] { border-color: var(--color-border); }
[data-rcl-approval-prompt][data-density="compact"] { gap: var(--space-sm); padding: var(--space-md); box-shadow: none; }
[data-rcl-approval-prompt][data-density="compact"] [data-rcl-approval-title] { font: var(--text-label); }
[data-rcl-approval-prompt][data-density="compact"] [data-rcl-approval-eyebrow],
[data-rcl-approval-prompt][data-density="compact"] [data-rcl-approval-facts],
[data-rcl-approval-prompt][data-density="compact"] [data-rcl-approval-consent-label] { display: none; }
[data-rcl-approval-prompt][data-density="compact"] [data-rcl-approval-consent] { padding: 0; border: 0; background: transparent; }
@media (max-width: 42rem) { [data-rcl-approval-prompt] { padding: var(--space-md); } [data-rcl-approval-facts] { grid-template-columns: 1fr; } [data-rcl-approval-actions] { justify-content: stretch; } [data-rcl-approval-actions] > * { flex: 1 1 100%; } }


`;

function expiryTimestamp(value: Date | number | string) {
  if (value instanceof Date) return value.getTime();
  if (typeof value === "number") return value;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : undefined;
}

function formatExpiry(timestamp: number, now: number) {
  const remaining = timestamp - now;
  if (remaining <= 0) return "Expired";
  const minutes = Math.ceil(remaining / 60_000);
  if (minutes < 2) return "Expires in under a minute";
  if (minutes < 60) return `Expires in ${minutes} minutes`;
  const hours = Math.ceil(minutes / 60);
  if (hours < 24) return `Expires in ${hours} hours`;
  return `Expires in ${Math.ceil(hours / 24)} days`;
}

function statusSignal(status: ApprovalPromptStatus) {
  if (status === "submitting") return "pending" as const;
  if (status === "success") return "success" as const;
  if (status === "denied" || status === "expired") return "idle" as const;
  if (status === "request-error" || status === "permission-denied") return "error" as const;
  return "idle" as const;
}

function statusLabel(status: ApprovalPromptStatus) {
  if (status === "submitting") return "Awaiting approval";
  if (status === "success") return "Approved";
  if (status === "denied") return "Declined";
  if (status === "expired") return "Expired";
  if (status === "request-error") return "Approval needs attention";
  if (status === "permission-denied") return "Permission denied";
  return status === "retry" ? "Ready to retry" : "Awaiting decision";
}

export const ApprovalPrompt = withClassName(function ApprovalPrompt({
  density = "comfortable",
  action,
  target,
  scope,
  title,
  description,
  consequences,
  alternatives,
  expiresAt,
  expiresLabel,
  status,
  defaultStatus = "default",
  certainty = "estimated",
  urgency = "actionable",
  approveLabel = `Approve ${action}`,
  denyLabel = "Not now",
  retryLabel = "Retry approval",
  pendingLabel = "Waiting for confirmation…",
  permissionLabel = "Request access",
  onApprove,
  onDeny,
  onRetry,
  disabled = false,
  className,
  style,
}: ApprovalPromptProps) {
  const libraryStrings = useStrings();
  title = title ?? libraryStrings("ai.approval-prompt.review-this-action", "Review this action");
  const strings = useStrings();
  const titleId = useId();
  const descriptionId = useId();
  const [localStatus, setLocalStatus] = useState(defaultStatus);
  const [now, setNow] = useState(() => Date.now());
  const [pending, setPending] = useState(false);
  const inFlight = useRef(false);
  const lastDecision = useRef<"approve" | "deny">("approve");
  const requestedStatus = status ?? localStatus;
  const expiry = useMemo(
    () => (expiresAt === undefined ? undefined : expiryTimestamp(expiresAt)),
    [expiresAt],
  );

  useEffect(() => {
    if (expiry === undefined) return;
    setNow(Date.now());
    const timer = window.setInterval(() => setNow(Date.now()), 30_000);
    return () => window.clearInterval(timer);
  }, [expiry]);

  const expiryText = expiresLabel ?? (expiry && now ? formatExpiry(expiry, now) : undefined);
  const expired =
    requestedStatus === "expired" ||
    (requestedStatus !== "success" &&
      requestedStatus !== "denied" &&
      expiry !== undefined &&
      expiry <= now);
  const resolvedStatus = expired ? "expired" : requestedStatus;
  const terminal =
    resolvedStatus === "success" || resolvedStatus === "denied" || resolvedStatus === "expired";
  const busy = disabled || pending || resolvedStatus === "submitting" || terminal;
  const retryAction = onRetry ?? (lastDecision.current === "deny" ? onDeny : onApprove);
  const canApprove =
    !busy &&
    Boolean(
      resolvedStatus === "request-error" || resolvedStatus === "retry" ? retryAction : onApprove,
    ) &&
    resolvedStatus !== "permission-denied";

  const run = async (kind: "approve" | "deny" | "retry") => {
    if (busy || inFlight.current) return;
    if (expiry !== undefined && expiry <= Date.now()) {
      setNow(Date.now());
      return;
    }
    const accessRequest = resolvedStatus === "permission-denied";
    if (accessRequest && kind !== "retry") return;
    const callback = kind === "approve" ? onApprove : kind === "deny" ? onDeny : retryAction;
    if (!callback) return;
    if (kind !== "retry") lastDecision.current = kind;
    inFlight.current = true;
    setPending(true);
    if (!status && !accessRequest) setLocalStatus("submitting");
    try {
      await callback();
      if (!status && !accessRequest)
        setLocalStatus(lastDecision.current === "deny" ? "denied" : "success");
    } catch {
      if (!status && !accessRequest) setLocalStatus("request-error");
    } finally {
      inFlight.current = false;
      setPending(false);
    }
  };

  const stateAlert =
    resolvedStatus === "denied" ? (
      <Alert
        tone="info"
        title={strings("ai.approval-prompt.declined", "Request declined")}
        description={strings(
          "ai.approval-prompt.declined-detail",
          "No permission was granted. The requested action will not continue.",
        )}
      />
    ) : resolvedStatus === "expired" ? (
      <Alert
        tone="warning"
        title={strings("ai.approval-prompt.expired", "Request expired")}
        description={strings(
          "ai.approval-prompt.expired-detail",
          "This request can no longer be answered. A new request is required.",
        )}
      />
    ) : resolvedStatus === "success" ? (
      <Alert
        tone="success"
        title={strings("ai.approval-prompt.approval-recorded", "Approval recorded")}
        description={strings(
          "ai.approval-prompt.the-requested-action-is-now-authorized-within-th",
          "The requested action is now authorized within the scope above.",
        )}
      />
    ) : resolvedStatus === "request-error" ? (
      <Alert
        tone="danger"
        title={strings(
          "ai.approval-prompt.approval-could-not-be-recorded",
          "Approval could not be recorded",
        )}
        description={strings(
          "ai.approval-prompt.nothing-was-authorized-you-can-retry-without-cha",
          "Nothing was authorized. You can retry without changing the requested scope.",
        )}
      />
    ) : resolvedStatus === "permission-denied" ? (
      <Alert
        tone="warning"
        title={strings(
          "ai.approval-prompt.permission-was-not-granted",
          "Permission was not granted",
        )}
        description={strings(
          "ai.approval-prompt.your-role-cannot-approve-this-action-request-acc",
          "Your role cannot approve this action. Request access or return to the conversation.",
        )}
      />
    ) : null;

  return (
    <section
      data-testid="ai.approval-prompt"
      data-rcl-approval-prompt
      data-density={density}
      data-status={resolvedStatus}
      data-expired={expired || undefined}
      aria-labelledby={titleId}
      aria-describedby={description ? descriptionId : undefined}
      aria-busy={pending || resolvedStatus === "submitting"}
      className={className}
      style={style}
    >
      <StyleSheet
        libraryId="react-component-library:ApprovalPrompt"
        version="1.2.6-draft.1"
        css={styles}
      />
      <header data-rcl-approval-header>
        <div
          style={{
            display: "flex",
            alignItems: "center",
            justifyContent: "space-between",
            gap: "var(--space-sm)",
            flexWrap: "wrap",
          }}
        >
          <span data-rcl-approval-eyebrow>
            {strings("ai.approval-prompt.permission-request", "Permission request")}
          </span>
          <StatusIndicator
            status={statusSignal(resolvedStatus)}
            label={statusLabel(resolvedStatus)}
            certainty={certainty}
            urgency={urgency}
          />
        </div>
        <h2 id={titleId} data-rcl-approval-title>
          {title}
        </h2>
        {description ? (
          <p id={descriptionId} data-rcl-approval-description>
            {description}
          </p>
        ) : null}
      </header>

      <dl data-rcl-approval-facts>
        <div data-rcl-approval-fact>
          <dt>{strings("ai.approval-prompt.action", "Action")}</dt>
          <dd>{action}</dd>
        </div>
        <div data-rcl-approval-fact>
          <dt>{strings("ai.approval-prompt.target", "Target")}</dt>
          <dd>{target}</dd>
        </div>
        <div data-rcl-approval-fact>
          <dt>{strings("ai.approval-prompt.expiry", "Expiry")}</dt>
          <dd data-rcl-approval-expiry data-expired={expired || undefined}>
            {expiryText ?? "No expiry set"}
          </dd>
        </div>
      </dl>

      {consequences ? (
        <section data-rcl-approval-section aria-labelledby={`${titleId}-consequences`}>
          <h3 id={`${titleId}-consequences`}>
            {strings("ai.approval-prompt.what-happens-next", "What happens next")}
          </h3>
          {typeof consequences === "string" ? <p>{consequences}</p> : consequences}
        </section>
      ) : null}
      {alternatives ? (
        <section data-rcl-approval-section aria-labelledby={`${titleId}-alternatives`}>
          <h3 id={`${titleId}-alternatives`}>
            {strings("ai.approval-prompt.alternatives", "Alternatives")}
          </h3>
          {typeof alternatives === "string" ? <p>{alternatives}</p> : alternatives}
        </section>
      ) : null}

      <div data-rcl-approval-consent>
        <span data-rcl-approval-consent-label>
          {strings("ai.approval-prompt.confirm-the-exact-scope", "Confirm the exact scope")}
        </span>
        <p data-rcl-approval-consent-line>
          {strings("ai.approval-prompt.approve", "Approve")} <strong>{action}</strong>{" "}
          {strings("ai.approval-prompt.for", "for")} <strong>{target}</strong> within{" "}
          <strong>{scope}</strong>.
        </p>
      </div>

      {density === "compact" && expiryText ? (
        <span data-rcl-approval-expiry data-expired={expired || undefined}>
          {expiryText}
        </span>
      ) : null}
      {stateAlert}

      {!terminal ? (
        <ButtonGroup
          label={strings("ai.approval-prompt.approval-actions", "Approval actions")}
          data-rcl-approval-actions
        >
          <Button
            variant={resolvedStatus === "permission-denied" ? "secondary" : "primary"}
            pending={pending || resolvedStatus === "submitting"}
            pendingLabel={pendingLabel}
            disabled={resolvedStatus === "permission-denied" ? busy || !onRetry : !canApprove}
            onClick={() => {
              if (resolvedStatus === "permission-denied") void run("retry");
              else
                void run(
                  resolvedStatus === "request-error" || resolvedStatus === "retry"
                    ? "retry"
                    : "approve",
                );
            }}
          >
            {resolvedStatus === "permission-denied"
              ? permissionLabel
              : resolvedStatus === "request-error" || resolvedStatus === "retry"
                ? retryLabel
                : approveLabel}
          </Button>
          {resolvedStatus !== "submitting" && resolvedStatus !== "permission-denied" ? (
            <Button variant="ghost" disabled={busy || !onDeny} onClick={() => void run("deny")}>
              {denyLabel}
            </Button>
          ) : null}
        </ButtonGroup>
      ) : null}
    </section>
  );
});
