import { useEffect, useRef, useState } from "react";
import { isPhoneViewport } from "./inputs";
import {
  Activity,
  ArrowLeft,
  Circle,
  Clock3,
  Lock,
  LockKeyhole,
  Eye,
  EyeOff,
  LogOut,
  Maximize,
  Minimize,
  MousePointer2,
  RotateCw,
  Settings2,
  Square,
  Users,
  X,
} from "lucide-react";
import { Link, useLocation, useParams } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getSurface,
  lockDevice,
  lockable,
  surfaceKey,
  temporaryAndroid,
  type Recording,
  type Surface,
} from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";
import { forgetPreview, savePreview, usePreview } from "../app/previews";
import { useOperatorScope } from "../app/operator";
import { agentTurn } from "./agentTurn";
import { Handoff, type Review } from "./Handoff";
import { UnlockSetup } from "./UnlockSetup";
import { CursorSetting } from "../components/CursorSetting";
import { usePreferences } from "../app/preferences";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { StopChrome } from "../devices/ChromeSetup";
import { useViewer, type Viewer } from "./useViewer";
import { canCaptureClip, useClip } from "./useClip";
import { useControl, type Control } from "./useControl";
import { Failure, Loading, Sheet } from "../components/Feedback";
import { Offline } from "./Offline";
import { Connect } from "../devices/Connect";
import { GuestLifetime } from "../devices/Guest";
import { availability, nameOf } from "../devices/identity";
import { Display } from "./Display";
import { BrowserBar } from "./BrowserBar";
import { History } from "./History";
import { Controls } from "./Controls";
import { PortalLauncherControl } from "./PortalLauncher";
import "./live.css";

function PreviewSettings({ id, viewer }: { id: string; viewer: Viewer }) {
  const { t } = useTranslation();
  const preview = usePreview(id);
  const allowed = Boolean(useOperatorScope());
  const prefs = usePreferences();
  const privateMode = prefs.privateCovers || prefs.devices[id]?.cover === "private";
  const [failed, setFailed] = useState(false);
  if (privateMode) return <small>{t(strings.preview.private)}</small>;
  if (!allowed) return null;
  async function save() {
    const source = viewer.canvas.current;
    if (!source || !viewer.canSend()) return;
    try {
      setFailed(!(await savePreview(id, source)));
    } catch {
      setFailed(true);
    }
  }
  return (
    <div className="stack tight">
      <h3>{t(strings.preview.heading)}</h3>
      <p>{t(strings.preview.explain)}</p>
      {preview && (
        <>
          <small role="status">
            {t(strings.preview.saved, { date: preview.at.toLocaleString(document.documentElement.lang) })}
          </small>
          <button onClick={() => forgetPreview(id)}>{t(strings.preview.remove)}</button>
        </>
      )}
      <button disabled={!viewer.ready} onClick={() => void save()}>
        {t(strings.preview.save)}
      </button>
      {failed && <p role="alert">{t(strings.preview.failed)}</p>}
    </div>
  );
}

function LiveStats({ viewer, control, surface }: { viewer: Viewer; control: Control; surface: Surface }) {
  const { t } = useTranslation();
  const { size, mode, codec } = viewer.view;
  const [stats, setStats] = useState({ ...viewer.counters.current });
  useEffect(() => {
    const timer = window.setInterval(() => setStats({ ...viewer.counters.current }), 1000);
    return () => window.clearInterval(timer);
  }, [viewer.counters]);
  const labels = [
    [
      t(strings.live.mode),
      mode === "frame"
        ? t(strings.live.still)
        : mode === "frame-stream"
          ? (codec ?? "—")
          : mode === "h264-stream"
            ? "H.264"
            : "—",
    ],
    [t(strings.live.resolution), size ? `${size.width} × ${size.height}` : "—"],
    [t(strings.live.frames), String(stats.count)],
    [t(strings.live.rate), t(strings.live.fps, { fps: stats.fps })],
    [t(strings.live.roundtrip), control.ack ? t(strings.live.ackTime, { ms: control.ack.ms }) : "—"],
  ];
  return (
    <div className="stack">
      <dl className="facts">
        {labels.map(([label, value]) => (
          <div key={label}>
            <dt>{label}</dt>
            <dd>{value}</dd>
          </div>
        ))}
      </dl>
      <button onClick={viewer.requestScreen}>
        <RotateCw size={17} aria-hidden />
        {t(strings.live.refresh)}
      </button>
      <CursorSetting />
      {!surface.capabilities.includes("private-view") && <PreviewSettings id={surface.id} viewer={viewer} />}
      <Link className="button" to="/settings?section=display">
        <Settings2 size={17} aria-hidden />
        {t(strings.settings.display)}
      </Link>
    </div>
  );
}

function screenHint(surface: Surface, mine: boolean, touchScreen: boolean) {
  const has = (capability: string) => surface.capabilities.includes(capability);
  if (!has("input")) return strings.live.noControl;
  if (!mine) return surface.driver === "human" ? strings.live.other : strings.connect.permission;
  if (surface.kind === "browser" && has("pointer"))
    return touchScreen ? strings.live.phoneContactHint : strings.live.browserContactHint;
  if (has("pointer") || has("tap")) return strings.live.screenHint;
  if (has("swipe")) return strings.live.swipeHint;
  if (has("keyboard") || has("key") || has("text")) return strings.live.keyboardHint;
  if (has("navigate")) return strings.live.addressHint;
  return strings.live.panelHint;
}

type Dialog = "record" | "history" | "stats" | "unlock" | Review;

function Session({ surface, back }: { surface: Surface; back: string }) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const [endingGuest, setEndingGuest] = useState(false);
  const viewer = useViewer(surface, prefs.quality, prefs.interval, endingGuest);
  const [dialog, setDialog] = useState<Dialog>();
  const [review, setReview] = useState<Recording>();
  // A picture that stops usually means the device locked or slept. Read its
  // state at once and for a few seconds after, so its lock screen replaces the
  // picture. Only a loss that outlasts those reads is shown as a failure.
  const cache = useQueryClient();
  // A desktop or browser has no lock screen to find; its loss is shown at once.
  const lost = !!viewer.view.error && surface.kind !== "desktop" && surface.kind !== "browser";
  const [checking, setChecking] = useState(false);
  useEffect(() => {
    if (!lost) return;
    const read = () => void cache.invalidateQueries({ queryKey: surfaceKey(surface.id) });
    read();
    setChecking(true);
    const timers = [800, 1800, 3000].map((delay) => window.setTimeout(read, delay));
    timers.push(window.setTimeout(() => setChecking(false), 3800));
    return () => {
      timers.forEach((timer) => window.clearTimeout(timer));
      setChecking(false);
    };
  }, [cache, lost, surface.id]);
  // Lock ends this viewer's own turn first, then turns the screen off.
  const [locking, setLocking] = useState(false);
  const [lockError, setLockError] = useState<unknown>();
  // A device found locked is locked again when this page is left. The API
  // decides whether anything is owed, and also covers a tab that just closes.
  const owed = useRef(false);
  owed.current = !!surface.relock;
  useEffect(
    () => () => {
      if (owed.current) void lockDevice(surface.id, true).catch(() => undefined);
    },
    [surface.id],
  );
  const pending =
    temporaryAndroid(surface) || (surface.kind === "desktop" && surface.capabilities.includes("request-turn"))
      ? surface.pending_agent
      : undefined;
  const [expanded, setExpanded] = useState(false);
  // Expansion retires the input panel and any hardware listeners. Keep the
  // user's selected controls when the panel returns, without retaining text.
  const [inputMode, setInputMode] = useState(surface.kind === "tv" ? "tv" : "");
  const expandButton = useRef<HTMLButtonElement>(null);
  const [folded, setCollapsed] = useState(() => !viewer.observable && window.matchMedia("(max-width: 700px)").matches);
  // A locked or sleeping device shows its lock screen, which holds the way
  // back to its picture, so that picture is never folded away.
  const locked = surface.lock_state === "locked";
  const dormant = surface.availability === "ready" && !viewer.observable && (locked || surface.screen_state === "off");
  const collapsed = folded && !dormant;
  const control = useControl(surface, viewer, (recording) => {
    setReview(recording);
    setDialog("history");
  });
  const { mine, busy, recording } = control;
  useEffect(() => {
    if (!locking || mine || busy) return;
    let current = true;
    lockDevice(surface.id)
      .then((next) => cache.setQueryData(surfaceKey(surface.id), next), setLockError)
      .finally(() => {
        if (current) setLocking(false);
        void cache.invalidateQueries({ queryKey: surfaceKey(surface.id) });
      });
    return () => {
      current = false;
    };
  }, [locking, mine, busy, cache, surface.id]);
  const touchScreen = !!viewer.view.size && navigator.maxTouchPoints > 0 && isPhoneViewport(viewer.view.size);
  const screenDescription = t(screenHint(surface, mine, touchScreen));
  const scope = useOperatorScope();
  const privateView = surface.capabilities.includes("private-view");
  const canCapture =
    !privateView &&
    viewer.observable &&
    !!scope &&
    canCaptureClip() &&
    !prefs.privateCovers &&
    prefs.devices[surface.id]?.cover !== "private";
  const { clip, requested, setOptIn } = useClip(viewer, canCapture, (recording ?? review)?.id, !!review);
  const can = (kind: string) => surface.capabilities.includes(kind);
  const turn = agentTurn(surface);
  const takeover = turn?.driver === "agent";
  const observing = !mine && viewer.observable && (surface.driver === "agent" || surface.driver === "human");
  const activity = useRef<HTMLSpanElement>(null);
  const eligible = can("input") && (surface.driver === "idle" || takeover);
  const name = nameOf(surface, prefs);
  const status = mine
    ? strings.live.mine
    : surface.availability === "ready" && surface.driver === "idle" && viewer.observable && viewer.ready
      ? strings.live.watching
      : availability(surface);
  const close = () => {
    setDialog(undefined);
    setReview(undefined);
  };
  const live = surface.availability === "ready";
  const { canvas } = viewer;
  useEffect(() => {
    if (recording) canvas.current?.closest(".stage")?.scrollIntoView({ block: "nearest" });
  }, [recording, canvas]);

  useEffect(() => {
    if (!expanded) return;
    if (!live || !viewer.observable) {
      setExpanded(false);
      return;
    }
    // The viewer must stay mounted while it expands. Moving the canvas into
    // a portal would discard the renderer and interrupt any ongoing recording.
    const previous = expandButton.current;
    const rest = [...document.querySelectorAll<HTMLElement>(".skip-link, header.top, .live-heading")];
    const backgrounds = rest.filter((element) => !element.inert);
    backgrounds.forEach((element) => {
      element.inert = true;
    });
    previous?.focus({ preventScroll: true });
    const leave = (event: KeyboardEvent) => {
      if (event.key === "Escape" && !document.querySelector("dialog[open]")) setExpanded(false);
    };
    window.addEventListener("keydown", leave);
    return () => {
      window.removeEventListener("keydown", leave);
      backgrounds.forEach((element) => {
        element.inert = false;
      });
      if (previous?.isConnected) previous.focus({ preventScroll: true });
    };
  }, [expanded, live, viewer.observable]);

  const toggleControl = () => {
    if (mine) control.finish();
    else if (takeover && surface.kind === "desktop") control.acquire(turn);
    else if (takeover) setDialog({ kind: "take", turn });
    else control.acquire();
  };
  const controlName = t(mine ? strings.live.release : strings.live.control);
  const controlDisabled = mine ? busy === "return" : !!busy || !viewer.canAcquire;
  return (
    <div className="session" data-compact-remote={!viewer.observable && collapsed}>
      <div className="row headline live-heading">
        <Link to={back} className="button ghost icon" aria-label={t(strings.detail.viewAll)}>
          <ArrowLeft size={19} className="back-arrow" aria-hidden />
        </Link>
        <div className="grow">
          <h1 title={name}>{name}</h1>
          <small>
            <span role="status" className={recording ? "recording-state" : undefined}>
              {t(recording ? strings.live.recording : status)}
            </span>
            {control.ack && mine && !recording ? " · " + t(strings.live.ackTime, { ms: control.ack.ms }) : ""}
          </small>
        </div>
        {live && <PortalLauncherControl surface={surface} />}
        {live && (mine || eligible) && (
          <button
            className="primary"
            data-testid={selectors.pages.acquire}
            aria-label={controlName}
            disabled={controlDisabled}
            onClick={toggleControl}
          >
            <MousePointer2 size={17} aria-hidden />
            <span className="control-label">{controlName}</span>
            <span className="control-label-short">
              {t(mine ? strings.live.releaseShort : strings.live.controlShort)}
            </span>
          </button>
        )}
      </div>
      {!live ? (
        <Offline surface={surface} history={() => setDialog("history")} />
      ) : (
        <div
          className={"viewer" + (expanded ? " expanded" : "")}
          data-observing={observing || undefined}
          role={expanded ? "dialog" : undefined}
          aria-modal={expanded || undefined}
          aria-label={expanded ? t(strings.live.screen, { name }) : undefined}
        >
          <section className="stage-column">
            {pending && (
              <div className="row guest-request">
                <Users size={17} aria-hidden />
                <strong className="grow">{t(strings.guest.requested)}</strong>
                <button onClick={() => setDialog({ kind: "share", request: pending })}>
                  {t(strings.guest.review)}
                </button>
              </div>
            )}
            <div className="stage" data-testid={selectors.pages.deviceLiveView}>
              {can("navigate") && <BrowserBar control={control} size={viewer.view.size} surface={surface} />}
              {endingGuest ? (
                <Loading>{t(strings.guest.ending)}</Loading>
              ) : (
                (!collapsed || viewer.observable) && (
                  <Display
                    surface={surface}
                    viewer={viewer}
                    control={control}
                    activity={activity}
                    obscured={!!dialog}
                    checking={checking}
                    description={screenDescription}
                  />
                )
              )}
              <div className="row transport">
                {observing && (
                  <div className="agent-status">
                    <Eye size={17} aria-hidden />
                    <span className="sr-only" role="status" aria-atomic="true" ref={activity} />
                    <span>{t(strings.live.watching)}</span>
                  </div>
                )}
                {!observing && can("record") && (
                  <button
                    data-testid={selectors.pages.record}
                    className={"ghost record" + (recording ? " recording" : "")}
                    disabled={!!busy || (!recording && !control.enabled)}
                    onClick={() => {
                      if (recording) control.record("stop");
                      else {
                        setOptIn(false);
                        setDialog("record");
                      }
                    }}
                  >
                    {recording ? (
                      <Square size={15} fill="currentColor" aria-hidden />
                    ) : (
                      <Circle size={16} aria-hidden />
                    )}
                    {t(recording ? strings.live.stop : strings.live.record)}
                  </button>
                )}
                <div className="grow" />
                {expanded && (mine || eligible) && (
                  <button
                    className="ghost icon"
                    disabled={controlDisabled}
                    onClick={toggleControl}
                    title={controlName}
                    aria-label={controlName}
                  >
                    {mine ? <LogOut size={18} aria-hidden /> : <MousePointer2 size={18} aria-hidden />}
                  </button>
                )}
                {!viewer.observable && !dormant && (
                  <button
                    className="ghost icon"
                    onClick={() => setCollapsed(!collapsed)}
                    aria-label={t(collapsed ? strings.live.showPreview : strings.live.collapsePreview)}
                  >
                    {collapsed ? <Eye size={17} aria-hidden /> : <EyeOff size={17} aria-hidden />}
                  </button>
                )}
                <button
                  className="ghost icon"
                  title={t(strings.detail.permissions)}
                  aria-label={t(strings.detail.permissions)}
                  onClick={() => setDialog({ kind: "handoff", turn })}
                >
                  <Users size={18} aria-hidden />
                </button>
                {viewer.observable && (
                  <>
                    <button
                      className="ghost icon"
                      title={t(strings.live.stats)}
                      aria-label={t(strings.live.stats)}
                      onClick={() => setDialog("stats")}
                    >
                      <Activity size={18} aria-hidden />
                    </button>
                    <button
                      ref={expandButton}
                      className="ghost icon"
                      title={t(expanded ? strings.live.collapse : strings.live.expand)}
                      aria-label={t(expanded ? strings.live.collapse : strings.live.expand)}
                      onClick={() => setExpanded(!expanded)}
                    >
                      {expanded ? <Minimize size={18} aria-hidden /> : <Maximize size={18} aria-hidden />}
                    </button>
                  </>
                )}
              </div>
            </div>
            {control.error != null && (
              <div className="row live-error">
                <Failure error={control.error} />
                <button className="ghost icon" onClick={control.dismiss} aria-label={t(strings.common.close)}>
                  <X size={17} aria-hidden />
                </button>
              </div>
            )}
            <div className="row item session-activity">
              <div className="grow">
                <h2 className="section-label">
                  {t(
                    recording
                      ? strings.live.recording
                      : viewer.observable
                        ? strings.live.session
                        : dormant
                          ? locked
                            ? strings.inventory.locked
                            : strings.inventory.asleep
                          : strings.live.remote,
                  )}
                </h2>
                <small>
                  {viewer.observable
                    ? screenDescription
                    : t(
                        dormant
                          ? locked
                            ? strings.live.locked
                            : strings.live.asleep
                          : collapsed
                            ? strings.live.noCapture
                            : strings.live.illustration,
                      )}
                  {surface.relock && viewer.observable && " " + t(strings.live.relock)}
                </small>
                <Failure error={lockError} />
              </div>
              {can("close") && surface.kind === "browser" && <StopChrome id={surface.id} label={surface.dedicated_tab ? t(strings.inventory.closeTab) : undefined} />}
              {surface.can_lock && lockable(surface) && (
                <button
                  data-testid={selectors.pages.lock}
                  disabled={locking}
                  onClick={() => {
                    setLockError(undefined);
                    setLocking(true);
                    if (mine) control.finish();
                  }}
                >
                  <Lock size={17} aria-hidden />
                  {t(locking ? strings.live.locking : strings.live.lock)}
                </button>
              )}
              {lockable(surface) && (
                <button onClick={() => setDialog("unlock")}>
                  <LockKeyhole size={17} aria-hidden />
                  {t(strings.live.unlockMethod)}
                </button>
              )}
              {!privateView && (
                <button onClick={() => setDialog("history")}>
                  <Clock3 size={17} aria-hidden />
                  {t(strings.detail.history)}
                </button>
              )}
            </div>
            {recording && requested && (
              <small role="status">
                {t(
                  clip?.failed ? strings.replay.failed : clip?.limited ? strings.replay.limited : strings.replay.active,
                )}
              </small>
            )}
            {control.ack && (
              <small className="acknowledged">
                {t(strings.live.sent)} · {control.ack.count}
              </small>
            )}
          </section>
          {!expanded && (
            <aside className="control-panel stack">
              <Controls
                surface={surface}
                control={control}
                viewer={viewer}
                observing={observing}
                selected={inputMode}
                setSelected={setInputMode}
              />
              {temporaryAndroid(surface) && (
                <GuestLifetime surface={surface} busy={mine || !!busy} closing={setEndingGuest} />
              )}
              <Link className="button" to={back}>
                <LogOut size={17} aria-hidden />
                {t(strings.live.end)}
              </Link>
            </aside>
          )}
        </div>
      )}
      {dialog === "unlock" && <UnlockSetup surface={surface} close={close} />}
      {dialog === "history" && <History surface={surface} initial={review} close={close} clip={clip} />}
      {dialog === "stats" && (
        <Sheet title={t(strings.live.stats)} close={close}>
          <LiveStats viewer={viewer} control={control} surface={surface} />
        </Sheet>
      )}
      {dialog === "record" && (
        <Sheet title={t(strings.live.record)} close={close}>
          <div className="stack">
            <p>{t(strings.live.privacy)}</p>
            <small>{t(strings.settings.release)}</small>
            {canCapture && (
              <label className="clip-consent row">
                <input type="checkbox" checked={requested} onChange={(event) => setOptIn(event.target.checked)} />
                <span>
                  {t(strings.replay.video)}
                  <small>{t(strings.replay.risk)}</small>
                </span>
              </label>
            )}
            <button
              className="primary"
              disabled={!control.enabled}
              onClick={() => {
                control.record("start");
                close();
              }}
            >
              {t(strings.live.start)}
            </button>
          </div>
        </Sheet>
      )}
      {typeof dialog === "object" && (
        <Handoff
          surface={surface}
          control={control}
          review={dialog}
          status={t(status)}
          canTake={eligible && !controlDisabled}
          close={close}
        />
      )}
    </div>
  );
}

export default function Live() {
  const { t } = useTranslation();
  const { deviceId = "" } = useParams();
  const authority = useOperatorScope();
  const [newGuest, setNewGuest] = useState(false);
  const { state } = useLocation() as { state: { from?: unknown } | null };
  const back = typeof state?.from === "string" && /^\/(devices|live)?(\?|$)/.test(state.from) ? state.from : "/";
  const detail = useQuery({
    queryKey: surfaceKey(deviceId),
    queryFn: ({ signal }) => getSurface(deviceId, signal),
    staleTime: 3000,
    refetchInterval: 4000,
    retry: false,
    gcTime: 0,
  });
  const expired =
    detail.error instanceof DeviceControlApiError &&
    detail.error.status === 404 &&
    detail.data &&
    temporaryAndroid(detail.data);
  return (
    <section data-testid={selectors.pages.deviceDetail}>
      {detail.isLoading && <Loading />}
      {detail.error && (
        <div className="stack">
          {expired ? (
            <>
              <p role="status">{t(strings.guest.ended)}</p>
              <button onClick={() => setNewGuest(true)}>{t(strings.welcome.emulator)}</button>
              {newGuest && <Connect initial="emulator" close={() => setNewGuest(false)} />}
            </>
          ) : (
            <Failure error={detail.error} retry={() => void detail.refetch()} />
          )}
          <Link className="button" to={back}>
            {t(strings.detail.viewAll)}
          </Link>
        </div>
      )}
      {/* Retire the viewer, drafts and any held lease together across operator changes. */}
      {!detail.error && detail.data && (
        <Session key={JSON.stringify([deviceId, authority])} surface={detail.data} back={back} />
      )}
    </section>
  );
}
