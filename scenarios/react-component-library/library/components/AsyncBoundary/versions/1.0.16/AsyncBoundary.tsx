/**
 * @libraryId react-component-library:AsyncBoundary
 * @displayName AsyncBoundary
 * @description The declarative boundary coordinating loading, empty, partial, stale, refreshing, offline, error, and success presentation around arbitrary content, so no surface hand-rolls its own state ladder.
 * @version 1.0.16
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
/** @vrooliComponentSource react-component-library:AsyncBoundary */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import {
  forwardRef,
  useEffect,
  useId,
  useRef,
  useState,
  type CSSProperties,
  type ReactNode,
} from "react";
import { useAnnounce } from "@vrooli/react-component-library/useAnnounce/1";
import { useNetworkStatus } from "@vrooli/react-component-library/useNetworkStatus/1";

export type AsyncBoundaryStatus =
  | "idle"
  | "pending"
  | "success"
  | "refreshing"
  | "stale"
  | "partial-error"
  | "error"
  | "offline";

export interface AsyncBoundaryProps {
  status?: AsyncBoundaryStatus;
  children?: ReactNode;
  /** The first-load surface. It appears after loadingDelay to avoid flicker. */
  pending?: ReactNode;
  /** Product-local loading copy while the boundary owns the loading surface. */
  loadingLabel?: ReactNode;
  loadingDetail?: ReactNode;
  /** A product-specific failure explanation. */
  error?: ReactNode;
  /** A concise failure heading for composed state assets. */
  errorTitle?: ReactNode;
  /** Localized override for the title of a preserving status such as stale. */
  stateTitle?: ReactNode;
  /** Localized override for the detail of a preserving status such as stale. */
  stateDetail?: ReactNode;
  /** Use an inline state notice when the boundary is nested inside existing page content. */
  presentation?: "framed" | "inline";
  /** Retry the failed or unavailable operation. */
  retry?: () => void | Promise<void>;
  /** Force offline mode, or leave unset to follow the browser connection. */
  offline?: boolean;
  /** Opt out of browser online/offline events when the data source owns that state. */
  detectOffline?: boolean;
  /** Preserve the last useful content while a refresh-like state is visible. */
  preserveContent?: boolean;
  /** Delay the replacement skeleton so fast requests do not flash a loader. */
  loadingDelay?: number;
  className?: string;
  style?: CSSProperties;
  id?: string;
  "aria-label"?: string;
  "aria-labelledby"?: string;
}

/* A tone colours text through its text-safe token (--color-<tone>-foreground),
   which holds AA on the banner tint; --rcl-async-primary is the raw fill for the
   spinner and progress only. */
const styles = `
  [data-rcl-async-boundary] {
    --rcl-async-border: var(--color-border);
    --rcl-async-surface: var(--color-surface);
    --rcl-async-raised: var(--color-surface-raised);
    --rcl-async-foreground: var(--color-foreground);
    --rcl-async-muted: var(--color-muted-foreground);
    --rcl-async-primary: var(--color-primary);
    min-inline-size: 0;
    overflow-wrap: break-word;
    overflow: clip;
    border: 1px solid var(--rcl-async-border);
    border-radius: var(--radius-panel);
    background: var(--rcl-async-surface);
    color: var(--rcl-async-foreground);
    box-shadow: var(--elev-raised);
  }
  [data-rcl-async-description] {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip-path: inset(50%);
    white-space: nowrap;
    border: 0;
  }
  [data-rcl-async-content] {
    min-inline-size: 0;
    padding: var(--space-lg);
  }
  [data-rcl-async-boundary][data-presentation="inline"] { overflow: visible; border: 0; border-radius: 0; background: transparent; box-shadow: none; }
  [data-rcl-async-boundary][data-presentation="inline"] [data-rcl-async-content] { padding: 0; }
  [data-rcl-async-state] {
    display: flex;
    align-items: flex-start;
    gap: var(--space-xs);
    padding: var(--space-sm) var(--space-md);
    border-block-end: 1px solid color-mix(in srgb, currentColor 16%, var(--rcl-async-border));
    background: color-mix(in srgb, currentColor 6%, var(--rcl-async-raised));
    color: var(--rcl-async-muted);
    font: var(--text-caption);
  }
  [data-rcl-async-state][data-tone="warning"] { color: var(--color-warning-foreground); }
  [data-rcl-async-state][data-tone="danger"] { color: var(--color-danger-foreground); }
  [data-rcl-async-state][data-tone="success"] { color: var(--color-success-foreground); }
  [data-rcl-async-state][data-tone="primary"] { color: var(--color-primary-text); }
  [data-rcl-async-state-mark] {
    display: grid;
    flex: 0 0 auto;
    place-items: center;
    inline-size: 1.25rem;
    block-size: 1.25rem;
    margin-block-start: -.125rem;
    border: 1px solid currentColor;
    border-radius: 50%;
    overflow: hidden;
    font: 700 .75rem/1 system-ui, sans-serif;
  }
  /* One shrinkable column: a grid track otherwise grows to the longest unbroken word (break-word does not lower min-content). */
  [data-rcl-async-state-copy] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-3xs); min-inline-size: 0; }
  [data-rcl-async-state-title] { color: var(--rcl-async-foreground); font-weight: 700; }
  [data-rcl-async-state-detail] { color: var(--rcl-async-muted); }
  [data-rcl-async-state-action] { flex: 0 1 auto; min-inline-size: 0; max-inline-size: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; margin-inline-start: auto; min-block-size: var(--tap-target-min); border: 1px solid currentColor; border-radius: var(--radius-control); background: transparent; color: inherit; padding-inline: var(--space-xs); font: var(--text-label); cursor: pointer; }
  [data-rcl-async-state-action]:hover { background: color-mix(in srgb, currentColor 10%, transparent); }
  /* One shrinkable column whose items stretch: centred items keep their max-content width, which a long word spills past the boundary. */
  [data-rcl-async-loading], [data-rcl-async-failure] {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-inline-size: 0;
    min-block-size: 10rem;
    align-items: center;
    justify-items: stretch;
    align-content: center;
    gap: var(--space-sm);
    padding: var(--space-xl);
    text-align: center;
  }
  [data-rcl-async-loading-copy], [data-rcl-async-failure-copy] { display: grid; grid-template-columns: minmax(0, 1fr); gap: var(--space-2xs); min-inline-size: 0; max-inline-size: 38rem; }
  [data-rcl-async-loading-title], [data-rcl-async-failure-title] { font: var(--text-subtitle); }
  [data-rcl-async-muted] { color: var(--rcl-async-muted); font: var(--text-body); }

  [data-rcl-async-spinner] {
    justify-self: center;
    inline-size: 1.5rem;
    block-size: 1.5rem;
    border: 2px solid color-mix(in srgb, var(--rcl-async-primary) 24%, transparent);
    border-block-start-color: var(--rcl-async-primary);
    border-radius: 50%;
    animation: rcl-async-spin var(--dur-moderate) linear infinite;
  }
  [data-rcl-async-skeleton] { display: grid; align-content: center; gap: var(--space-sm); inline-size: min(100%, 34rem); }
  [data-rcl-async-skeleton-line] { block-size: .75rem; border-radius: var(--radius-pill); background: linear-gradient(90deg, var(--color-surface-muted), color-mix(in srgb, var(--rcl-async-primary) 12%, var(--color-surface-muted)), var(--color-surface-muted)); background-size: 200% 100%; animation: rcl-async-shimmer 1.4s var(--ease-standard) infinite; }
  [data-rcl-async-skeleton-line="wide"] { inline-size: 100%; }
  [data-rcl-async-skeleton-line="medium"] { inline-size: 72%; }
  [data-rcl-async-skeleton-line="short"] { inline-size: 44%; }
  [data-rcl-async-skeleton] { justify-self: center; }
  [data-rcl-async-retry] {
    justify-self: center;
    max-inline-size: 100%;
    min-block-size: var(--tap-target-min);
    border: 1px solid var(--rcl-async-primary);
    border-radius: var(--radius-control);
    background: var(--rcl-async-primary);
    color: var(--color-primary-foreground);
    padding-inline: var(--space-md);
    font: var(--text-label);
    cursor: pointer;
    transition: transform var(--dur-quick) var(--ease-standard), filter var(--dur-quick) var(--ease-standard);
  }
  [data-rcl-async-retry]:hover { filter: brightness(1.06); transform: translateY(-1px); }
  [data-rcl-async-retry]:active { transform: translateY(0) scale(.98); }
  [data-rcl-async-retry][aria-busy="true"] { cursor: wait; opacity: .78; }
  @keyframes rcl-async-spin { to { transform: rotate(360deg); } }
  @keyframes rcl-async-shimmer { to { background-position: -200% 0; } }

  @media (max-width: 30rem) {
    [data-rcl-async-state] { display: grid; grid-template-columns: auto minmax(0, 1fr); }
    [data-rcl-async-state-action] { grid-column: 2; justify-self: start; margin-inline-start: 0; }
    [data-rcl-async-content] { padding: var(--space-md); }
    [data-rcl-async-loading], [data-rcl-async-failure] { min-block-size: 9rem; padding: var(--space-lg) var(--space-md); }
  }
`;

type StateTone = "neutral" | "primary" | "warning" | "danger" | "success";

const stateCopy: Record<
  Exclude<AsyncBoundaryStatus, "idle" | "success" | "error">,
  { title: string; detail: string; mark: string; tone: StateTone }
> = {
  pending: {
    title: "Loading",
    detail: "Preparing the latest content…",
    mark: "•",
    tone: "primary",
  },
  refreshing: {
    title: "Refreshing",
    detail: "Checking for newer information…",
    mark: "↻",
    tone: "primary",
  },
  stale: {
    title: "Showing saved content",
    detail: "We’ll update this view when fresh information arrives.",
    mark: "•",
    tone: "warning",
  },
  "partial-error": {
    title: "Some information needs attention",
    detail: "The rest of this view is still available.",
    mark: "!",
    tone: "warning",
  },
  offline: {
    title: "You’re offline",
    detail: "Showing the latest content saved on this device.",
    mark: "⌁",
    tone: "neutral",
  },
};

function isPreservingStatus(status: AsyncBoundaryStatus) {
  return ["refreshing", "stale", "partial-error", "offline"].includes(status);
}

function LoadingSkeleton() {
  return (
    <div data-rcl-async-skeleton aria-hidden="true">
      <span data-rcl-async-skeleton-line="wide" />
      <span data-rcl-async-skeleton-line="medium" />
      <span data-rcl-async-skeleton-line="short" />
    </div>
  );
}

export const AsyncBoundary = forwardRef<HTMLElement, AsyncBoundaryProps>(function AsyncBoundary(
  {
    status = "idle",
    children,
    pending,
    loadingLabel = "Loading content",
    loadingDetail = "This may take a moment.",
    error = "We couldn’t load this content. Try again when you’re ready.",
    errorTitle = "We hit a snag",
    stateTitle,
    stateDetail,
    presentation = "framed",
    retry,
    offline,
    detectOffline = true,
    preserveContent,
    loadingDelay = 160,
    className,
    style,
    id,
    "aria-label": ariaLabel,
    "aria-labelledby": ariaLabelledBy,
  },
  ref,
) {
  const isOnline = useNetworkStatus();
  const announce = useAnnounce();
  const generatedId = useId().replace(/:/g, "");
  const descriptionId = `${id ?? `rcl-async-${generatedId}`}-description`;
  const [pendingReady, setPendingReady] = useState(status !== "pending");
  const [retrying, setRetrying] = useState(false);
  const lastAnnounced = useRef<AsyncBoundaryStatus>();
  const networkOffline = offline ?? (detectOffline && !isOnline);
  const effectiveStatus: AsyncBoundaryStatus =
    networkOffline && status !== "error" ? "offline" : status;
  const keepContent = preserveContent ?? isPreservingStatus(effectiveStatus);
  const hasChildren = children !== undefined && children !== null;
  const showChildren =
    hasChildren && (effectiveStatus === "idle" || effectiveStatus === "success" || keepContent);

  useEffect(() => {
    if (effectiveStatus !== "pending") {
      setPendingReady(true);
      return undefined;
    }
    setPendingReady(false);
    const delay = Math.max(0, Math.min(2000, loadingDelay));
    const timer = window.setTimeout(() => setPendingReady(true), delay);
    return () => window.clearTimeout(timer);
  }, [effectiveStatus, loadingDelay]);

  useEffect(() => {
    if (lastAnnounced.current === effectiveStatus) return;
    lastAnnounced.current = effectiveStatus;
    const announcement =
      effectiveStatus === "pending"
        ? "Loading content"
        : effectiveStatus === "refreshing"
          ? "Refreshing content"
          : effectiveStatus === "stale"
            ? "Showing saved content"
            : effectiveStatus === "partial-error"
              ? "Some content needs attention"
              : effectiveStatus === "offline"
                ? "You are offline. Showing saved content"
                : effectiveStatus === "error"
                  ? "Content failed to load"
                  : effectiveStatus === "success"
                    ? "Content loaded"
                    : undefined;
    if (announcement)
      announce(announcement, {
        priority: effectiveStatus === "error" ? "assertive" : "polite",
      });
  }, [announce, effectiveStatus]);

  const baseCopy = Object.prototype.hasOwnProperty.call(stateCopy, effectiveStatus)
    ? stateCopy[effectiveStatus as keyof typeof stateCopy]
    : undefined;
  const copy = baseCopy
    ? { ...baseCopy, title: stateTitle ?? baseCopy.title, detail: stateDetail ?? baseCopy.detail }
    : undefined;
  const role =
    effectiveStatus === "error"
      ? "alert"
      : effectiveStatus === "pending" ||
          effectiveStatus === "refreshing" ||
          effectiveStatus === "offline"
        ? "status"
        : undefined;
  const busy = effectiveStatus === "pending" || effectiveStatus === "refreshing" || retrying;
  const description =
    copy?.detail ?? (effectiveStatus === "error" ? "Content failed to load." : "Content is ready.");
  const retryAction = async () => {
    if (!retry || retrying) return;
    setRetrying(true);
    try {
      await retry();
    } finally {
      setRetrying(false);
    }
  };

  return (
    <>
      <StyleSheet libraryId="react-component-library:AsyncBoundary" version="1.0.16" css={styles} />
      <section
        ref={ref}
        id={id}
        className={className}
        style={style}
        role={role}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-describedby={descriptionId}
        aria-busy={busy || undefined}
        data-rcl-async-boundary="true"
        data-rcl-async-status={effectiveStatus}
        data-presentation={presentation}
      >
        <span id={descriptionId} data-rcl-async-description>
          {description}
        </span>
        {copy && (
          <div data-rcl-async-state data-tone={copy.tone}>
            <span data-rcl-async-state-mark aria-hidden="true">
              {copy.mark}
            </span>
            <span data-rcl-async-state-copy>
              <span data-rcl-async-state-title>{copy.title}</span>
              <span data-rcl-async-state-detail>{copy.detail}</span>
            </span>
            {retry && effectiveStatus !== "error" && (
              <button
                type="button"
                data-testid="feedback.async-boundary.state-action"
                data-rcl-async-state-action
                aria-busy={retrying || undefined}
                disabled={retrying}
                onClick={() => void retryAction()}
              >
                {retrying ? "Trying again…" : effectiveStatus === "offline" ? "Try again" : "Retry"}
              </button>
            )}
          </div>
        )}
        {showChildren ? (
          <div data-rcl-async-content>{children}</div>
        ) : effectiveStatus === "pending" ? (
          <div data-rcl-async-loading>
            {pending ? (
              pending
            ) : (
              <>
                {pendingReady && <LoadingSkeleton />}
                <span data-rcl-async-muted>{loadingLabel}</span>
                {pendingReady && <span data-rcl-async-muted>{loadingDetail}</span>}
              </>
            )}
          </div>
        ) : effectiveStatus === "error" ? (
          <div data-rcl-async-failure>
            <span data-rcl-async-state-mark data-tone="danger" aria-hidden="true">
              !
            </span>
            <span data-rcl-async-failure-copy>
              <strong data-rcl-async-failure-title>{errorTitle}</strong>
              <span data-rcl-async-muted>{error}</span>
              {retry && (
                <span>
                  <button
                    type="button"
                    data-testid="feedback.async-boundary.retry"
                    data-rcl-async-retry
                    aria-busy={retrying || undefined}
                    disabled={retrying}
                    onClick={() => void retryAction()}
                  >
                    {retrying ? "Trying again…" : "Try again"}
                  </button>
                </span>
              )}
            </span>
          </div>
        ) : (
          <div data-rcl-async-content>
            <span data-rcl-async-muted>
              {effectiveStatus === "offline"
                ? "Reconnect to refresh this view."
                : "No content is available yet."}
            </span>
          </div>
        )}
      </section>
    </>
  );
});
