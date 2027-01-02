import { useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { Clock3, ImageOff, Images } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Pressable } from "@vrooli/react-component-library/Pressable/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Slider } from "@vrooli/react-component-library/Slider/1";
import { useTranslation } from "react-i18next";
import { strings } from "../../consts/strings";
import { requireSuccessfulResponse } from "../../lib/errors";

export interface ScreenshotCheckpoint {
  id: string;
  agent_run_id: string;
  control_id?: string;
  actor_label?: string;
  actor_session_id?: string;
  action: string;
  captured_at: string;
  width: number;
  height: number;
  availability: "available" | "unavailable" | "withheld";
}

interface TargetScreenshotHistoryProps {
  targetId: string;
  selected: ScreenshotCheckpoint | undefined;
  onSelect: (checkpoint: ScreenshotCheckpoint | undefined) => void;
  request: (targetId: string, checkpointId: string | undefined, signal: AbortSignal) => Promise<Response>;
  liveStatus?: "offline" | "screen off" | "locked" | "unavailable";
  activeRunId?: string;
  canOpenConversation?: (sessionId: string) => boolean;
  onOpenConversation?: (sessionId: string) => void;
  conversationNavigationDisabled?: boolean;
  compact?: boolean;
  overlay?: {
    open: boolean;
    onClose: () => void;
    returnFocusRef: RefObject<HTMLElement>;
  };
}

const actions: Record<string, string> = {
  attach: strings.targetScreenshotHistory.action.agentConnected,
  attached: strings.targetScreenshotHistory.action.agentConnected,
  navigate: strings.targetScreenshotHistory.action.navigation,
  click: strings.targetScreenshotHistory.action.click,
  input: strings.targetScreenshotHistory.action.textEntry,
  scroll: strings.targetScreenshotHistory.action.scroll,
  tap: strings.targetScreenshotHistory.action.tap,
};
const actionLabel = (action: string, t: (key: string, options?: Record<string, unknown>) => string) =>
  t(actions[action] ?? strings.targetScreenshotHistory.action.screenshot);
const activityTime = (value: string, t: (key: string) => string, formatter: Intl.DateTimeFormat) => {
  const stamp = new Date(value);
  return Number.isNaN(stamp.getTime()) ? t(strings.targetScreenshotHistory.timeUnknown) : formatter.format(stamp);
};
const agentRun = (id: string) => id.length > 8 ? `${id.slice(0, 8)}…` : id;
const actorLabel = (checkpoint: ScreenshotCheckpoint, t: (key: string, options?: Record<string, unknown>) => string) =>
  checkpoint.actor_label || (checkpoint.agent_run_id
    ? t(strings.targetScreenshotHistory.actor.agentRun, { id: agentRun(checkpoint.agent_run_id) })
    : t(strings.targetScreenshotHistory.actor.agent));
const availabilityLabel = (checkpoint: ScreenshotCheckpoint, t: (key: string) => string) =>
  checkpoint.availability === "withheld" ? t(strings.targetScreenshotHistory.status.withheld) :
  checkpoint.availability === "unavailable" ? t(strings.targetScreenshotHistory.status.unavailable) : "";
const describeCheckpoint = (checkpoint: ScreenshotCheckpoint, status: string,
  t: (key: string, options?: Record<string, unknown>) => string, formatter: Intl.DateTimeFormat) => [
  actionLabel(checkpoint.action, t), status,
  actorLabel(checkpoint, t),
  activityTime(checkpoint.captured_at, t, formatter),
].filter(Boolean).join(" · ");

type ScreenshotTurn = [ScreenshotCheckpoint, ...ScreenshotCheckpoint[]];

function groupCheckpoints(checkpoints: readonly ScreenshotCheckpoint[]) {
  const turns: ScreenshotTurn[] = [];
  for (const checkpoint of checkpoints) {
    const turn = turns.at(-1);
    const previous = turn?.at(-1);
    // Device history exposes an attach checkpoint and browser history also
    // exposes the confirmed control ID. One run can take more than one turn.
    if (!turn || !previous || checkpoint.agent_run_id !== previous.agent_run_id ||
        (checkpoint.control_id && previous.control_id && checkpoint.control_id !== previous.control_id) ||
        checkpoint.action === "attach" || checkpoint.action === "attached") {
      turns.push([checkpoint]);
    } else {
      turn.push(checkpoint);
    }
  }
  return turns;
}

function revealCheckpoint(track: HTMLDivElement | null, tile: HTMLButtonElement | null) {
  if (!track || !tile) return;
  const frame = tile.getBoundingClientRect();
  const bounds = track.getBoundingClientRect();
  const turn = tile.closest('[role="group"]');
  if (turn?.querySelector("[data-checkpoint-id]") === tile && (frame.left < bounds.left || frame.right > bounds.right)) {
    track.scrollLeft += turn.getBoundingClientRect().left - bounds.left;
  } else if (frame.left < bounds.left) {
    track.scrollLeft += frame.left - bounds.left;
  } else if (frame.right > bounds.right) {
    track.scrollLeft += frame.right - bounds.right;
  }
}

interface CheckpointImage {
  controller: AbortController;
  src?: string;
  error?: string;
}

function useCheckpointImages(targetId: string, request: TargetScreenshotHistoryProps["request"], wanted: ReadonlySet<string>) {
  const resources = useRef(new Map<string, CheckpointImage>());
  const [images, setImages] = useState<ReadonlyMap<string, CheckpointImage>>(() => new Map());

  useEffect(() => {
    const active = resources.current;
    return () => {
      for (const image of active.values()) {
        image.controller.abort();
        if (image.src) URL.revokeObjectURL(image.src);
      }
      active.clear();
    };
  }, [request, targetId]);

  useEffect(() => {
    const active = resources.current;
    let removed = false;
    for (const [id, image] of active) {
      if (wanted.has(id)) continue;
      image.controller.abort();
      if (image.src) URL.revokeObjectURL(image.src);
      active.delete(id);
      removed = true;
    }
    if (removed) setImages(new Map(active));

    // A thumbnail and the review share one protected image. Only in-view tiles
    // and the selected frame hold an image, even when many checkpoints survive.
    for (const id of wanted) {
      if (active.has(id)) continue;
      const controller = new AbortController();
      active.set(id, { controller });
      const finish = (result: Omit<CheckpointImage, "controller">) => {
        active.set(id, { controller, ...result });
        setImages(new Map(active));
      };
      void (async () => {
        try {
          const response = await request(targetId, id, controller.signal);
          if (controller.signal.aborted) return;
          if (response.status === 404) {
            finish({ error: strings.targetScreenshotHistory.error.screenshotUnavailable });
            return;
          }
          const blob = await (await requireSuccessfulResponse(response, "Screenshot history image is unavailable")).blob();
          if (!controller.signal.aborted) finish({ src: URL.createObjectURL(blob) });
        } catch {
          if (!controller.signal.aborted) finish({ error: strings.targetScreenshotHistory.error.screenshotCouldNotOpen });
        }
      })();
    }
  }, [request, targetId, wanted]);

  function handleImageError(id: string, src: string) {
    const active = resources.current;
    const image = active.get(id);
    if (!image || image.src !== src) return;
    URL.revokeObjectURL(src);
    active.set(id, { controller: image.controller, error: strings.targetScreenshotHistory.error.screenshotCouldNotDisplay });
    setImages(new Map(active));
  }

  return { images, handleImageError };
}

export function TargetScreenshotHistory({
  targetId, selected, onSelect, request, liveStatus, activeRunId,
  canOpenConversation, onOpenConversation, conversationNavigationDisabled, compact = false, overlay,
}: TargetScreenshotHistoryProps) {
  const { t: translateRaw, i18n } = useTranslation();
  const t = translateRaw as (key: string, options?: Record<string, unknown>) => string;
  const [timeFormatter, dateTimeFormatter] = useMemo(() => {
    const locale = i18n.resolvedLanguage || undefined;
    return [
      new Intl.DateTimeFormat(locale, { timeStyle: "short" }),
      new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeStyle: "medium" }),
    ];
  }, [i18n.resolvedLanguage]);
  const [checkpoints, setCheckpoints] = useState<ScreenshotCheckpoint[]>();
  const [historyOpen, setHistoryOpen] = useState(false);
  const [expandedCheckpoint, setExpandedCheckpoint] = useState<string>();
  const [indexError, setIndexError] = useState(false);
  const [denied, setDenied] = useState(false);
  const [visibleIds, setVisibleIds] = useState<ReadonlySet<string>>(() => new Set());
  const [strip, setStrip] = useState<HTMLDivElement | null>(null);
  const live = useRef<HTMLButtonElement>(null);
  const timeline = useRef<HTMLElement>(null);
  const turnPicker = useRef<HTMLDivElement>(null);
  const review = useRef<HTMLElement>(null);
  const selectedTile = useRef<HTMLButtonElement>(null);
  const selectedId = selected?.id;
  const collapsed = !overlay && compact && !historyOpen && !selectedId;
  const timelineVisible = overlay ? overlay.open : !collapsed;
  const retained = checkpoints?.find((entry) => entry.id === selectedId);
  const reviewed = retained ?? selected;
  const sourceConversation = retained?.actor_session_id;
  const openSource = sourceConversation && onOpenConversation && canOpenConversation?.(sourceConversation)
    ? () => onOpenConversation(sourceConversation)
    : undefined;
  const latestId = checkpoints?.at(-1)?.id;
  const turns = useMemo(() => groupCheckpoints(checkpoints ?? []), [checkpoints]);
  const turnOptions = useMemo(() => turns.map(([first]) => ({
    value: first.id,
    label: `${actorLabel(first, t)} · ${activityTime(first.captured_at, t, dateTimeFormatter)}`,
  })), [turns, t, dateTimeFormatter]);
  const showTurns = turns.length > 1;
  const expired = Boolean(selectedId && checkpoints && !retained);
  const liveStatusLabel = liveStatus === "offline" ? t(strings.workspaceTargetPicker.status.offline) :
    liveStatus === "screen off" ? t(strings.workspaceTargetPicker.status.screenOff) :
    liveStatus === "locked" ? t(strings.targetScreenshotHistory.status.locked) :
    liveStatus === "unavailable" ? t(strings.targetScreenshotHistory.status.unavailable) : undefined;
  const liveLabel = liveStatusLabel
    ? t(strings.targetScreenshotHistory.liveWithStatus, { status: liveStatusLabel })
    : t(strings.targetScreenshotHistory.live);
  const wanted = useMemo(() => {
    const ids = new Set<string>();
    if (denied || !timelineVisible) return ids;
    for (const entry of checkpoints ?? []) {
      if (entry.availability === "available" && visibleIds.has(entry.id)) ids.add(entry.id);
    }
    if (reviewed?.availability === "available" && !expired) ids.add(reviewed.id);
    return ids;
  }, [checkpoints, denied, expired, reviewed, timelineVisible, visibleIds]);
  const { images, handleImageError } = useCheckpointImages(targetId, request, wanted);
  const currentPreview = selectedId && wanted.has(selectedId) ? images.get(selectedId) : undefined;

  useEffect(() => {
    if (timelineVisible && !selectedId && strip) strip.scrollLeft = strip.scrollWidth;
  }, [latestId, selectedId, strip, timelineVisible]);

  useEffect(() => {
    if (timelineVisible) revealCheckpoint(strip, selectedTile.current);
  }, [selectedId, showTurns, strip, timelineVisible]);

  useEffect(() => {
    if (!timelineVisible || !checkpoints?.length || !strip || typeof IntersectionObserver === "undefined") return;
    const observer = new IntersectionObserver((entries) => {
      setVisibleIds((previous) => {
        const next = new Set(previous);
        for (const { isIntersecting, target } of entries) {
          const id = target.getAttribute("data-checkpoint-id");
          if (!id) continue;
          if (isIntersecting) next.add(id);
          else next.delete(id);
        }
        return next;
      });
    }, { root: strip });
    for (const tile of strip.querySelectorAll("[data-checkpoint-id]")) observer.observe(tile);
    return () => observer.disconnect();
  }, [checkpoints, strip, timelineVisible]);

  useEffect(() => {
    const controller = new AbortController();
    let next: number;
    let previousIndex: string | undefined;
    const restoreFocus = (entries: ScreenshotCheckpoint[], accessDenied = false) => {
      const focused = document.activeElement;
      const focusedId = timeline.current?.contains(focused) ? focused?.getAttribute("data-checkpoint-id") : undefined;
      if ((focusedId && !entries.some((entry) => entry.id === focusedId)) ||
          (!entries.length && timeline.current?.contains(focused) && focused?.matches("input[type=range]")) ||
          (turnPicker.current?.contains(focused) && groupCheckpoints(entries).length < 2) ||
          (accessDenied && review.current?.contains(focused))) live.current?.focus();
    };
    const refresh = async () => {
      try {
        const response = await request(targetId, undefined, controller.signal);
        if (response.status === 401 || response.status === 403 || response.status === 404) {
          if (!controller.signal.aborted) {
            restoreFocus([], true);
            previousIndex = undefined;
            setDenied(true);
            setCheckpoints([]);
            setVisibleIds(new Set());
          }
          return;
        }
        const index = await (await requireSuccessfulResponse(response, "Screenshot history is unavailable")).text();
        if (controller.signal.aborted) return;
        setIndexError(false);
        if (index === previousIndex) return;
        const { checkpoints: entries } = JSON.parse(index) as { checkpoints: ScreenshotCheckpoint[] };
        const nextEntries = entries ?? [];
        previousIndex = index;
        restoreFocus(nextEntries);
        setCheckpoints(nextEntries);
        setDenied(false);
        setVisibleIds((ids) => new Set(nextEntries.filter(({ id }) => ids.has(id)).map(({ id }) => id)));
      } catch {
        if (!controller.signal.aborted) setIndexError(true);
      } finally {
        if (!controller.signal.aborted) next = window.setTimeout(() => { void refresh(); }, 2_000);
      }
    };
    void refresh();
    return () => {
      controller.abort();
      window.clearTimeout(next);
    };
  }, [targetId, request]);

  const selectedIndex = checkpoints?.findIndex((entry) => entry.id === selectedId) ?? -1;
  const historySize = checkpoints?.length ?? 0;
  const emptyMessage = denied || indexError ? strings.targetScreenshotHistory.empty.historyUnavailable : checkpoints ?
    strings.targetScreenshotHistory.empty.agentScreenshots : strings.targetScreenshotHistory.empty.loading;
  const latestCapture = activeRunId && !liveStatus && !denied ? checkpoints?.filter(
    (entry) => entry.agent_run_id === activeRunId && entry.availability === "available",
  ).at(-1) : undefined;
  const lastCapture = latestCapture && <span className="text-xs font-normal text-wc-text-secondary">
    {t(strings.targetScreenshotHistory.lastCapture)} <time dateTime={latestCapture.captured_at}>{activityTime(latestCapture.captured_at, t, timeFormatter)}</time>
  </span>;

  function returnToLive() {
    onSelect(undefined);
    if (overlay) {
      setVisibleIds(new Set());
      setExpandedCheckpoint(undefined);
      overlay.onClose();
    }
  }

  const liveButton = !collapsed && (
    <Button ref={live} type="button" variant="secondary" size={overlay ? "sm" : "md"} shape="square" aria-pressed={!selected} aria-label={liveLabel}
      aria-keyshortcuts="End" title={`${liveLabel} (End)`}
      icon={<span className="h-2 w-2 shrink-0 rounded-full bg-current" />}
      className={`self-center !border-wc-default !px-2.5 !py-1.5 text-xs aria-pressed:!border-wc-accent aria-pressed:!bg-wc-accent-active aria-pressed:!text-wc-accent ${overlay ? "" : "!min-h-12 sm:min-w-[4.25rem]"}`}
      onClick={returnToLive} onKeyDown={overlay ? (event) => {
        if (event.key !== "End") return;
        event.preventDefault();
        returnToLive();
      } : undefined}>
      <span className="flex flex-col items-start gap-0.5 leading-none">
        {t(strings.targetScreenshotHistory.live)}
        {liveStatus && <span className="text-[10px] font-normal capitalize">{liveStatus}</span>}
      </span>
    </Button>
  );
  const savedActivity = (
    <>
      {reviewed && <figure ref={review} aria-label={t(strings.targetScreenshotHistory.review.figure)}
        className={`m-0 flex flex-1 flex-col overflow-hidden bg-wc-surface-input ${overlay ?
          "min-h-24" : "min-h-0 sm:mx-4 sm:my-2 sm:rounded-lg sm:border sm:border-wc-default"}`}>
        <figcaption className={`shrink-0 border-b border-wc-default bg-wc-surface-raised px-2.5 py-2 sm:px-3 ${overlay ?
          "[@media(max-height:32rem)]:flex [@media(max-height:32rem)]:flex-row-reverse [@media(max-height:32rem)]:items-center [@media(max-height:32rem)]:gap-3 [@media(max-height:32rem)]:py-0.5" : ""}`}>
          <div className="flex items-baseline justify-between gap-2">
            <p className={`text-sm font-semibold text-wc-text-primary ${overlay ? "[@media(max-height:32rem)]:sr-only" : ""}`}>{t(strings.targetScreenshotHistory.review.title)}</p>
            <span className="shrink-0 rounded-full border border-wc-default px-2 py-0.5 text-[11px] text-wc-text-secondary">{t(strings.targetScreenshotHistory.review.readOnly)}</span>
          </div>
          <div className="flex min-w-0 flex-1 flex-wrap items-center justify-between gap-x-3">
            {!denied && <div className="mt-0.5 flex min-w-0 flex-wrap items-baseline gap-x-2 text-xs text-wc-text-secondary">
              <p>{actionLabel(reviewed.action, t)} · <time dateTime={reviewed.captured_at} title={activityTime(reviewed.captured_at, t, dateTimeFormatter)}>{activityTime(reviewed.captured_at, t, timeFormatter)}</time></p>
              {reviewed.actor_label ? <p className="min-w-0 break-words">{reviewed.actor_label}</p> :
                reviewed.agent_run_id && (agentRun(reviewed.agent_run_id) === reviewed.agent_run_id ?
                <p>{t(strings.targetScreenshotHistory.actor.agentRun, { id: reviewed.agent_run_id })}</p> : (
                  <details key={reviewed.id}>
                    <summary className="cursor-pointer">{t(strings.targetScreenshotHistory.actor.agentRun, { id: agentRun(reviewed.agent_run_id) })}</summary>
                    <p>{t(strings.targetScreenshotHistory.review.runID)} <code className="select-all break-all">{reviewed.agent_run_id}</code></p>
                  </details>
                ))}
            </div>}
            <div className="flex flex-wrap items-center gap-x-2 text-xs font-semibold text-wc-accent">
              {!denied && openSource && <button type="button" disabled={conversationNavigationDisabled}
                className="min-h-8 rounded px-1 hover:bg-wc-surface-input disabled:opacity-50"
                onClick={openSource}>{t(strings.targetScreenshotHistory.review.openSourceConversation)}</button>}
              {currentPreview?.src && reviewed.width > 0 && reviewed.height > 0 && <button type="button"
                className="min-h-8 rounded px-1 hover:bg-wc-surface-input focus-visible:outline focus-visible:outline-wc-accent"
                onClick={() => setExpandedCheckpoint(expandedCheckpoint === reviewed.id ? undefined : reviewed.id)}>
                {t(expandedCheckpoint === reviewed.id ? strings.targetScreenshotHistory.review.fitImage : strings.targetScreenshotHistory.review.zoomImage)}
              </button>}
            </div>
          </div>
        </figcaption>
        {currentPreview?.src ? <div key={reviewed.id}
          className={expandedCheckpoint === reviewed.id ? "min-h-0 flex-1 overflow-auto" : "min-h-0 flex-1"}
          tabIndex={expandedCheckpoint === reviewed.id ? 0 : undefined}
          aria-label={expandedCheckpoint === reviewed.id ? t(strings.targetScreenshotHistory.review.zoomedScrollRegion) : undefined}>
          <img src={currentPreview.src} alt={t(strings.targetScreenshotHistory.review.savedTargetScreen)} width={reviewed.width} height={reviewed.height}
            className={expandedCheckpoint === reviewed.id ? "block h-auto min-w-full max-w-none" : "block h-full w-full object-contain"}
            style={expandedCheckpoint === reviewed.id ? { width: Math.min(reviewed.width, 1280) } : undefined}
            onError={(event) => handleImageError(reviewed.id, event.currentTarget.src)} />
        </div> : (
          <p role="status" className="grid flex-1 place-content-center px-4 text-center text-sm text-wc-text-secondary">
            {denied ? t(strings.targetScreenshotHistory.empty.historyUnavailable) : expired ? t(strings.targetScreenshotHistory.error.expired) :
              reviewed.availability === "available" ? (currentPreview?.error ? t(currentPreview.error) : t(strings.targetScreenshotHistory.error.loadingScreenshot)) :
              reviewed.availability === "withheld" ? t(strings.targetScreenshotHistory.error.withheldByPolicy) : t(strings.targetScreenshotHistory.error.screenshotUnavailable)}
          </p>
        )}
      </figure>}
      {overlay && !reviewed && <div className="grid min-h-24 flex-1 place-items-center bg-wc-surface-input p-4 text-center text-wc-text-secondary">
        <div className="grid justify-items-center gap-2">
          <Images size={24} aria-hidden="true" />
          <p className="text-sm">{historySize > 0 ? t(strings.targetScreenshotHistory.empty.chooseToReview) : t(emptyMessage)}</p>
        </div>
      </div>}
      {(!overlay || historySize > 0) && <section ref={timeline} aria-label={t(strings.targetScreenshotHistory.timeline)} className={`min-w-0 shrink-0 border-t border-wc-default bg-wc-surface-base px-2 sm:px-4 ${collapsed ? "" : "pb-2 pt-1.5 sm:pb-2.5"}`}
        onKeyDown={(event) => {
          if (event.key !== "End" || !(event.target instanceof Element) ||
              (event.target !== live.current && !event.target.matches("input[type=range], [data-checkpoint-id]"))) return;
          event.preventDefault();
          returnToLive();
          if (!overlay) live.current?.focus();
        }}>
        {!overlay && <div className={`flex flex-wrap justify-between gap-x-3 ${compact ? "items-center" : "items-baseline"}`}>
          {compact ? <Button type="button" variant="ghost" size="sm" aria-expanded={!collapsed}
            icon={<Clock3 size={15} aria-hidden="true" />}
            onClick={() => {
              if (!collapsed && selected) onSelect(undefined);
              setHistoryOpen(collapsed);
            }}>
            {t(strings.targetScreenshotHistory.title)}{historySize > 0 && <span className="ms-1.5 tabular-nums text-wc-text-secondary">{historySize}</span>}
          </Button> : <h2 className="flex items-center gap-2 text-sm font-semibold text-wc-text-primary">
            <Clock3 size={15} className="text-wc-text-secondary" aria-hidden="true" />
            {t(strings.targetScreenshotHistory.title)}
          </h2>}
          {collapsed ? <Button ref={live} type="button" variant="ghost" size="sm" aria-pressed aria-label={liveLabel}
            aria-keyshortcuts="End" title={liveLabel}
            icon={<span className="size-1.5 shrink-0 rounded-full bg-current" />}
            className="text-wc-accent" onClick={() => onSelect(undefined)}>{liveLabel}</Button> :
            lastCapture}
        </div>}
        <div hidden={collapsed}>
        {historySize > 0 && (
          <div className="flex min-w-0 items-center gap-2 sm:gap-3">
            {showTurns && <div ref={turnPicker} className="w-36 shrink-0">
              <select aria-label={t(strings.targetScreenshotHistory.jumpToTurn)} value=""
                className="min-h-11 w-full rounded-md border border-wc-default bg-wc-surface-raised px-2 text-sm text-wc-text-secondary focus-visible:outline focus-visible:outline-wc-accent [@media(pointer:coarse)]:text-base"
                onChange={(event) => {
                  const id = event.currentTarget.value;
                  if (id === selectedId) revealCheckpoint(strip, selectedTile.current);
                  const first = turns.find(([entry]) => entry.id === id)?.[0];
                  if (first) onSelect(first);
                }}>
                <option value="" disabled>{t(strings.targetScreenshotHistory.jumpToTurn)}</option>
                {turnOptions.map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
              </select>
            </div>}
            <div className="min-w-0 flex-1 rounded focus-within:ring-1 focus-within:ring-wc-accent [&_[data-rcl-slider-area]]:cursor-ew-resize [@media(pointer:fine)]:[&_[data-rcl-slider-area]]:min-h-6">
              <Slider aria-label={t(strings.targetScreenshotHistory.reviewActivity)} min={expired ? -1 : 0} max={historySize} step={1} showValue="none"
                value={selected ? selectedIndex : historySize}
                formatValue={(index: number) => {
                  if (index < 0) return t(strings.targetScreenshotHistory.error.selectedExpired);
                  const entry = checkpoints?.[index];
                  return entry ? describeCheckpoint(entry, availabilityLabel(entry, t), t, dateTimeFormatter) : liveLabel;
                }}
                onChange={(index: number) => {
                  if (index < 0) return;
                  const entry = checkpoints?.[index];
                  if (entry) onSelect(entry);
                  else returnToLive();
                }}
              />
            </div>
          </div>
        )}
        <div className={`grid min-w-0 gap-1.5 sm:gap-2 ${overlay ? "grid-cols-1" : "grid-cols-[minmax(0,1fr)_auto]"}${historySize ? "" : " mt-1"}`}>
          <div ref={setStrip} aria-label={t(strings.targetScreenshotHistory.savedScreenshots)} role="region"
            className="relative flex min-w-0 items-stretch gap-2 overflow-x-auto [overflow-anchor:none] [scrollbar-width:thin] sm:gap-3">
            {turns.map((turn) => {
              const first = turn[0];
              const actor = actorLabel(first, t);
              return (
                <div key={first.id} role={showTurns ? "group" : undefined}
                  aria-label={showTurns ? `${actor}, ${activityTime(first.captured_at, t, dateTimeFormatter)}` : undefined}
                  className={showTurns ? "shrink-0 rounded-t-md border-t-2 border-wc-default bg-wc-surface-input px-1.5 pb-1.5" : "min-w-0"}>
                  {showTurns && <p className="sticky left-0 w-fit max-w-44 truncate px-0.5 py-1 text-xs font-semibold text-wc-text-secondary sm:max-w-72" title={actor}>{actor}</p>}
                  <div className="flex gap-1.5 sm:gap-2">
                    {turn.map((checkpoint) => {
                      const image = wanted.has(checkpoint.id) ? images.get(checkpoint.id) : undefined;
                      const stamp = activityTime(checkpoint.captured_at, t, timeFormatter);
                      const label = actionLabel(checkpoint.action, t);
                      const status = availabilityLabel(checkpoint, t) || (image?.error ? t(strings.targetScreenshotHistory.status.unavailable) : "");
                      const description = describeCheckpoint(checkpoint, status, t, dateTimeFormatter);
                      return (
                        <Pressable key={checkpoint.id} ref={checkpoint.id === selectedId ? selectedTile : undefined} type="button" tone="ghost" size="md"
                          className="!min-h-12 w-40 shrink-0 !justify-start !border !border-wc-default !bg-wc-surface-raised !p-1 text-start hover:!border-wc-hover focus-visible:!outline-offset-[-2px] aria-pressed:!border-wc-accent aria-pressed:!bg-wc-accent-active sm:w-48 sm:!px-1.5"
                          aria-pressed={checkpoint.id === selectedId} data-checkpoint-id={checkpoint.id}
                          aria-label={description}
                          title={description}
                          onClick={() => onSelect(checkpoint)}>
                          <span className="flex min-w-0 items-center gap-1.5 sm:gap-2">
                            <span aria-hidden="true" className="grid h-8 w-9 shrink-0 place-items-center overflow-hidden rounded border border-wc-default bg-wc-surface-input text-wc-text-secondary sm:h-9 sm:w-14">
                              {image?.src ? <img src={image.src} alt="" draggable={false}
                                className={`h-full w-full ${checkpoint.height > checkpoint.width ? "object-contain" : "object-cover"}`}
                                onError={(event) => handleImageError(checkpoint.id, event.currentTarget.src)} /> :
                                status && <ImageOff size={14} />}
                            </span>
                            <span className="min-w-0 text-xs leading-tight">
                              <span className="block truncate font-semibold text-wc-text-primary">{label}</span>
                              <span className="block whitespace-nowrap text-[11px] font-normal tabular-nums text-wc-text-secondary">
                                <time dateTime={checkpoint.captured_at}>{stamp}</time>
                              </span>
                              {status && <span className="block text-[11px] text-wc-text-secondary">{status}</span>}
                              {!showTurns && <span className="block truncate text-[11px] text-wc-text-secondary">{actorLabel(checkpoint, t)}</span>}
                            </span>
                          </span>
                        </Pressable>
                      );
                    })}
                  </div>
                </div>
              );
            })}
            {!historySize && <p className="self-center py-1 text-xs text-wc-text-secondary">
              {t(emptyMessage)}
            </p>}
          </div>
          {!overlay && liveButton}
        </div>
        {indexError && historySize > 0 && <p role="status" className="mt-1 text-xs text-wc-text-secondary">{t(strings.targetScreenshotHistory.activityUnavailable)}</p>}
        </div>
      </section>}
    </>
  );

  if (!overlay) return savedActivity;
  return (
    <ResponsiveDialog open={overlay.open} onClose={returnToLive} returnFocusRef={overlay.returnFocusRef}
      title={<span className="grid gap-0.5"><span>{t(strings.targetScreenshotHistory.title)}</span>{lastCapture}</span>}
      ariaLabel={t(strings.targetScreenshotHistory.title)} closeLabel={t(strings.targetScreenshotHistory.close)} dismissAffordance="close" size="lg" avoidKeyboard
      testId="target-screenshot-history" headerActions={liveButton}
      panelClassName="h-[92dvh] md:h-[min(92dvh,52rem)] [@media(max-height:32rem)]:!max-h-[calc(100dvh-1.5rem)] [&>header]:!items-center [&>header]:!px-3 [&>header]:!py-1.5"
      contentClassName="flex flex-col bg-wc-surface-base">
      {savedActivity}
    </ResponsiveDialog>
  );
}
