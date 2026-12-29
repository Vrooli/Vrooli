import { AgentPresentation, type AgentView } from "./AgentPresentation";
import { DeviceKeyboard } from "./DeviceKeyboard";
import { useSurfaceZoom } from "./useSurfaceZoom";
import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { ArrowLeft, House, Loader2, Smartphone, Tv } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { mapSurfacePoint, type SurfaceBounds, type SurfaceSize } from "./remoteSurface";
import { deviceScreenBlocked, type DeviceControllerAction, type DeviceTarget } from "./workspaceTargetAPI";
import { isWorkspaceNavigationKey } from "./workspaceSurfaceContract";
import { FloatingTVRemote } from "./FloatingTVRemote";
import { strings } from "../../consts/strings";
import { createFailureSequenceReporter } from "../../lib/errors";

interface DeviceFramePoint extends SurfaceSize {
  x: number;
  y: number;
}

export type DeviceInput =
  | (DeviceFramePoint & { kind: "tap" })
  | (DeviceFramePoint & { kind: "swipe"; end_x: number; end_y: number; duration_ms: number })
  | DeviceKeyInput
  | { kind: "text"; text: string }
  | { kind: "key"; key: string };

export type DeviceKeyInput = { kind: DeviceControllerAction };

const DEVICE_TEXT_LIMIT_BYTES = 4096;
const androidKeyCodes: Record<string, string> = {
  ArrowLeft: "KEYCODE_DPAD_LEFT",
  ArrowUp: "KEYCODE_DPAD_UP",
  ArrowRight: "KEYCODE_DPAD_RIGHT",
  ArrowDown: "KEYCODE_DPAD_DOWN",
  Backspace: "KEYCODE_DEL",
  Escape: "KEYCODE_BACK",
  Enter: "KEYCODE_ENTER",
  Tab: "KEYCODE_TAB",
  " ": "KEYCODE_SPACE",
  Delete: "KEYCODE_FORWARD_DEL",
  Home: "KEYCODE_HOME",
  End: "KEYCODE_MOVE_END",
  PageUp: "KEYCODE_PAGE_UP",
  PageDown: "KEYCODE_PAGE_DOWN",
};

function deviceInputForKey(key: string, modifiers: { ctrlKey: boolean; altKey: boolean; metaKey: boolean }, tv: boolean): DeviceInput | undefined {
  if (modifiers.ctrlKey || modifiers.altKey || modifiers.metaKey) return undefined;
  const code = androidKeyCodes[key];
  if (code) {
    const keyCode = tv && key === "Enter" ? "KEYCODE_DPAD_CENTER" : code;
    return { kind: "key", key: keyCode };
  }
  if (Array.from(key).length === 1 && !/\p{C}/u.test(key)) return { kind: "text", text: key };
  return undefined;
}

interface DeviceGesture {
  pointer: number;
  clientX: number;
  clientY: number;
  point: DeviceFramePoint;
  frame: SurfaceSize;
  bounds: SurfaceBounds;
  at: number;
  moved: boolean;
}

const tapSlop = 12;
const maxQueuedInputAgeMs = 400;

function sameBounds(previous: SurfaceBounds, current: SurfaceBounds) {
  return previous.left === current.left && previous.top === current.top &&
    previous.width === current.width && previous.height === current.height;
}

function movedPastTap(start: DeviceGesture, clientX: number, clientY: number) {
  return Math.hypot(clientX - start.clientX, clientY - start.clientY) > tapSlop;
}

interface NativeDeviceWorkspacePaneProps {
  agentView?: AgentView;
  canvasRef: RefObject<HTMLCanvasElement>;
  target: DeviceTarget;
  size?: SurfaceSize;
  viewport?: SurfaceSize;
  controller: boolean;
  busy: boolean;
  frameError: boolean;
  error?: string;
  onRelease?: () => void;
  onActivateSurface?: (input?: DeviceInput, frame?: SurfaceSize) => void;
  onActivateTVKey?: (input: DeviceKeyInput) => void;
  onRetry: () => void;
  onPrepare?: () => void;
  keyboardOpen?: boolean;
  onKeyboardOpenChange?: (open: boolean) => void;
  onInput: (input: DeviceInput) => Promise<void>;
}

export function NativeDeviceWorkspacePane({
  agentView, canvasRef, target, size, viewport = size, controller, busy, frameError, error, onRelease, onActivateSurface, onActivateTVKey, onRetry, onPrepare, keyboardOpen, onKeyboardOpenChange, onInput,
}: NativeDeviceWorkspacePaneProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const down = useRef<DeviceGesture>();
  const sending = useRef(false);
  const queued = useRef<Array<{ input: DeviceInput; at: number; resolve?: (accepted: boolean) => void }>>([]);
  const inputGeneration = useRef(0);
  const inputFailureReporter = useRef(createFailureSequenceReporter("device.input.send"));
  const [inputError, setInputError] = useState("");
  const connected = target.availability === "ready";
  const tv = target.device_class === "tv";
  const DeviceIcon = tv ? Tv : Smartphone;
  const offlineEmulator = !connected && target.kind === "emulator";
  const blocked = deviceScreenBlocked(target);
  const prepare = connected && blocked ? onPrepare : undefined;
  const screenUnavailable = connected && (frameError || target.can_observe === false);
  const live = connected && !blocked && !screenUnavailable && Boolean(size);
  const canInteract = live && target.can_control !== false && !busy;
  const canInput = canInteract && controller;
  const remote = target.controller?.layout === "tv-remote" && connected && !blocked && target.can_control === true
    ? target.controller : undefined;
  const canUseRemote = Boolean(remote) && !busy;
  const canSendRemote = canUseRemote && controller;
  const canActivateRemote = canUseRemote && target.driver === "idle" && Boolean(onActivateTVKey);
  const canActivate = canInteract && !controller && target.driver === "idle" && Boolean(onActivateSurface);
  const recoveringEmulator = connected && target.kind === "emulator" && (blocked || screenUnavailable) && target.driver === "idle";
  const statusKey = offlineEmulator ? "emulatorOffline" : !connected ? (target.connection_issue === "authorization_required"
    ? "approveDebugging" : "deviceOffline") :
    target.screen_state === "off" ? tv ? "tvStandby" : prepare ? "deviceScreenOff" : "wakeDeviceToContinue" :
    target.lock_state === "locked" ? prepare ? "androidLocked" : "unlockToResume" :
    screenUnavailable ? "liveUnavailable" : size ? undefined : "openingLive";
  const status = statusKey ? t(`nativeDeviceWorkspace.status.${statusKey}`) : undefined;
  const recoveryKey = prepare ? busy ? "preparingDevice" :
    target.screen_state === "off" ? target.lock_state === "locked" ? "wakeUnlock" : tv ? "wakeTV" : "wakeDevice" : "unlockDevice" :
    offlineEmulator ? "startEmulator" : recoveringEmulator ? blocked ? "wakeEmulator" : "reconnectEmulator" :
    !connected && !target.connection_issue ? "reconnectDevice" :
    screenUnavailable && !blocked ? "retryLiveView" : "checkDevice";
  const recoveryLabel = t(`nativeDeviceWorkspace.action.${recoveryKey}`);
  useEffect(() => { inputFailureReporter.current.reset(); }, [target.id]);
  useLayoutEffect(() => {
    down.current = undefined;
    return () => {
      for (const item of queued.current.splice(0)) item.resolve?.(false);
      inputGeneration.current++;
    };
  }, [canActivate, canInput, canSendRemote, size?.width, size?.height, viewport?.width, viewport?.height, target.control_id, target.id]);
  useEffect(() => {
    if (controller) setInputError("");
  }, [controller]);
  useEffect(() => {
    if (keyboardOpen && !canInput) onKeyboardOpenChange?.(false);
  }, [canInput, keyboardOpen, onKeyboardOpenChange]);

  const dispatchInput = async (input: DeviceInput): Promise<boolean> => {
    const generation = inputGeneration.current;
    sending.current = true;
    setInputError("");
    let accepted = true;
    try {
      await onInput(input);
      inputFailureReporter.current.reset();
    } catch (failure) {
      accepted = false;
      if (generation === inputGeneration.current) {
        inputFailureReporter.current.report(failure, { target_id: target.id });
        for (const item of queued.current.splice(0)) item.resolve?.(false);
        setInputError(failure instanceof Error ? failure.message : t(strings.nativeDeviceWorkspace.inputRejected));
      }
    } finally {
      sending.current = false;
    }
    while (queued.current.length) {
      const next = queued.current.shift();
      if (!next) break;
      const keyboard = next.input.kind === "text" || next.input.kind === "key";
      const ageLimit = keyboard ? 5000 : maxQueuedInputAgeMs;
      if (performance.now() - next.at > ageLimit) {
        next.resolve?.(false);
        continue;
      }
      void dispatchInput(next.input).then((ok) => { next.resolve?.(ok); });
      break;
    }
    return accepted;
  };

  const submitDeviceInput = (input: DeviceInput): Promise<boolean> => {
    if (!sending.current) return dispatchInput(input);
    if (queued.current.length >= 64) return Promise.resolve(false);
    // Preserve a quick follow-up gesture without replaying a backlog of old
    // taps. Keyboard events are ordered because typing can outrun one request.
    const keyboard = input.kind === "text" || input.kind === "key";
    if (!keyboard && queued.current.length > 0) return Promise.resolve(false);
    return new Promise((resolve) => {
      queued.current.push({ input, at: performance.now(), resolve });
    });
  };

  const queueDeviceInput = (input: DeviceInput) => {
    void submitDeviceInput(input);
  };

  const sendDeviceText = async (text: string): Promise<boolean> => {
    if (!canInput || !text) return false;
    if (new TextEncoder().encode(text).byteLength > DEVICE_TEXT_LIMIT_BYTES) {
      setInputError(t(strings.nativeDeviceWorkspace.textTooLarge));
      return false;
    }
    return submitDeviceInput({ kind: "text", text });
  };

  const sendDeviceKey = (key: string) => {
    if (!canInput) return;
    const input = deviceInputForKey(key, { ctrlKey: false, altKey: false, metaKey: false }, tv);
    if (input) queueDeviceInput(input);
  };

  const handleCanvasKeyDown = (event: KeyboardEvent<HTMLCanvasElement>) => {
    if (canActivate) {
      if (event.repeat || !["Enter", " "].includes(event.key)) return;
      event.preventDefault();
      down.current = undefined;
      onActivateSurface?.();
      return;
    }
    if (!canInput || event.nativeEvent.isComposing || isWorkspaceNavigationKey(event)) return;
    const input = deviceInputForKey(event.key, event, tv);
    if (!input) return;
    event.preventDefault();
    event.stopPropagation();
    queueDeviceInput(input);
  };

  const zoom = useSurfaceZoom(status ? undefined : target.id, () => { down.current = undefined; });
  const sendTVKey = (kind: DeviceControllerAction, physical = false) => {
    if (canSendRemote) {
      if (physical) {
        if (!sending.current) void dispatchInput({ kind });
      } else queueDeviceInput({ kind });
    } else if (canActivateRemote) onActivateTVKey?.({ kind });
  };

  return (
    <section aria-label={t(strings.nativeDeviceWorkspace.liveDevice)} className="flex h-full min-h-0 flex-col">
      {controller && onRelease && <div className="flex shrink-0 justify-end px-2 py-1">
        <Button type="button" variant="secondary" size="sm" disabled={busy} onClick={onRelease}>{t(strings.nativeDeviceWorkspace.releaseControl)}</Button>
      </div>}
      <div {...zoom.handlers} data-preview-status={status ? true : undefined} className={`wc-device-screen relative grid min-h-0 flex-1 place-items-center overflow-hidden [container-type:size] ${status ? "bg-wc-surface-base" : "bg-black"}`}>
        <canvas ref={canvasRef} aria-label={t(strings.nativeDeviceWorkspace.liveFrame)} hidden={Boolean(status)}
          role={canActivate ? "button" : undefined} tabIndex={canActivate || canInput ? 0 : undefined}
          className={`block h-auto w-full object-contain focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-wc-accent ${canActivate ? "cursor-pointer" : ""}`}
          style={{
            transform: zoom.transform,
            width: size ? `min(100cqw, ${String(100 * size.width / size.height)}cqh)` : undefined,
            touchAction: canInput || canActivate ? "none" : undefined,
            display: status ? "none" : undefined,
          }}
          onKeyDown={handleCanvasKeyDown}
          onPointerDown={(event) => {
            down.current = undefined;
            if ((!canInput && !canActivate) || !size || !viewport) return;
            if (!event.isPrimary || event.button !== 0) return;
            if (event.currentTarget.width !== size.width || event.currentTarget.height !== size.height) return;
            event.currentTarget.focus({ preventScroll: true });
            const bounds = event.currentTarget.getBoundingClientRect();
            const point = mapSurfacePoint(event.clientX, event.clientY, bounds, size, viewport);
            if (!point) return;
            down.current = { pointer: event.pointerId, clientX: event.clientX, clientY: event.clientY,
              point: { ...point, ...viewport }, frame: size, bounds, at: event.timeStamp, moved: false };
            if (typeof event.currentTarget.setPointerCapture === "function") event.currentTarget.setPointerCapture(event.pointerId);
          }}
          onPointerMove={(event) => {
            const start = down.current;
            if (start?.pointer === event.pointerId && movedPastTap(start, event.clientX, event.clientY)) start.moved = true;
          }}
          onPointerCancel={(event) => { if (down.current?.pointer === event.pointerId) down.current = undefined; }}
          onLostPointerCapture={(event) => { if (down.current?.pointer === event.pointerId) down.current = undefined; }}
          onPointerUp={(event) => {
            const start = down.current;
            if (!start || start.pointer !== event.pointerId) return;
            down.current = undefined;
            if ((!canInput && !canActivate) || !size || !viewport ||
                start.frame.width !== size.width || start.frame.height !== size.height ||
                start.point.width !== viewport.width || start.point.height !== viewport.height) return;
            if (event.currentTarget.width !== size.width || event.currentTarget.height !== size.height) return;
            const bounds = event.currentTarget.getBoundingClientRect();
            if (!sameBounds(start.bounds, bounds)) return;
            const endedBeyondTap = movedPastTap(start, event.clientX, event.clientY);
            if (!endedBeyondTap) {
              if (start.moved) return;
              if (!mapSurfacePoint(event.clientX, event.clientY, bounds, size, viewport)) return;
              const tap = { kind: "tap", ...start.point } as const;
              if (canActivate) onActivateSurface?.(tap, viewport);
              else queueDeviceInput(tap);
              return;
            }
            const end = mapSurfacePoint(event.clientX, event.clientY, bounds, size, viewport, true);
            if (!end || (end.x === start.point.x && end.y === start.point.y)) return;
            const duration = Math.max(100, Math.min(1_000, Math.round(event.timeStamp - start.at)));
            const swipe = { kind: "swipe", ...start.point, end_x: end.x, end_y: end.y, duration_ms: duration } as const;
            if (canActivate) onActivateSurface?.(swipe, viewport);
            else queueDeviceInput(swipe);
          }} />
        {agentView && !status && !controller && !busy && !frameError && target.can_observe !== false &&
          target.driver === "agent" && size && viewport && <AgentPresentation source={agentView}
            frame={size} viewport={viewport} transform={zoom.transform} />}
        {status && <div className="wc-device-screen-status flex flex-col items-center justify-center gap-3 px-4 py-3 text-center">
          <span className="wc-device-status-icon grid size-9 place-items-center rounded-lg bg-wc-accent/10 text-wc-accent">
            {busy || (!size && connected && !blocked && !screenUnavailable) ?
              <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <DeviceIcon className="size-4" aria-hidden="true" />}
          </span>
          <p role="status" className="max-w-sm text-sm text-wc-text-secondary">{status}</p>
          {(!connected || screenUnavailable || blocked) && (
            <Button type="button" variant={prepare || recoveringEmulator ? "primary" : "secondary"} disabled={busy} onClick={prepare ?? onRetry}>
              {recoveryLabel}
            </Button>
          )}
        </div>}
        {zoom.controls}
        {remote && <FloatingTVRemote key={remote.id} targetKey={target.id} profile={remote}
          available={canSendRemote || canActivateRemote} onAction={sendTVKey} />}
      </div>
      {canInput && (keyboardOpen ?? false) && <DeviceKeyboard onSend={sendDeviceText} onKey={sendDeviceKey} />}
      {!tv && !remote && !status && <nav aria-label={t(strings.nativeDeviceWorkspace.navigation)} className="flex shrink-0 justify-center gap-1 border-t border-wc-default bg-wc-surface-raised">
        <IconButton type="button" size="sm" disabled={!canInput} title={t(strings.nativeDeviceWorkspace.back)} aria-label={t(strings.nativeDeviceWorkspace.back)}
          onClick={() => { queueDeviceInput({ kind: "back" }); }}><ArrowLeft aria-hidden="true" /></IconButton>
        <IconButton type="button" size="sm" disabled={!canInput} title={t(strings.nativeDeviceWorkspace.home)} aria-label={t(strings.nativeDeviceWorkspace.home)}
          onClick={() => { queueDeviceInput({ kind: "home" }); }}><House aria-hidden="true" /></IconButton>
      </nav>}
      {(error || inputError) && <p role="alert" className="shrink-0 px-2 py-1 text-sm text-wc-text-primary">{error || inputError}</p>}
    </section>
  );
}
