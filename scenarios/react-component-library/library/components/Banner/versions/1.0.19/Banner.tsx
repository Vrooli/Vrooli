/**
 * @libraryId react-component-library:Banner
 * @displayName Banner
 * @description The page- or application-level notice with priority ordering, persistence policy, actions, responsive layout, and deterministic stacking when several apply at once.
 * @version 1.0.19
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { withClassName } from "@vrooli/react-component-library/ClassMerge/1";

/** @vrooliComponentSource react-component-library:Banner
 * @vrooliComponentSourceSlot feedback.banner */
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useMemo,
  useReducer,
  useRef,
  useState,
  type ComponentType,
  type CSSProperties,
  type ReactNode,
} from "react";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";
import {
  useChromeContribution,
  type ChromeContribution,
} from "@vrooli/react-component-library/ChromeTheme/1";
/**
 * Tone palettes are built with `color-mix` over the semantic colour tokens
 * rather than written as literals.
 *
 * The literal form is tempting because of a real trap: several design tokens
 * already carry an alpha component, and composing a second opacity modifier on
 * top of one produces `rgb(R G B / a / b)`, which no browser parses — the
 * declaration is dropped and the element renders unpainted. `color-mix` avoids
 * that entirely while keeping the palette themeable, which literals do not.
 */
export const bannerStyles = `
[data-rcl-banner-region] { container: rcl-banner-region / inline-size; display: flex; flex-direction: column; flex-shrink: 0; max-block-size: var(--rcl-banner-region-max, 40vh); overflow-y: auto; overscroll-behavior: contain; }

[data-rcl-banner] {
  --rcl-banner-accent: var(--color-info);
  --rcl-banner-surface: color-mix(in srgb, var(--rcl-banner-accent) 18%, var(--color-surface));
  --rcl-banner-border: color-mix(in srgb, var(--rcl-banner-accent) 35%, transparent);
  --rcl-banner-title: var(--color-foreground);
  /* Secondary text is a step down from the title, not from the page: muted-foreground fell below 4.5:1 on the tinted tone surfaces. */
  --rcl-banner-detail: color-mix(in srgb, var(--rcl-banner-title) 78%, var(--rcl-banner-surface));
  --rcl-banner-action-bg: color-mix(in srgb, var(--rcl-banner-accent) 18%, transparent);
  --rcl-banner-action-border: color-mix(in srgb, var(--rcl-banner-accent) 45%, transparent);

  box-sizing: border-box;
  display: grid;
  grid-template-columns: auto minmax(0, 1fr) auto auto;
  grid-template-areas: "icon content actions dismiss";
  align-items: center;
  gap: var(--space-2xs);
  padding-block: var(--space-2xs);
  padding-inline-start: max(var(--space-sm), var(--rcl-safe-left, 0px));
  padding-inline-end: max(var(--space-sm), var(--rcl-safe-right, 0px));
  border-block-end: var(--border-hairline) solid var(--rcl-banner-border);
  background: var(--rcl-banner-surface);
  color: var(--rcl-banner-title);
  font: var(--text-body-sm);
  line-height: 1.4;
}

[data-rcl-banner][data-tone="danger"] { --rcl-banner-accent: var(--color-danger); }
[data-rcl-banner][data-tone="warning"] { --rcl-banner-accent: var(--color-warning); }
[data-rcl-banner][data-tone="success"] { --rcl-banner-accent: var(--color-success); }

[data-rcl-banner][data-compact="true"] { padding-block: var(--space-3xs); background: color-mix(in srgb, var(--rcl-banner-accent) 10%, transparent); }

/* Held on screen after its condition cleared, purely so it stays readable.
 * Muted rather than removed — a banner that vanishes mid-sentence is the
 * flicker this whole layer exists to prevent. */
[data-rcl-banner][data-settling="true"] { opacity: 0.72; }

[data-rcl-banner-icon] { grid-area: icon; display: grid; place-items: center; color: var(--rcl-banner-accent); }
[data-rcl-banner-icon] svg { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }
[data-rcl-banner-icon][data-spin="true"] svg { animation: rcl-banner-spin 900ms linear infinite; }
@keyframes rcl-banner-spin { to { transform: rotate(360deg); } }

[data-rcl-banner-content] { grid-area: content; display: flex; flex-direction: column; gap: 2px; min-inline-size: 0; }
[data-rcl-banner-title-row] { display: flex; align-items: center; gap: var(--space-xs); min-inline-size: 0; }
[data-rcl-banner-title] { font-weight: 600; overflow-wrap: break-word; }
[data-rcl-banner-title-row] [data-rcl-banner-title] { min-inline-size: 0; }
[data-rcl-banner-more] { display: inline-flex; align-items: center; gap: var(--space-3xs); flex: 0 0 auto; padding: 0; border: 0; background: transparent; color: var(--rcl-banner-detail); font: var(--text-caption); cursor: pointer; white-space: nowrap; }
[data-rcl-banner-more]:hover { color: var(--rcl-banner-title); }
[data-rcl-banner-more] svg { inline-size: var(--icon-size-xs); block-size: var(--icon-size-xs); }
[data-rcl-banner-description] { color: var(--rcl-banner-detail); overflow-wrap: break-word; }
[data-rcl-banner-detail] { color: color-mix(in srgb, var(--rcl-banner-accent) 25%, var(--rcl-banner-detail)); overflow-wrap: break-word; }

[data-rcl-banner-actions] { grid-area: actions; display: flex; flex-wrap: wrap; gap: var(--space-3xs); }

[data-rcl-banner-action] {
  display: inline-flex; align-items: center; gap: var(--space-3xs); flex-shrink: 0;
  padding-block: var(--space-3xs); padding-inline: var(--space-2xs);
  border: var(--border-hairline) solid var(--rcl-banner-action-border);
  border-radius: var(--radius-control);
  background: transparent; color: inherit; font: inherit; font-weight: 600; cursor: pointer;
  transition: background-color var(--dur-quick) ease;
}
[data-rcl-banner-action][data-primary="true"] { background: var(--rcl-banner-action-bg); }
[data-rcl-banner-action]:hover:not(:disabled) { background: var(--rcl-banner-action-bg); }
[data-rcl-banner-action]:disabled { opacity: 0.6; cursor: not-allowed; }
[data-rcl-banner-action] svg { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }

/* An icon button, not a bordered control. Close is the least important thing
 * in the banner and reads as clutter when boxed like an action — the actions
 * are the controls that need to look pressable.
 *
 * The touch target is an ::after overlay rather than real size, because real
 * size would set the height of the whole row: this is compact chrome, and a
 * 44px control would nearly double it. The overlay gives a conforming hit area
 * at zero layout cost. */
[data-rcl-banner-dismiss] {
  grid-area: dismiss;
  position: relative;
  display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0;
  padding: var(--space-3xs);
  border: 0; border-radius: var(--radius-control);
  background: transparent; color: var(--rcl-banner-detail); cursor: pointer;
  transition: background-color var(--dur-quick) ease, color var(--dur-quick) ease;
}
[data-rcl-banner-dismiss]::after {
  content: ""; position: absolute; inset-block-start: 50%; inset-inline-start: 50%;
  inline-size: var(--tap-target-min); block-size: var(--tap-target-min);
  transform: translate(-50%, -50%);
}
[data-rcl-banner-dismiss]:hover:not(:disabled) { background: var(--rcl-banner-action-bg); color: var(--rcl-banner-title); }
[data-rcl-banner-dismiss]:disabled { opacity: 0.5; cursor: not-allowed; }
[data-rcl-banner-dismiss] svg { inline-size: var(--icon-size-sm); block-size: var(--icon-size-sm); }

@container rcl-banner-region (max-width: 440px) {
  [data-rcl-banner] { grid-template-columns: auto minmax(0, 1fr) auto; grid-template-areas: "icon content dismiss"; }
  [data-rcl-banner]:has([data-rcl-banner-actions]) { grid-template-areas: "icon content dismiss" ". actions actions"; }
  [data-rcl-banner-action] { min-block-size: var(--tap-target-min); max-inline-size: 100%; overflow-wrap: anywhere; }
}

[data-rcl-banner-action]:focus-visible,
[data-rcl-banner-dismiss]:focus-visible,
[data-rcl-banner-more]:focus-visible { outline: var(--focus-ring-width) solid var(--color-focus-ring); outline-offset: 1px; }

/* Tone must survive a mode that discards author colour, so the glyph carries
 * the same distinction the palette does. */
@media (forced-colors: active) {
  [data-rcl-banner] { border-block-end: 1px solid CanvasText; background: Canvas; color: CanvasText; }
  [data-rcl-banner-icon], [data-rcl-banner-more] { color: CanvasText; }
  [data-rcl-banner-action] { border-color: CanvasText; }
}

@media (prefers-reduced-motion: reduce) {
  [data-rcl-banner-icon][data-spin="true"] svg { animation: none; }
  [data-rcl-banner-dismiss], [data-rcl-banner-action] { transition: none; }
}
`;
/* ─────────────────────────── Model ─────────────────────────── */

/**
 * A banner is DECLARED, not pushed.
 *
 * It exists exactly while its condition holds, and the host re-declares the
 * whole set every render. That is the difference between this and a toast, and
 * it is why the region owns no queue: there is nothing to pop, so a condition
 * cannot be silently lost, shown twice, or outlive the state that raised it.
 *
 * `onDismiss` is therefore the caller's own suppression latch — a notification
 * that the reader closed the notice — not the switch that removes it.
 */
export type BannerTone = "danger" | "warning" | "info" | "success";

export interface BannerAction {
  /** Stable key; also used to build the action's `data-testid`. */
  readonly id: string;
  readonly label: string;
  readonly onSelect: () => void;
  /** Shows a spinner and blocks re-entry. Implies `disabled`. */
  readonly busy?: boolean;
  readonly disabled?: boolean;
  readonly title?: string;
  /** Emphasised styling. At most one per banner. */
  readonly primary?: boolean;
  readonly icon?: ComponentType<{ className?: string }>;
  /** Override the derived `${banner.testId}-${action.id}`. */
  readonly testId?: string;
}

export interface BannerDescriptor {
  /** Stable identity. Duplicate ids collapse to the highest-priority instance. */
  readonly id: string;
  readonly tone: BannerTone;
  readonly title: ReactNode;
  /** Secondary line under the title. */
  readonly description?: ReactNode;
  /** Third line — typically a failed retry's error text. */
  readonly detail?: ReactNode;
  readonly actions?: readonly BannerAction[];
  /** Caller's cleanup when the reader dismisses. Does not gate the close button. */
  readonly onDismiss?: () => void;
  readonly dismissLabel?: string;
  /** Arbitration weight. Higher wins the one full-size slot. */
  readonly priority: number;
  readonly icon?: ComponentType<{ className?: string }>;
  /** Spin the icon (work in flight). */
  readonly spin?: boolean;
  /** Extra `data-*` attributes, written verbatim. */
  readonly data?: Readonly<Record<string, string>>;
  readonly testId: string;
  /** Override this condition's timing when it is noisier than its tone implies. */
  readonly damping?: Partial<BannerDamping>;
}

/**
 * Anything falsy is "this condition does not hold", so callers can inline the
 * condition (`someError && errorBanner(...)`) without a ternary. The empty
 * string is in the union because `string | null` guards produce it.
 */
export type MaybeBanner = BannerDescriptor | null | false | undefined | "" | 0;

/* ──────────────────────── Arbitration ──────────────────────── */

export interface BannerArbitration {
  readonly primary: BannerDescriptor | null;
  readonly overflow: readonly BannerDescriptor[];
  readonly active: readonly BannerDescriptor[];
}

/**
 * Decide what the chrome shows. Pure, so "do banners stack?" is answered by a
 * test rather than by looking at the running app.
 *
 *   1. Falsy entries are inactive conditions and drop out.
 *   2. Duplicate ids collapse — highest priority wins, so a condition raised
 *      from two places cannot render twice.
 *   3. Sort by priority descending; ties break on id so the order is stable
 *      across renders and does not flicker when unrelated state changes.
 *   4. The head renders in full; the tail collapses behind one summary row.
 */
export function arbitrateBanners(banners: readonly MaybeBanner[]): BannerArbitration {
  const byId = new Map<string, BannerDescriptor>();
  for (const banner of banners) {
    if (!banner) continue;
    const existing = byId.get(banner.id);
    if (existing && existing.priority >= banner.priority) continue;
    byId.set(banner.id, banner);
  }
  const active = [...byId.values()].sort(
    (a, b) => b.priority - a.priority || a.id.localeCompare(b.id),
  );
  return { primary: active[0] ?? null, overflow: active.slice(1), active };
}

/* ───────────────────────── Damping ─────────────────────────── */

/**
 * `arbitrateBanners` has no time dimension, so a source toggling its condition
 * five times a second produces five mount/unmount cycles — the region strobes
 * even though every individual render is correct.
 *
 * A region cannot fix noisy upstream state and should not try; the source is
 * where a flapping condition gets diagnosed. What the region owes its reader is
 * a *stable surface* regardless of how noisy its inputs are. That is this.
 */
export interface BannerDamping {
  /** A condition must hold continuously this long before the banner paints. */
  enterAfterMs: number;
  /** Once painted, it stays at least this long even if the condition clears. */
  minVisibleMs: number;
  /** After the condition clears, hold this long before removing. */
  exitAfterMs: number;
  /** Re-entries inside this window count toward flapping. */
  flapWindowMs: number;
  /** Re-entries tolerated before the exit hold starts widening. */
  flapThreshold: number;
  /** Geometric widening applied per re-entry past the threshold. */
  flapBackoffFactor: number;
  /** Ceiling on the widened hold, so a wedged source cannot pin a banner. */
  maxExitAfterMs: number;
  /** Once a banner holds the top slot, keep it there this long unless outranked. */
  primaryDwellMs: number;
}

/**
 * Defaults by tone, because urgency and patience trade against each other.
 *
 * A danger banner paints immediately — something is broken and the reader needs
 * to know now, so we accept the occasional flash of a fault that self-healed.
 * An info banner waits, because a progress notice that resolves in 300ms was
 * never worth a layout shift.
 */
export const DEFAULT_DAMPING: Record<BannerTone, BannerDamping> = {
  danger: {
    enterAfterMs: 0,
    minVisibleMs: 2_000,
    exitAfterMs: 250,
    flapWindowMs: 10_000,
    flapThreshold: 2,
    flapBackoffFactor: 2,
    maxExitAfterMs: 5_000,
    primaryDwellMs: 1_500,
  },
  warning: {
    enterAfterMs: 250,
    minVisibleMs: 1_500,
    exitAfterMs: 500,
    flapWindowMs: 10_000,
    flapThreshold: 2,
    flapBackoffFactor: 2,
    maxExitAfterMs: 8_000,
    primaryDwellMs: 1_500,
  },
  info: {
    enterAfterMs: 450,
    minVisibleMs: 1_200,
    exitAfterMs: 700,
    flapWindowMs: 10_000,
    flapThreshold: 2,
    flapBackoffFactor: 2,
    maxExitAfterMs: 8_000,
    primaryDwellMs: 1_500,
  },
  success: {
    enterAfterMs: 250,
    minVisibleMs: 1_500,
    exitAfterMs: 500,
    flapWindowMs: 10_000,
    flapThreshold: 2,
    flapBackoffFactor: 2,
    maxExitAfterMs: 8_000,
    primaryDwellMs: 1_500,
  },
};

/** Precedence, weakest first: tone default → region override → per-banner override. */
export function makeDampingResolver(
  regionOverride?: Partial<BannerDamping>,
): (banner: BannerDescriptor) => BannerDamping {
  return (banner) => ({ ...DEFAULT_DAMPING[banner.tone], ...regionOverride, ...banner.damping });
}

export const resolveDamping = makeDampingResolver();

/** No waiting and no holding — for tests asserting content rather than timing. */
export const INSTANT_DAMPING: Partial<BannerDamping> = {
  enterAfterMs: 0,
  minVisibleMs: 0,
  exitAfterMs: 0,
  primaryDwellMs: 0,
};

/**
 * `visible`  — painted, condition holds.
 * `pending`  — condition holds but has not outlasted `enterAfterMs`.
 * `settling` — condition cleared; held on screen until `hideAt`.
 * `dismissed`— the reader closed it; stays hidden until the condition actually
 *              clears, so dismissal is a suppression latch rather than a queue
 *              pop that the next render immediately undoes.
 */
export type BannerPhase = "pending" | "visible" | "settling" | "dismissed";

export interface TrackedBanner {
  phase: BannerPhase;
  since: number;
  enteredAt: number;
  hideAt: number;
  descriptor: BannerDescriptor;
  flaps: number;
  flapWindowStart: number;
}

export interface PresentationState {
  tracked: Map<string, TrackedBanner>;
  primaryId: string | null;
  primaryUntil: number;
}

export function createPresentationState(): PresentationState {
  return { tracked: new Map(), primaryId: null, primaryUntil: 0 };
}

export type PresentedBanner = BannerDescriptor & {
  /**
   * The condition has cleared and this banner is held only for readability.
   * Its actions are stale — acting on a condition that no longer holds is how
   * a "Retry" ends up retrying nothing — so the region renders them inert.
   */
  settling: boolean;
};

export interface ReconcileResult {
  presented: PresentedBanner[];
  /**
   * The next instant presentation could change on its own. The caller schedules
   * exactly one timer for it — no polling, no per-banner intervals. `null`
   * means the region is at rest and schedules nothing.
   */
  wakeAt: number | null;
}

function exitHoldFor(policy: BannerDamping, flaps: number): number {
  if (flaps <= policy.flapThreshold) return policy.exitAfterMs;
  const over = flaps - policy.flapThreshold;
  return Math.min(policy.maxExitAfterMs, policy.exitAfterMs * policy.flapBackoffFactor ** over);
}

function earlier(current: number | null, candidate: number): number | null {
  return current === null ? candidate : Math.min(current, candidate);
}

/**
 * Advance presentation one step. Mutates `state` — the caller's retained record
 * — and returns what should be on screen right now.
 *
 * Pure with respect to (state, active, now): calling it twice with the same
 * arguments produces the same result and the same state, so React's
 * double-invocation in development cannot double-count a flap.
 */
export function reconcileBanners(
  state: PresentationState,
  active: readonly BannerDescriptor[],
  now: number,
  policyFor: (banner: BannerDescriptor) => BannerDamping = resolveDamping,
): ReconcileResult {
  const activeById = new Map(active.map((banner) => [banner.id, banner]));
  let wakeAt: number | null = null;

  for (const banner of active) {
    const policy = policyFor(banner);
    const record = state.tracked.get(banner.id);

    if (!record) {
      const immediate = policy.enterAfterMs <= 0;
      state.tracked.set(banner.id, {
        phase: immediate ? "visible" : "pending",
        since: now,
        enteredAt: immediate ? now : 0,
        hideAt: 0,
        descriptor: banner,
        flaps: 0,
        flapWindowStart: now,
      });
      if (!immediate) wakeAt = earlier(wakeAt, now + policy.enterAfterMs);
      continue;
    }

    record.descriptor = banner; // keep content live while pending or settling

    switch (record.phase) {
      case "pending":
        if (now - record.since >= policy.enterAfterMs) {
          record.phase = "visible";
          record.since = now;
          record.enteredAt = now;
        } else {
          wakeAt = earlier(wakeAt, record.since + policy.enterAfterMs);
        }
        break;
      case "settling": {
        // The condition came back before the hold expired. The banner never
        // left the screen, so this is not a new appearance — but it IS the
        // signature of a flapping source, and it widens the next hold.
        if (now - record.flapWindowStart > policy.flapWindowMs) {
          record.flaps = 0;
          record.flapWindowStart = now;
        }
        record.flaps += 1;
        record.phase = "visible";
        record.since = now;
        break;
      }
      case "visible":
      case "dismissed":
        break;
    }
  }

  for (const [id, record] of [...state.tracked]) {
    if (activeById.has(id)) continue;
    const policy = policyFor(record.descriptor);
    switch (record.phase) {
      case "pending":
        // Never painted, and now it never will. This removes most flicker
        // outright: the reader is not shown a condition that did not outlast
        // their reaction time.
        state.tracked.delete(id);
        break;
      case "dismissed":
        state.tracked.delete(id); // the latch held until the condition cleared
        break;
      case "visible":
        record.phase = "settling";
        record.since = now;
        record.hideAt = Math.max(
          now + exitHoldFor(policy, record.flaps),
          record.enteredAt + policy.minVisibleMs,
        );
        wakeAt = earlier(wakeAt, record.hideAt);
        break;
      case "settling":
        if (now >= record.hideAt) state.tracked.delete(id);
        else wakeAt = earlier(wakeAt, record.hideAt);
        break;
    }
  }

  const visible: PresentedBanner[] = [];
  for (const [id, record] of state.tracked) {
    if (record.phase === "pending" || record.phase === "dismissed") continue;
    visible.push({ ...record.descriptor, id, settling: record.phase === "settling" });
  }
  visible.sort((a, b) => b.priority - a.priority || a.id.localeCompare(b.id));

  // Primary dwell: hold the top slot against equal-or-lower-rank churn, but
  // never against something genuinely more urgent.
  let primaryIndex = 0;
  if (state.primaryId !== null && now < state.primaryUntil) {
    const heldIndex = visible.findIndex((banner) => banner.id === state.primaryId);
    const contender = visible[0];
    const held = heldIndex > 0 ? visible[heldIndex] : undefined;
    if (held && contender && contender.priority <= held.priority) primaryIndex = heldIndex;
  }

  const primary = visible[primaryIndex];
  if (!primary) {
    state.primaryId = null;
    state.primaryUntil = 0;
  } else {
    if (primary.id !== state.primaryId) {
      state.primaryId = primary.id;
      state.primaryUntil = now + policyFor(primary).primaryDwellMs;
    }
    if (visible.length > 1) wakeAt = earlier(wakeAt, state.primaryUntil);
    if (primaryIndex > 0) {
      visible.splice(primaryIndex, 1);
      visible.unshift(primary);
    }
  }

  return { presented: visible, wakeAt };
}

/**
 * Mark a banner dismissed by the reader. It hides immediately — no minimum
 * visible time applies to something the reader explicitly closed — and stays
 * hidden until its condition clears, so a caller whose suppression latch lags
 * by a render does not see the banner flash back.
 */
export function dismissBanner(state: PresentationState, id: string): boolean {
  const record = state.tracked.get(id);
  if (!record || record.phase === "dismissed") return false;
  record.phase = "dismissed";
  if (state.primaryId === id) {
    state.primaryId = null;
    state.primaryUntil = 0;
  }
  return true;
}

/* ──────────────────────── Presentation ─────────────────────── */

export interface BannerPresentation {
  readonly presented: readonly PresentedBanner[];
  readonly dismiss: (id: string) => void;
}

/**
 * Turn "which conditions hold this render" into "what the reader sees", with
 * the flicker damped out.
 *
 *   • Presence lives in a ref and advances only inside an effect, so render
 *     stays pure and React's development double-render cannot double-count.
 *   • The reconciler reports the single next instant presentation could change,
 *     and this hook holds exactly ONE timer for it. A region at rest schedules
 *     nothing.
 *   • Re-rendering is driven by a change in the presented *set*, not by the
 *     descriptors, which are rebuilt every render by design. Content updates on
 *     an already-visible banner flow through without scheduling anything.
 */
export function useBannerPresentation(
  banners: readonly MaybeBanner[],
  damping?: Partial<BannerDamping>,
): BannerPresentation {
  const stateRef = useRef(createPresentationState());
  const policyFor = useMemo(() => makeDampingResolver(damping), [damping]);
  const [, bump] = useReducer((count: number) => count + 1, 0);
  const timerRef = useRef<ReturnType<typeof setTimeout> | null>(null);
  const scheduledForRef = useRef<number | null>(null);
  const orderRef = useRef<string[]>([]);
  const settlingRef = useRef<string[]>([]);

  const { active } = arbitrateBanners(banners);
  const activeById = useMemo(() => new Map(active.map((banner) => [banner.id, banner])), [active]);

  useEffect(() => {
    const now = Date.now();
    const { presented, wakeAt } = reconcileBanners(stateRef.current, active, now, policyFor);

    const order = presented.map((banner) => banner.id);
    const settling = presented.filter((banner) => banner.settling).map((banner) => banner.id);
    const changed =
      order.join(" ") !== orderRef.current.join(" ") ||
      settling.join(" ") !== settlingRef.current.join(" ");
    orderRef.current = order;
    settlingRef.current = settling;

    if (wakeAt === null) {
      if (timerRef.current) clearTimeout(timerRef.current);
      timerRef.current = null;
      scheduledForRef.current = null;
    } else if (scheduledForRef.current !== wakeAt) {
      if (timerRef.current) clearTimeout(timerRef.current);
      scheduledForRef.current = wakeAt;
      timerRef.current = setTimeout(
        () => {
          timerRef.current = null;
          scheduledForRef.current = null;
          bump();
        },
        Math.max(0, wakeAt - now),
      );
    }

    if (changed) bump();
  });

  useEffect(
    () => () => {
      if (timerRef.current) clearTimeout(timerRef.current);
      timerRef.current = null;
    },
    [],
  );

  const dismiss = useCallback((id: string) => {
    if (dismissBanner(stateRef.current, id)) bump();
  }, []);

  const presented = orderRef.current.flatMap<PresentedBanner>((id) => {
    const descriptor = activeById.get(id) ?? stateRef.current.tracked.get(id)?.descriptor;
    if (!descriptor) return [];
    return [{ ...descriptor, id, settling: settlingRef.current.includes(id) }];
  });

  return { presented, dismiss };
}

/* ───────────────────────── Chrome ──────────────────────────── */

/**
 * Fallback status-bar colours, used only until the rendered banner can be
 * measured (and on a host where measurement fails).
 *
 * These are NOT the source of truth. An earlier version kept a hand-maintained
 * colour per tone here and let it stand alone, and it silently disagreed with
 * the palette the banner actually painted — the notch showed a different blue
 * than the notice under it. A parallel colour list next to a token-derived
 * palette will always drift; the only stable answer is to read what the banner
 * really is. Keep these in step with the `color-mix` in `styles.ts` anyway, so
 * the pre-measure frame is close rather than wrong.
 */
export const BANNER_CHROME: Record<BannerTone, ChromeContribution> = {
  danger: { statusColor: "rgb(52, 26, 41)" },
  warning: { statusColor: "rgb(45, 34, 36)" },
  info: { statusColor: "rgb(15, 49, 76)" },
  success: { statusColor: "rgb(16, 42, 45)" },
};

type Rgba = readonly [number, number, number, number];

/**
 * Two serialisations, because browsers use both. A plain background computes to
 * `rgb()`/`rgba()`, but a `color-mix()` result computes to `color(srgb r g b)`
 * with 0–1 components. Comparing those two as strings says "different colour"
 * for two identical colours, so everything is parsed to one representation
 * before anything is compared or composited.
 */
function parseColor(value: string): Rgba | null {
  const text = value.trim();

  const srgb = /^color\(\s*srgb\s+([^)]+)\)$/.exec(text);
  if (srgb) {
    const body = srgb[1];
    if (body === undefined) return null;
    const parts = body
      .split(/[\s/]+/)
      .filter(Boolean)
      .map(Number);
    const [red, green, blue, parsedAlpha] = parts;
    if (
      red === undefined ||
      green === undefined ||
      blue === undefined ||
      [red, green, blue].some(Number.isNaN)
    )
      return null;
    const alpha = parsedAlpha !== undefined && !Number.isNaN(parsedAlpha) ? parsedAlpha : 1;
    return [red * 255, green * 255, blue * 255, alpha];
  }

  const legacy = /^rgba?\(([^)]+)\)$/.exec(text);
  if (legacy) {
    const body = legacy[1];
    if (body === undefined) return null;
    const parts = body
      .split(/[\s,/]+/)
      .filter(Boolean)
      .map(Number);
    const [red, green, blue, parsedAlpha] = parts;
    if (
      red === undefined ||
      green === undefined ||
      blue === undefined ||
      [red, green, blue].some(Number.isNaN)
    )
      return null;
    const alpha = parsedAlpha !== undefined && !Number.isNaN(parsedAlpha) ? parsedAlpha : 1;
    return [red, green, blue, alpha];
  }

  return null;
}

/**
 * The colour this element actually resolves to on screen, flattened to opaque.
 *
 * The OS status bar cannot composite: `<meta name="theme-color">` renders alpha
 * against black, and the safe-area strip sits over page background the notice
 * itself does not share. So a translucent banner has to be composited here,
 * against the same ancestors the reader is seeing it against, or the notch and
 * the notice come out different shades of the same colour.
 *
 * Returns `null` when no opaque ancestor exists, which is the one case where a
 * caller genuinely cannot know what the reader sees.
 *
 * Exported because a host mirroring this chrome into a native shell needs the
 * same answer, and because comparing two surfaces is only meaningful when both
 * go through one normaliser.
 */
export function renderedBackgroundOf(element: Element): string | null {
  const layers: Rgba[] = [];
  let node: Element | null = element;
  while (node) {
    const color = parseColor(getComputedStyle(node).backgroundColor);
    if (color && color[3] > 0) {
      layers.push(color);
      if (color[3] >= 1) break;
    }
    node = node.parentElement;
  }
  const backdrop = layers[layers.length - 1];
  if (!backdrop || backdrop[3] < 1) return null;

  let [r, g, b] = backdrop;
  for (let index = layers.length - 2; index >= 0; index -= 1) {
    const layer = layers[index];
    if (!layer) continue;
    const [fr, fg, fb, fa] = layer;
    r = fa * fr + (1 - fa) * r;
    g = fa * fg + (1 - fa) * g;
    b = fa * fb + (1 - fa) * b;
  }
  return `rgb(${Math.round(r)}, ${Math.round(g)}, ${Math.round(b)})`;
}

/* ────────────────────────── Glyphs ─────────────────────────── */

/**
 * Inline rather than drawn from `IconRegistry`, which carries no status
 * glyphs. Forcing the ones it has produces the mapping `Alert` currently ships
 * — a plus sign for "warning" — which is worse than an inline path. Tone is
 * also carried by shape here, not colour alone, which is what keeps the
 * distinction alive under forced-colors.
 */
function ToneGlyph({ tone }: { tone: BannerTone }) {
  const common = {
    viewBox: "0 0 24 24",
    fill: "none",
    stroke: "currentColor",
    strokeWidth: 2,
    strokeLinecap: "round" as const,
    strokeLinejoin: "round" as const,
    "aria-hidden": true,
  };
  if (tone === "danger" || tone === "warning") {
    return (
      <svg {...common}>
        <path d="M10.3 3.9 1.8 18a2 2 0 0 0 1.7 3h17a2 2 0 0 0 1.7-3L13.7 3.9a2 2 0 0 0-3.4 0Z" />
        <path d="M12 9v4" />
        <path d="M12 17h.01" />
      </svg>
    );
  }
  if (tone === "success") {
    return (
      <svg {...common}>
        <circle cx="12" cy="12" r="10" />
        <path d="m9 12 2 2 4-4" />
      </svg>
    );
  }
  return (
    <svg {...common}>
      <circle cx="12" cy="12" r="10" />
      <path d="M12 16v-4" />
      <path d="M12 8h.01" />
    </svg>
  );
}

function CloseGlyph() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M18 6 6 18" />
      <path d="m6 6 12 12" />
    </svg>
  );
}

function ChevronGlyph({ up }: { up: boolean }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
    >
      <path d={up ? "m18 15-6-6-6 6" : "m6 9 6 6 6-6"} />
    </svg>
  );
}

function SpinnerGlyph() {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth={2}
      strokeLinecap="round"
      aria-hidden="true"
    >
      <path d="M21 12a9 9 0 1 1-6.219-8.56" />
    </svg>
  );
}

/* ────────────────────────── Surfaces ───────────────────────── */

const TONE_ROLE: Record<BannerTone, "alert" | "status"> = {
  danger: "alert",
  warning: "status",
  info: "status",
  success: "status",
};

const TONE_LIVE: Record<BannerTone, "assertive" | "polite"> = {
  danger: "assertive",
  warning: "polite",
  info: "polite",
  success: "polite",
};

export interface BannerProps {
  readonly banner: PresentedBanner;
  /** Rendered inside the region's collapsed list — slightly tighter. */
  readonly compact?: boolean;
  /** Inline region overflow control beside the primary notice title. */
  readonly titleAdornment?: ReactNode;
  /** Region-level dismissal: hides now, stays hidden until the condition clears. */
  readonly onDismiss?: (id: string) => void;
  readonly className?: string;
  readonly style?: CSSProperties;
}

/**
 * The one visual base every notice renders through.
 *
 * `role` and `aria-live` are derived from tone rather than chosen per banner,
 * which is what stops an urgent notice shipping as a silent `<div>`.
 */
export const Banner = withClassName(function Banner({
  banner,
  compact = false,
  titleAdornment,
  onDismiss,
  className,
  style,
}: BannerProps) {
  const strings = useStrings();
  const Icon = banner.icon;
  const dismissLabel = banner.dismissLabel ?? strings("banner.dismiss", "Dismiss");
  // A settling banner's condition has already cleared; it is on screen only so
  // the reader can finish reading it. Its actions would operate on state that
  // no longer exists, so they are inert for the hold.
  const inert = banner.settling;
  // Closing a banner out from under work it started would strand that work, so
  // the close button waits for the action rather than disappearing. Withdrawing
  // it would change the control's footprint mid-action.
  const busy = banner.actions?.some((action) => action.busy) ?? false;

  return (
    <div
      data-rcl-banner
      data-rcl-inline-alignment=""
      data-tone={banner.tone}
      data-compact={compact ? "true" : undefined}
      data-settling={banner.settling ? "true" : undefined}
      data-testid={banner.testId}
      role={TONE_ROLE[banner.tone]}
      aria-live={TONE_LIVE[banner.tone]}
      className={className}
      style={style}
      {...banner.data}
    >
      <span
        data-rcl-banner-icon
        data-control-slot="icon"
        data-spin={banner.spin ? "true" : undefined}
      >
        {Icon ? <Icon /> : <ToneGlyph tone={banner.tone} />}
      </span>

      <div data-rcl-banner-content>
        <div data-rcl-banner-title-row>
          <span data-rcl-banner-title data-control-slot="label">
            {banner.title}
          </span>
          {titleAdornment}
        </div>
        {banner.description ? <span data-rcl-banner-description>{banner.description}</span> : null}
        {banner.detail ? (
          <div data-rcl-banner-detail data-testid={`${banner.testId}-detail`}>
            {banner.detail}
          </div>
        ) : null}
      </div>

      {banner.actions?.length ? (
        <div data-rcl-banner-actions>
          {banner.actions.map((action) => {
            const ActionIcon = action.icon;
            return (
              <button
                key={action.id}
                type="button"
                data-rcl-banner-action
                data-primary={action.primary ? "true" : undefined}
                data-testid={action.testId ?? `${banner.testId}-${action.id}`}
                onClick={action.onSelect}
                disabled={inert || action.disabled || action.busy}
                title={action.title}
              >
                {action.busy ? <SpinnerGlyph /> : ActionIcon ? <ActionIcon /> : null}
                <span>{action.label}</span>
              </button>
            );
          })}
        </div>
      ) : null}

      {/*
        Every banner closes. A banner is by definition a non-blocking notice,
        and one the reader cannot remove is just a broken banner — a condition
        that genuinely must be acknowledged before work continues wants a
        dialog, not a strip of chrome.

        Unconditional is safe because the region owns dismissal: it hides the
        banner and keeps it hidden until the condition actually clears, so
        nothing is permanently silenced and a recurrence is shown again.
      */}
      <button
        type="button"
        data-rcl-banner-dismiss
        data-testid={`${banner.testId}-dismiss`}
        disabled={inert || busy}
        onClick={() => {
          // Hide here first, so the reader gets an immediate response even if
          // the caller's own suppression latch needs a render to catch up.
          onDismiss?.(banner.id);
          banner.onDismiss?.();
        }}
        title={dismissLabel}
        aria-label={dismissLabel}
      >
        <CloseGlyph />
      </button>
    </div>
  );
});

export interface BannerRegionProps {
  /** Every possible notice; falsy entries are inactive conditions. */
  readonly banners: readonly MaybeBanner[];
  /** Region-wide timing, merged over the per-tone defaults. */
  readonly damping?: Partial<BannerDamping>;
  /** Accessible name for the region landmark. */
  readonly ariaLabel?: string;
  /**
   * Label for the collapsed-overflow toggle.
   *
   * The built-in default concatenates a count with a phrase, which is correct
   * in English and wrong in any language that orders or inflects them
   * differently. `useStrings` has no interpolation, so a host with real
   * pluralisation should render the string itself rather than accept that.
   */
  readonly overflowLabel?: (count: number, expanded: boolean) => ReactNode;
  /**
   * Tint the OS status bar to match the banner on top. Pass `false` for a
   * region that is not pinned to the top of the viewport — tinting the notch
   * from a notice halfway down the page would be a lie.
   */
  readonly tintStatusBar?: boolean;
  /** Override the per-tone status-bar colours with the host's own palette. */
  readonly chromeForTone?: Partial<Record<BannerTone, ChromeContribution>>;
  /** Where this region sits among other status-bar contributors. */
  readonly chromePriority?: number;
  readonly testId?: string;
  readonly className?: string;
  readonly style?: CSSProperties;
}

/**
 * The single arbitrated home for application-level notices.
 *
 * Renders the highest-priority banner in full and collapses the rest behind one
 * summary row, so N simultaneous conditions cost one banner's height plus a
 * line instead of N banners shoving the content down. The region's own height
 * is capped and scrolls internally, so an unexpected pile-up can never push the
 * application off-screen.
 *
 * It is also the ONE owner of the banner's status-bar appearance, and it
 * publishes the *presented* tone — the one the reader can actually see, after
 * damping and after dismissal. Nothing else may derive that from the raw
 * descriptor list: a condition outlives the reader dismissing its notice, so a
 * second reader leaves the status bar tinted for a banner that is gone.
 */
export const BannerRegion = withClassName(function BannerRegion({
  banners,
  damping,
  ariaLabel,
  overflowLabel,
  tintStatusBar = true,
  chromeForTone,
  chromePriority = 0,
  testId,
  className,
  style,
}: BannerRegionProps) {
  const strings = useStrings();
  const [expanded, setExpanded] = useState(false);
  const { presented, dismiss } = useBannerPresentation(banners, damping);

  const primary = presented[0];
  const overflow = presented.slice(1);
  const tone = primary?.tone ?? null;

  // Read the colour the banner actually rendered as, rather than looking it up
  // in a table. The palette is token-derived, so a host can retheme it and a
  // table would not know — which is how the notch ended up a different blue
  // than the notice it was supposed to match.
  //
  // Measured twice on purpose. The layout pass catches the common case before
  // the browser paints, so there is no flash of the fallback. But on the first
  // commit the banner's own stylesheet may not have applied yet: the element is
  // still transparent, no ancestor is opaque, and the measurement legitimately
  // returns null. Without the post-paint pass the fallback would then be
  // published permanently — which is exactly the drift this is here to prevent,
  // arriving through the back door.
  const regionRef = useRef<HTMLDivElement | null>(null);
  const [rendered, setRendered] = useState<string | null>(null);
  const measure = useCallback((): boolean => {
    if (!tintStatusBar || !tone) {
      setRendered(null);
      return true;
    }
    const banner = regionRef.current?.querySelector("[data-rcl-banner]");
    const next = banner ? renderedBackgroundOf(banner) : null;
    // Only ever write a real reading. A transient unresolvable frame must not
    // un-publish a colour that was already correct.
    if (next) setRendered(next);
    return next !== null;
  }, [tintStatusBar, tone]);

  useLayoutEffect(() => {
    measure();
  }, [measure, primary?.id]);
  useEffect(() => {
    if (measure()) return;
    // The computed background is not always resolvable on the first frames:
    // until every custom property the `color-mix` references has been applied,
    // the value comes back as an unresolved function rather than a colour, and
    // there is no event that announces it. Retry a few times, then live with
    // the fallback — an approximate notch for one frame is recoverable, and
    // publishing a wrong colour forever is what this whole path exists to stop.
    const timers = [50, 150, 400].map((delay) => window.setTimeout(measure, delay));
    return () => {
      timers.forEach((timer) => {
        window.clearTimeout(timer);
      });
    };
  }, [measure, primary?.id]);

  // An explicit host palette outranks measurement — a host that says what its
  // chrome should be is stating intent, not guessing. Measurement outranks the
  // built-in table, which exists only for the frame before measuring.
  const explicitChrome = tone ? chromeForTone?.[tone] : undefined;
  useChromeContribution(
    !tintStatusBar || !tone
      ? null
      : (explicitChrome ?? (rendered ? { statusColor: rendered } : BANNER_CHROME[tone])),
    { priority: chromePriority },
  );

  // Collapse again once the pile-up clears, so the next one starts closed.
  useEffect(() => {
    if (overflow.length === 0 && expanded) setExpanded(false);
  }, [overflow.length, expanded]);

  if (!primary) return null;

  return (
    <div
      ref={regionRef}
      data-rcl-banner-region
      // Observability: what this region published to the status bar. Reading it
      // back is otherwise only possible through a global service, which makes a
      // colour disagreement hard to see and harder to test.
      data-rcl-banner-chrome={rendered ?? "unmeasured"}
      data-testid={testId}
      role="region"
      aria-label={ariaLabel ?? strings("banner.regionLabel", "Notices")}
      className={className}
      style={style}
    >
      <StyleSheet libraryId="react-component-library:Banner" version="1.0.19" css={bannerStyles} />
      <Banner
        banner={primary}
        onDismiss={dismiss}
        titleAdornment={
          overflow.length > 0 ? (
            <button
              type="button"
              data-rcl-banner-more
              data-testid={testId ? `${testId}-overflow-toggle` : undefined}
              aria-expanded={expanded}
              onClick={() => setExpanded((open) => !open)}
            >
              {overflowLabel
                ? overflowLabel(overflow.length, expanded)
                : expanded
                  ? strings("banner.showLess", "Show less")
                  : `+${overflow.length} ${strings("banner.moreNotices", "more notices")}`}
              <ChevronGlyph up={expanded} />
            </button>
          ) : undefined
        }
      />

      {overflow.length > 0 ? (
        <>
          {expanded
            ? overflow.map((banner) => (
                <Banner key={banner.id} banner={banner} onDismiss={dismiss} compact />
              ))
            : null}
        </>
      ) : null}
    </div>
  );
});
