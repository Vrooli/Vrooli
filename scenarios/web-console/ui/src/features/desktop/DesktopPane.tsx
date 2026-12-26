import { useEffect, useLayoutEffect, useRef, useState } from "react";
import type { KeyboardEvent, ReactNode } from "react";
import type { DesktopReadiness, DesktopSession } from "@vrooli/proto-types/device-control/v1/desktop/desktop_pb";
import { Maximize, Minimize, Monitor, MoreHorizontal } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { useWorkspaceStore } from "../../stores/useWorkspaceStore";
import { DesktopControlDeck, type DesktopKeyKind, type DesktopModifier } from "./DesktopControlDeck";
import { RemoteSurfaceViewport, type DesktopInputMode, type DesktopViewportInput } from "./RemoteSurfaceViewport";
import { WorkspacePaneStateStatus, WorkspaceSurfacePane } from "./WorkspaceSurface";
import { canControlDesktop, desktopRecovery, desktopGuidance, desktopWaitReason, requiresWaylandConsent, waylandViewOnly, desktopLeaseExpiresAt, desktopOwnerState, desktopPaneState } from "./workspaceSurfaceContract";
import { DesktopLogin, DesktopScene } from "./DesktopScene";
import { MacLogin, type MacLoginProps } from "./MacLogin";
import "./DesktopPane.css";

export type DesktopPreviewChange = { paused: boolean; pending: boolean };

export interface DesktopPaneProps {
  macLogin?: MacLoginProps;
  targetName?: string;
  readiness?: DesktopReadiness;
  session?: DesktopSession;
  mediaStream?: MediaStream;
  frame?: string;
  error?: string;
  operation?: string;
  latency?: number;
  ownerPreviewPrivacy?: "protected" | "unknown" | "paused";
  previewChange?: DesktopPreviewChange;
  retainPreviewPrivacy?: boolean;
  onSetPreviewPrivacy?: (paused: boolean) => void;
  lastAction?: string;
  unicodeText?: boolean;
  onOpenWebRTC?: () => void;
  onTypeText?: (text: string, useClipboard: boolean, privateEntry: boolean) => Promise<boolean>;
  onOpen?: () => void;
  onOpenViewer?: () => void;
  onRefresh?: () => void;
  onReconnect?: () => void;
  onClose?: () => void;
  onTakeControl?: () => void;
  onReleaseControl?: () => void;
  onRevoke?: () => void;
  onRenew?: () => void;
  onSelectDisplay?: (display: string) => void;
  onPrivatePreview?: (hidden: boolean) => void;
  onReleaseInput?: () => void;
  onInput?: (input: DesktopViewportInput) => void;
  onKeyInput?: (key: string, kind: DesktopKeyKind, modifiers?: DesktopModifier[]) => void;
  onClipboardToDesktop?: () => void;
  onClipboardFromDesktop?: () => void;
  onSurfaceFocusChange?: (focused: boolean) => void;
}

const idleControlsMs = 6500;

function useLeaseCountdown(expiresAt?: number) {
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    setNow(Date.now());
    if (expiresAt === undefined || expiresAt <= Date.now()) return;
    const tick = window.setInterval(() => {
      const current = Date.now();
      setNow(current);
      if (expiresAt <= current) window.clearInterval(tick);
    }, 1000);
    const expiry = window.setTimeout(() => { setNow(Date.now()); }, Math.max(0, expiresAt - Date.now()));
    return () => { window.clearInterval(tick); window.clearTimeout(expiry); };
  }, [expiresAt]);
  return expiresAt === undefined ? undefined : Math.max(0, Math.ceil((expiresAt - Math.max(Date.now(), now)) / 1000));
}

export function DesktopPane({
  macLogin,
  targetName = "Remote desktop", readiness, session, mediaStream, frame, error, operation, latency, ownerPreviewPrivacy, previewChange, retainPreviewPrivacy, onSetPreviewPrivacy, lastAction, unicodeText = false,
  onOpenWebRTC, onTypeText, onOpen, onOpenViewer, onRefresh, onReconnect, onClose, onTakeControl, onReleaseControl, onRevoke,
  onRenew, onSelectDisplay, onPrivatePreview, onReleaseInput, onInput, onKeyInput, onClipboardToDesktop, onClipboardFromDesktop, onSurfaceFocusChange,
}: DesktopPaneProps) {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const toolsRef = useRef<HTMLDivElement>(null);
  const optionsRef = useRef<HTMLDivElement>(null);
  const physicalKeys = useRef(new Map<string, string>());
  const fullscreenButton = useRef<HTMLSpanElement>(null);
  const returnFocus = useRef(false);
  const coarsePointer = useMediaQuery("(pointer: coarse)");
  const keyboardOpen = useWorkspaceStore((state) => state.keyboardOpen);
  const [selectedMode, setSelectedMode] = useState<DesktopInputMode>();
  const [fullscreen, setFullscreen] = useState(false);
  const [deckHidden, setDeckHidden] = useState(false);
  const [activity, setActivity] = useState(0);
  const [options, setOptions] = useState(false);
  const [confirmRevoke, setConfirmRevoke] = useState(false);
  const [loupe, setLoupe] = useState(false);
  const [manualPrivacy, setManualPrivacy] = useState(false);
  const [modifiers, setModifiers] = useState<DesktopModifier[]>([]);
  const mode = selectedMode ?? (coarsePointer ? "trackpad" : "direct");
  const state = desktopOwnerState(readiness, session);
  const expiresAt = desktopLeaseExpiresAt(session);
  const remaining = useLeaseCountdown(expiresAt);
  const leaseBlocked = Boolean(session?.controller) && (remaining === undefined || remaining === 0);
  const macScreen = Boolean(macLogin?.stage && macLogin.stage !== "signing-in");
  const controller = !macLogin && !operation && !leaseBlocked && canControlDesktop(readiness, session);
  const paneState = macScreen ? "controlling" : macLogin ? "loading" : operation ? "reconnecting" : !readiness && !session ? error ? "failed" : "loading"
    : leaseBlocked && state === "controller" ? "observe" : desktopPaneState(readiness, session);
  const displayId = session?.selectedDisplayId || readiness?.selectedDisplayId;
  const displays = readiness?.displays ?? [];
  const display = displays.find((candidate) => candidate.id === displayId);
  const displaySize = display?.width && display.height ? { width: display.width, height: display.height } : undefined;
  const stats = session?.transportStats;
  const blocked = state === "blocked" || state === "offline" || state === "revoked";
  const needsConsent = requiresWaylandConsent(readiness);
  const readOnly = waylandViewOnly(readiness);
  const readyToOpen = (state === "ready" || needsConsent) && !session;
  const hasViewer = Boolean((session || fullscreen && operation) && (!blocked || !session));
  const connected = state === "viewer" || state === "controller";
  const ownerPaused = connected && (session?.previewPaused || ownerPreviewPrivacy === "paused");
  const canSetPreviewPrivacy = controller && Boolean(onSetPreviewPrivacy);
  const privateTypingAllowed = Boolean(controller && session?.previewPaused && !previewChange);
  const hidePreviewLabel = mediaStream ? "Hide local preview" : "Hide preview";
  const privacyMessage = previewChange
    ? previewChange.pending
      ? previewChange.paused ? "Pausing desktop capture…" : "Resuming desktop capture…"
      : previewChange.paused ? "Desktop capture pause could not be confirmed. Private entry is unavailable."
        : "Desktop capture resume could not be confirmed."
    : ownerPaused ? controller ? "Desktop capture paused. You can still use the keyboard." : "Desktop capture paused by the controller."
      : retainPreviewPrivacy ? "Preview hidden until desktop capture pause is confirmed."
        : manualPrivacy ? mediaStream ? "Local preview hidden. The desktop stream is still active." : "Desktop preview hidden"
          : ownerPreviewPrivacy === "protected" ? "Preview hidden while a protected field has focus. You can still use the keyboard."
            : ownerPreviewPrivacy === "unknown" ? "Preview hidden while desktop focus is verified." : undefined;
  const startPrivateEntry = () => {
    if (canSetPreviewPrivacy) onSetPreviewPrivacy?.(true);
    else setManualPrivacy(true);
  };
  const canExpand = macScreen || hasViewer && Boolean(frame || mediaStream || privacyMessage);
  const waiting = !session && !operation && desktopWaitReason(readiness);
  const loginCheck = waiting && desktopGuidance(readiness?.reasonCode)?.login ? onRefresh : undefined;
  const status = operation || (state === "revoked" ? "Control revoked"
    : leaseBlocked ? remaining === 0 ? "Control expired" : "Control expiry unknown"
      : controller ? "You have control" : state === "viewer" ? "View only"
        : state === "disconnected" || state === "failed" ? "Connection lost"
          : state === "connecting" ? "Connecting…" : state === "ready" ? "Reachable"
            : (!session && desktopGuidance(readiness?.reasonCode)?.title) || (readiness || error ? "Unavailable" : "Checking readiness…"));

  useLayoutEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;
    if (fullscreen) {
      if (typeof dialog.showModal === "function") {
        dialog.removeAttribute("open");
        dialog.showModal();
      } else {
        dialog.setAttribute("open", "");
      }
      returnFocus.current = true;
      fullscreenButton.current?.querySelector("button")?.focus();
    } else {
      if (returnFocus.current && dialog.open && typeof dialog.close === "function") dialog.close();
      dialog.setAttribute("open", "");
      if (returnFocus.current) fullscreenButton.current?.querySelector("button")?.focus();
      returnFocus.current = false;
    }
  }, [fullscreen]);

  useEffect(() => {
    if (!session && !macScreen && fullscreen && !operation) setFullscreen(false);
  }, [fullscreen, macScreen, operation, session]);

  useEffect(() => {
    if (!fullscreen || !coarsePointer) return;
    const orientation = window.screen.orientation as (ScreenOrientation & { lock?: (value: "landscape") => Promise<void> }) | undefined;
    if (!orientation?.lock) return;
    let active = true;
    let locked = false;
    void orientation.lock("landscape").then(() => {
      if (active) locked = true;
      else orientation.unlock();
    }).catch(() => undefined);
    return () => {
      active = false;
      if (locked) orientation.unlock();
    };
  }, [coarsePointer, fullscreen]);

  useEffect(() => {
    onPrivatePreview?.(manualPrivacy);
    return () => onPrivatePreview?.(false);
  }, [onPrivatePreview, manualPrivacy]);

  useEffect(() => {
    physicalKeys.current.clear();
    setModifiers([]);
  }, [controller, session?.leaseId, session?.leaseEpoch]);

  useEffect(() => {
    if (controller) return;
    setLoupe(false);
  }, [controller]);

  useEffect(() => {
    if (!fullscreen || options || deckHidden) return;
    const timer = window.setTimeout(() => {
      if (!toolsRef.current?.contains(document.activeElement)) setDeckHidden(true);
    }, idleControlsMs);
    return () => { window.clearTimeout(timer); };
  }, [fullscreen, options, deckHidden, activity]);

  const showDeck = () => {
    if (!fullscreen) return;
    setDeckHidden(false);
    setActivity((current) => current + 1);
  };

  const toggleOptions = () => {
    setConfirmRevoke(false);
    setOptions(!options);
  };

  useLayoutEffect(() => {
    if (options) optionsRef.current?.querySelector<HTMLButtonElement>("button:not(:disabled)")?.focus({ preventScroll: true });
  }, [confirmRevoke, options]);

  const releaseInput = () => {
    physicalKeys.current.clear();
    onReleaseInput?.();
  };

  const toggleFullscreen = () => {
    setOptions(false);
    setDeckHidden(false);
    releaseInput();
    setFullscreen(!fullscreen);
  };

  const sendKey = (key: string, kind: DesktopKeyKind) => {
    if (!controller) return;
    const latched = kind !== "up" ? modifiers.filter((modifier) => !key.startsWith(modifier)) : [];
    if (latched.length) setModifiers([]);
    onKeyInput?.(key, kind, latched);
  };

  const handleKeyboard = (event: KeyboardEvent<HTMLDivElement>) => {
    const { key, code, type, location } = event;
    // Code identifies a held key across modifier changes. Its browser layout
    // value determines the owner symbol when the key goes down.
    const identity = code && code !== "Unidentified" ? code : `${(location).toString()}:${key.toLowerCase()}`;
    const held = physicalKeys.current;
    if (type === "keyup") {
      const symbol = held.get(identity);
      if (!symbol) return;
      held.delete(identity);
      if (![...held.values()].includes(symbol)) sendKey(symbol, "up");
      return;
    }
    if (held.has(identity) || event.nativeEvent.isComposing || ["Dead", "Process", "Unidentified", "CapsLock", "AltGraph"].includes(key)) return;

    let symbol = key;
    if (["Shift", "Control", "Alt", "Meta"].includes(key)) {
      symbol = code === `${key}Right` ? code : `${key}Left`;
    } else if (key.length === 1) {
      if (!/^[ -~]$/.test(key)) return;
      const shortcut = (event.ctrlKey || event.altKey || event.metaKey || modifiers.some((modifier) => modifier !== "Shift")) &&
        !event.getModifierState("AltGraph");
      const letter = /^[a-z]$/i.test(key);
      const digit = /^[0-9]$/.test(key);
      const shiftHeld = [...held.values()].some((value) => value === "ShiftLeft" || value === "ShiftRight");

      const pairable = letter ? shortcut || /^[A-Z]$/.test(key) === shiftHeld : digit && (shortcut || !shiftHeld);
      if (key === " ") {
        symbol = "Space";
      } else if (pairable) {
        symbol = key.toLowerCase();
      } else {
        // Shift can select a different symbol on a different keyboard layout.
        // A printable press carries that character without replaying a US key.
        sendKey(key, shortcut ? "press" : "character");
        return;
      }
    }
    const alreadyHeld = [...held.values()].includes(symbol);
    held.set(identity, symbol);
    if (!alreadyHeld) sendKey(symbol, "down");
  };

  const connectionStatus = <>
    <span role={waiting ? "status" : undefined} className={controller ? "desktop-control-active" : undefined}>{status}</span>
    {displaySize && <span className="desktop-control-detail">{displaySize.width} × {displaySize.height}</span>}
    {latency !== undefined && <span className="desktop-control-detail" title={frame ? "Frame request time" : "Connection round trip"}>{latency} ms</span>}
    {session?.controller && remaining !== undefined && remaining > 0 && <span className="desktop-control-detail" aria-label="Time left on the desktop lease">{Math.floor(remaining / 60)}:{String(remaining % 60).padStart(2, "0")} left</span>}
  </>;

  const controls = (trackpad: ReactNode) => <div className="desktop-control-below" ref={toolsRef} onFocus={showDeck} onBlur={showDeck}>
      {!fullscreen && <div className="desktop-control-status">
        <WorkspacePaneStateStatus state={paneState} label="Remote desktop" />{connectionStatus}
        {controller && <Button type="button" size="lg" variant="ghost" className="desktop-control-end" aria-label="Release control" onClick={onReleaseControl} disabled={!onReleaseControl}>Release</Button>}
      </div>}
      {(state === "disconnected" || state === "failed") && !leaseBlocked && <div className="desktop-control-notice" role="status"><span>Desktop connection lost. Reconnect to start a new session and lease.</span><Button type="button" variant="secondary" onClick={onReconnect} disabled={Boolean(operation) || !onReconnect}>Reconnect</Button></div>}
      {leaseBlocked && onRenew && <div className="desktop-control-notice"><span>{remaining === 0 ? "The desktop lease expired." : "The owner did not provide a lease expiration."}</span><Button type="button" onClick={onRenew} disabled={Boolean(operation)}>Reopen with control</Button></div>}
      {controller && remaining !== undefined && remaining > 0 && remaining <= 90 && onRenew && <div className="desktop-control-notice"><span>More time needed?</span><Button type="button" variant="secondary" onClick={onRenew}>Extend session</Button></div>}
      {fullscreen && controller && deckHidden && <Button type="button" variant="secondary" className="desktop-control-grip" onClick={showDeck}>Show controls</Button>}
      {controller && (!fullscreen || !deckHidden) && <DesktopControlDeck key={`${session?.ref?.sessionId ?? ""}:${(session?.leaseEpoch ?? 0n).toString()}`} fullscreen={fullscreen} mode={mode} setMode={(next) => { releaseInput(); setSelectedMode(next); }} trackpad={trackpad} loupe={loupe} setLoupe={setLoupe}
        modifiers={modifiers} onToggleModifier={(modifier) => { setModifiers((current) => current.includes(modifier) ? current.filter((value) => value !== modifier) : [...current, modifier]); }}
        onKey={(key) => { sendKey(key, "press"); }} onSendText={onTypeText} unicodeText={unicodeText} privateTypingAllowed={privateTypingAllowed}
        canPausePreview={canSetPreviewPrivacy} onStartPrivateEntry={startPrivateEntry} />}
      {state === "viewer" && readOnly && <div className="desktop-control-notice">The computer shared its screen for viewing only. Close this session before requesting remote interaction.</div>}
      {state === "viewer" && !readOnly && onTakeControl && <div className="desktop-control-notice"><Button type="button" onClick={onTakeControl} disabled={Boolean(operation)}>Take control</Button></div>}
      {!fullscreen && <div className="desktop-control-footer">
        {controller && mode !== "trackpad" && <p>{mode === "scroll" ? "Drag to scroll · pinch to zoom" : "Tap to click · drag to pan · pinch to zoom"}</p>}
        <Button type="button" size="lg" variant="secondary" onClick={() => { setOptions(false); onClose?.(); }} disabled={Boolean(operation) || !onClose}>Done</Button>
      </div>}
    </div>;

  return <WorkspaceSurfacePane compact showHeader={false} label="Remote desktop" title={targetName} owner="device-control" canControl={controller || macScreen} onFocusChange={onSurfaceFocusChange} state={paneState}>
    <dialog
      ref={dialogRef}
      role={fullscreen ? "dialog" : "presentation"}
      aria-label={fullscreen ? `${targetName} remote desktop` : undefined}
      aria-modal={fullscreen || undefined}
      data-testid="desktop-pane"
      data-mac-login={macLogin ? true : undefined}
      data-fullscreen={fullscreen || undefined}
      data-keyboard-open={keyboardOpen || undefined}
      className="desktop-control-pane"
      onCancel={(event) => {
        event.preventDefault();
        if (confirmRevoke || options) { setConfirmRevoke(false); setOptions(false); }
        else if (fullscreen) toggleFullscreen();
      }}
      onKeyDown={(event) => {
        if (event.key !== "Escape" || !fullscreen && !options) return;
        event.preventDefault();
        event.stopPropagation();
        if (confirmRevoke || options) { setConfirmRevoke(false); setOptions(false); }
        else toggleFullscreen();
      }}
    >
      <div className="desktop-control-header">
        <div className="desktop-control-target">
          <Monitor aria-hidden="true" size={18} />
          <div><h2>{macLogin || fullscreen || !session ? targetName : "Remote desktop"}</h2><div className="desktop-control-meta">
            {macLogin ? <span role="status">{macScreen ? "Apple Screen Sharing" : "Waiting for sign-in"}</span>
              : (fullscreen || !hasViewer) && <><WorkspacePaneStateStatus state={paneState} label="Remote desktop" />{connectionStatus}</>}
          </div></div>
        </div>
        {!macLogin && displays.length > 1 && onSelectDisplay && <label className="desktop-control-display"><span className="sr-only">Display</span><select value={displayId || ""} disabled={Boolean(operation)} onChange={(event) => { onSelectDisplay(event.target.value); }}>
          {displays.map((item, index) => <option key={item.id} value={item.id}>{item.name || `Display ${(index + 1).toString()}`}</option>)}
        </select></label>}
        {fullscreen && controller && <Button type="button" className="desktop-control-release" size="lg" variant="ghost" aria-label="Release control" onClick={onReleaseControl} disabled={!onReleaseControl}>Release</Button>}
        {!macLogin && fullscreen && leaseBlocked && !operation && onClose && <Button type="button" size="lg" variant="ghost" onClick={onClose}>Close session</Button>}
        {(canExpand || fullscreen) && <span ref={fullscreenButton}><IconButton type="button" size="lg" surface="soft" aria-label={fullscreen ? "Exit full screen" : "Enter full screen"} title={fullscreen ? "Exit full screen (Esc)" : "Enter full screen"} onClick={toggleFullscreen}>
          {fullscreen ? <Minimize aria-hidden="true" /> : <Maximize aria-hidden="true" />}
        </IconButton></span>}
        {!macLogin && session && !blocked && <IconButton type="button" surface="ghost" aria-label="More desktop options" aria-expanded={options} onClick={toggleOptions}><MoreHorizontal aria-hidden="true" /></IconButton>}
      </div>
      <div className="desktop-control-notices">
      {!macLogin && error && <p role="alert" className="desktop-control-error">{error}</p>}
      {options && session && !blocked && <div className="desktop-control-options" ref={optionsRef} aria-label="Desktop session options">
        {confirmRevoke ? <>
          <p role="alert">Revoke control and end this desktop session?</p>
          <div className="desktop-control-actions">
            <Button type="button" variant="secondary" onClick={() => { setConfirmRevoke(false); }}>Cancel</Button>
            <Button type="button" variant="danger" onClick={() => { setConfirmRevoke(false); setOptions(false); onRevoke?.(); }} disabled={Boolean(operation) || !onRevoke}>Revoke session</Button>
          </div>
        </> : <>
          <Button type="button" variant="ghost" onClick={() => { setOptions(false); onReconnect?.(); }} disabled={Boolean(operation) || !onReconnect}>Reconnect</Button>
          {onRenew && (controller || leaseBlocked) && <Button type="button" variant="ghost" onClick={() => { setOptions(false); onRenew(); }} disabled={Boolean(operation)}>Reopen with control</Button>}
          {controller && readiness?.clipboardAllowed && <>
            {onClipboardToDesktop && <Button type="button" variant="ghost" onClick={onClipboardToDesktop}>Copy to desktop clipboard</Button>}
            {onClipboardFromDesktop && <Button type="button" variant="ghost" onClick={onClipboardFromDesktop}>Read desktop clipboard</Button>}
          </>}
          {canSetPreviewPrivacy && !ownerPaused && !previewChange && <Button type="button" variant="ghost" onClick={() => {
            setOptions(false);
            onSetPreviewPrivacy?.(true);
          }}>Pause desktop capture</Button>}
          {!canSetPreviewPrivacy && !manualPrivacy && !ownerPaused && <Button type="button" variant="ghost" onClick={() => { setManualPrivacy(true); setOptions(false); }}>{hidePreviewLabel}</Button>}
          {readiness?.reasonCode === "ready_manual_privacy" && !ownerPaused && canSetPreviewPrivacy &&
            <p className="desktop-control-detail">Pause desktop capture before opening a protected field.</p>}
          {onRevoke && <Button type="button" variant="ghost" onClick={() => { setConfirmRevoke(true); }} disabled={Boolean(operation)}>Revoke…</Button>}
          {lastAction && <p aria-label="Last confirmed desktop action">{lastAction}</p>}
          <details><summary>Connection details</summary><p aria-label="Desktop transport statistics">{stats ? `Frames ${(stats.framesSent).toString()} · dropped ${(stats.framesDropped).toString()} · bytes ${(stats.bytesSent).toString()} · rejected ${(stats.controlMessagesRejected + stats.dataMessagesRejected).toString()}` : session.codec || "Waiting for transport statistics"}</p></details>
        </>}
      </div>}
      </div>
      {macLogin ? <MacLogin key={macLogin.nodeId} {...macLogin} /> : hasViewer ? <RemoteSurfaceViewport
        className={`desktop-control-screen${fullscreen ? " desktop-control-screen-full" : ""}`}
        frame={privacyMessage ? undefined : frame}
        mediaStream={privacyMessage ? undefined : mediaStream}
        viewportSize={displaySize}
        mode={controller ? mode : "direct"}
        controller={controller}
        loupe={loupe && !privacyMessage}
        interactionKey={`${session?.ref?.sessionId ?? ""}:${(session?.leaseEpoch ?? 0n).toString()}:${session?.geometryRevision ?? ""}`}
        onInput={onInput}
        onKeyInput={handleKeyboard}
        onReleaseInput={releaseInput}
        onInteract={(phase) => { if (!deckHidden || phase === "pointerup") showDeck(); }}
        renderTrackpad={controls}
      >
        {(state === "connecting" || operation && !session) && <div className="desktop-control-connecting" role="status">{operation || "Connecting…"}</div>}
        {privacyMessage && <div className="desktop-control-private">
          <p role="status">{privacyMessage}</p>
          {previewChange && !previewChange.pending && canSetPreviewPrivacy && <Button type="button" variant="secondary"
            onClick={() => onSetPreviewPrivacy?.(previewChange.paused)}>{previewChange.paused ? "Retry pause" : "Retry resume"}</Button>}
          {!previewChange && ownerPaused && canSetPreviewPrivacy && <>
            {readiness?.reasonCode === "ready_manual_privacy" && <p>Leave the private field before resuming.</p>}
            <Button type="button" variant="secondary" onClick={() => onSetPreviewPrivacy?.(false)}>Resume desktop capture</Button>
          </>}
          {!previewChange && !ownerPaused && retainPreviewPrivacy && canSetPreviewPrivacy && <Button type="button" variant="secondary" onClick={() => onSetPreviewPrivacy?.(true)}>Pause desktop capture</Button>}
          {manualPrivacy && !previewChange && !ownerPaused && !retainPreviewPrivacy &&
            <Button type="button" variant="secondary" onClick={() => { setManualPrivacy(false); }}>Show preview</Button>}
        </div>}
      </RemoteSurfaceViewport> : readyToOpen ? <div className="desktop-control-entry">
        <DesktopScene state="ready" />
        <p>{needsConsent ? "For control, turn on Allow Remote Interaction. If you see Remember This Selection, leave it checked to reconnect. Then choose Share." :
          readOnly ? "This display is shared for viewing only." : display?.name || "A desktop display is ready."}</p>
        <div className="desktop-control-actions">
          {!readOnly && <Button type="button" onClick={onOpen} disabled={Boolean(operation) || !onOpen}>Open with control</Button>}
          <Button type="button" variant="secondary" onClick={onOpenViewer} disabled={Boolean(operation) || !onOpenViewer}>View only</Button>
          {!readOnly && onOpenWebRTC && <Button type="button" variant="ghost" onClick={onOpenWebRTC} disabled={Boolean(operation)}>Open with WebRTC</Button>}
        </div>
      </div> : blocked && (readiness || session || error) && <div className="desktop-control-entry">
        {loginCheck ? <DesktopLogin onCheck={loginCheck} /> : !session && <DesktopScene state={waiting ? "waiting" : "offline"} />}
        <p>{state === "revoked" ? "The controller lease was revoked. Close this session before reconnecting." : desktopRecovery(readiness)}</p>
        {waiting && <small className="desktop-control-auto">Checking automatically</small>}
        {!loginCheck && <div className="desktop-control-actions">
          {state !== "revoked" && <Button type="button" variant="secondary" onClick={onRefresh} disabled={Boolean(operation) || !onRefresh}>{waiting ? "Check now" : "Check readiness"}</Button>}
          {session && <Button type="button" variant="secondary" onClick={onClose} disabled={Boolean(operation) || !onClose}>Close session</Button>}
        </div>}
      </div>}
    </dialog>
  </WorkspaceSurfacePane>;
}
