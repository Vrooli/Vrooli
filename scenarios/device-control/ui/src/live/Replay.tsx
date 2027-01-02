import { memo, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Download, Pause, Play } from "lucide-react";
import type { Recording, RecordedAction } from "../api/surfaces";
import { strings } from "../consts/strings";
import { i18n, useTranslation } from "../i18n";
import { formatController } from "./controller";
import { GestureMap } from "./GestureMap";
import { diagramFrames } from "./recordedGesture";
import type { Clip } from "./useClip";

const actions = [
  "navigate",
  "click",
  "swipe",
  "tap",
  "type",
  "key",
  "scroll",
  "controller",
  "media",
  "property",
] as const;

function label(step: RecordedAction) {
  if (step.action === "long-press") return i18n.t("workbench:longPress");
  if (step.action === "double-tap") return i18n.t("workbench:doubleTap");
  if (step.action === "focus" || step.action === "drag" || step.action === "typing")
    return i18n.t(strings.presentation.label[step.action]);
  const key = actions.find((action) => step.action === action) ?? "other";
  return i18n.t(strings.replay[key]);
}

function detail(step: RecordedAction) {
  if (step.redacted) return "";
  if (step.action === "controller") return <bdi dir="ltr">{formatController(step)}</bdi>;
  if (step.action === "drag" && step.selector && step.target_selector)
    return <bdi dir="ltr">{step.selector} → {step.target_selector}</bdi>;
  if (step.selector && step.duration_ms)
    return <bdi>{step.selector} · {i18n.t("workbench:ms", { value:step.duration_ms })}</bdi>;
  const target = step.selector || step.key || step.url || step.media;
  if (target) return <bdi>{target}</bdi>;
  if (step.x === undefined || step.y === undefined) return "";
  const start = `${step.x}, ${step.y}`;
  const path = step.x2 !== undefined && step.y2 !== undefined ? `${start} → ${step.x2}, ${step.y2}` : start;
  return <bdi dir="ltr">{path}</bdi>;
}

function stamp(seconds: number) {
  const minutes = Math.floor(seconds / 60);
  return `${minutes}:${String(Math.floor(seconds) % 60).padStart(2, "0")}`;
}

function seconds(start: string, time?: string) {
  if (!time) return 0;
  const value = (Date.parse(time) - Date.parse(start)) / 1000;
  return Number.isFinite(value) ? Math.max(0, value) : 0;
}

// Return the first event strictly after the playhead. Several events may
// share a timestamp, but each remains individually selectable in the list.
function nextEvent(times: number[], position: number) {
  let low = 0;
  let high = times.length;
  while (low < high) {
    const mid = (low + high) >>> 1;
    if ((times[mid] ?? 0) <= position) low = mid + 1;
    else high = mid;
  }
  return low;
}

const Steps = memo(function Steps({ steps, current, times, seek }: {
  steps: RecordedAction[];
  current: number;
  times: number[];
  seek: (time: number, index: number) => void;
}) {
  const { t } = useTranslation();
  const selected = useRef<HTMLLIElement>(null);

  useLayoutEffect(() => {
    const row = selected.current;
    const list = row?.parentElement;
    if (!row || !list || list.scrollHeight <= list.clientHeight) return;
    const focused = list.ownerDocument.activeElement;
    if (list.contains(focused) && !row.contains(focused)) return;
    // scrollIntoView would also move the sheet, pushing the player behind
    // its sticky title. Follow only the nearest edge inside this list.
    const top = row.offsetTop;
    const bottom = top + row.offsetHeight;
    if (top < list.scrollTop) list.scrollTop = top;
    else if (bottom > list.scrollTop + list.clientHeight)
      list.scrollTop = Math.min(top, bottom - list.clientHeight);
  }, [current]);

  return (
    <ol className="timeline" aria-label={t(strings.live.steps)}>
      {steps.map((event, index) => (
        <li key={event.seq} ref={current === index ? selected : null}>
          <button
            className="ghost"
            aria-current={current === index ? "step" : undefined}
            onClick={() => seek(times[index] ?? 0, index)}
          >
            <span className="step-index">{event.seq}</span>
            <span className="grow">
              <strong>{label(event)}</strong>
              <small>{event.redacted ? t(strings.live.redacted) : detail(event)}</small>
            </span>
            <small dir="ltr">{stamp(times[index] ?? 0)}</small>
          </button>
        </li>
      ))}
    </ol>
  );
});

export function Replay({ recording, clip }: { recording: Recording; clip?: Clip }) {
  const { t } = useTranslation();
  const video = useRef<HTMLVideoElement>(null);
  const steps = recording.events;
  const frames = useMemo(() => clip?.source ? [] : diagramFrames(steps), [clip?.source, steps]);
  const times = useMemo(() => {
    let previous = 0;
    return steps.map(step => {
      previous = Math.max(previous, seconds(recording.started_at, step.at));
      return previous;
    });
  }, [recording.started_at, steps]);
  const duration = Math.max(1, seconds(recording.started_at, recording.stopped_at), times.at(-1) ?? 0);
  const [position, setPosition] = useState(0);
  const [selected, setSelected] = useState<number | undefined>(clip?.source ? undefined : 0);
  const [origin, setOrigin] = useState<number>();
  const playing = origin !== undefined;
  const current = selected ?? nextEvent(times, position) - 1;
  const step = steps[current];

  const seek = useCallback((time: number, index?: number) => {
    if (video.current) {
      video.current.pause();
      video.current.currentTime = time;
    }
    setOrigin(undefined);
    setSelected(index);
    setPosition(time);
  }, []);

  function toggle() {
    if (playing) {
      setOrigin(undefined);
      return;
    }
    const from = position >= duration ? 0 : position;
    setPosition(from);
    setSelected(undefined);
    setOrigin(performance.now() - from * 1000);
  }

  useEffect(() => {
    if (origin === undefined || clip?.source) return;
    let timer: number | undefined;
    // Keep the playhead on the monotonic clock. Late timers skip to the
    // current event instead of stretching the saved action timings.
    function tick(start: number) {
      const time = Math.min(duration, (performance.now() - start) / 1000);
      setPosition(time);
      if (time >= duration) {
        setOrigin(undefined);
        return;
      }
      const next = times[nextEvent(times, time)] ?? duration;
      const delay = Math.max(1, Math.min(100, Math.ceil((next - time) * 1000)));
      timer = window.setTimeout(() => tick(start), delay);
    }
    const pause = () => setOrigin(undefined);
    const visibility = () => {
      if (document.hidden) pause();
    };
    tick(origin);
    window.addEventListener("pagehide", pause);
    document.addEventListener("visibilitychange", visibility);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener("pagehide", pause);
      document.removeEventListener("visibilitychange", visibility);
    };
  }, [clip?.source, duration, origin, times]);

  return (
    <section className="stack tight replay" aria-label={t(strings.replay.title)}>
      {clip?.failed && <p role="alert">{t(strings.replay.failed)}</p>}
      {clip?.limited && <p role="status">{t(strings.replay.limited)}</p>}
      {clip?.source ? (
        <>
          <video
            controls
            playsInline
            muted
            preload="metadata"
            ref={video}
            aria-label={t(strings.replay.video)}
            src={clip.source}
            onPlay={() => setSelected(undefined)}
            onTimeUpdate={(event) => {
              const time = event.currentTarget.currentTime;
              if (Math.abs(time - position) > 0.01) setSelected(undefined);
              setPosition(time);
            }}
          />
          <div className="row wrap">
            <small className="grow">{t(strings.replay.clipNote)}</small>
            <a className="button" download={"device-control." + (clip.extension ?? "webm")} href={clip.source}>
              <Download size={16} aria-hidden />
              {t(strings.replay.download)}
            </a>
          </div>
        </>
      ) : (
        steps.length > 0 && (
          <>
            <div className="action-stage stack tight">
              <small>{step ? t(strings.replay.step, { number: step.seq, total: steps.length }) : t(strings.replay.time)}</small>
              <strong>{step ? label(step) : t(strings.replay.title)}</strong>
              <GestureMap step={step} frame={frames[Math.max(0, current)]} playing={playing} />
              <div className="row" dir="ltr">
                <button
                  className="icon"
                  aria-label={t(playing ? strings.replay.pause : strings.replay.play)}
                  onClick={toggle}
                >
                  {playing ? <Pause size={17} aria-hidden /> : <Play size={17} aria-hidden />}
                </button>
                <input
                  className="grow"
                  type="range"
                  aria-label={t(strings.replay.time)}
                  aria-valuetext={stamp(position)}
                  min={0}
                  max={duration}
                  step={0.01}
                  value={position}
                  onChange={(event) => seek(event.currentTarget.valueAsNumber)}
                />
                <small>
                  {stamp(position)} / {stamp(duration)}
                </small>
              </div>
            </div>
            <small>{t(strings.replay.note)}</small>
          </>
        )
      )}
      <Steps steps={steps} current={current} times={times} seek={seek} />
    </section>
  );
}
