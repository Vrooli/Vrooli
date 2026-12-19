import { AgentPresentation, type AgentView } from "./AgentPresentation";
import { useSurfaceZoom } from "./useSurfaceZoom";
import { useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";
import { useTranslation } from "react-i18next";
import { ArrowLeft, House, Loader2, Smartphone, Tv } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { mapSurfacePoint, type SurfaceBounds, type SurfaceSize } from "./remoteSurface";
import { deviceScreenBlocked, type DeviceControllerAction, type DeviceTarget } from "./workspaceTargetAPI";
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
  | DeviceKeyInput;

export type DeviceKeyInput = { kind: DeviceControllerAction };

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
  onInput: (input: DeviceInput) => Promise<void>;
}

export function NativeDeviceWorkspacePane({
  agentView, canvasRef, target, size, viewport = size, controller, busy, frameError, error, onRelease, onActivateSurface, onActivateTVKey, onRetry, onPrepare, onInput,
}: NativeDeviceWorkspacePaneProps) {
  const { t: translateRaw } = useTranslation();
  const t = translateRaw as (key: string) => string;
  const down = useRef<DeviceGesture>();
  const sending = useRef(false);
  const queued = useRef<{ send: () => void; at: number }>();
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
      queued.current = undefined;
      inputGeneration.current++;
    };
  }, [canActivate, canInput, canSendRemote, size?.width, size?.height, viewport?.width, viewport?.height, target.control_id, target.id]);
  useEffect(() => {
    if (controller) setInputError("");
  }, [controller]);

  const dispatchInput = async (input: DeviceInput): Promise<void> => {
    const generation = inputGeneration.current;
    sending.current = true;
    setInputError("");
    try {
      await onInput(input);
      inputFailureReporter.current.reset();
    } catch (failure) {
      if (generation === inputGeneration.current) {
        inputFailureReporter.current.report(failure, { target_id: target.id });
        queued.current = undefined;
        setInputError(failure instanceof Error ? failure.message : t(strings.nativeDeviceWorkspace.inputRejected));
      }
    } finally {
      sending.current = false;
    }
    const next = queued.current;
    queued.current = undefined;
    if (next && performance.now() - next.at <= maxQueuedInputAgeMs) next.send();
  };

  const queueDeviceInput = (input: DeviceInput) => {
    if (!sending.current) void dispatchInput(input);
    // Preserve a quick follow-up gesture without replaying a backlog of old taps.
    else queued.current ??= { send: () => { void dispatchInput(input); }, at: performance.now() };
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
          role={canActivate ? "button" : undefined} tabIndex={canActivate ? 0 : undefined}
          className={`block h-auto w-full object-contain focus-visible:outline focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-wc-accent ${canActivate ? "cursor-pointer" : ""}`}
          style={{
            transform: zoom.transform,
            width: size ? `min(100cqw, ${100 * size.width / size.height}cqh)` : undefined,
            touchAction: canInput || canActivate ? "none" : undefined,
            display: status ? "none" : undefined,
          }}
          onKeyDown={(event) => {
            if (!canActivate || event.repeat || !["Enter", " "].includes(event.key)) return;
            event.preventDefault();
            down.current = undefined;
            onActivateSurface?.();
          }}
          onPointerDown={(event) => {
            down.current = undefined;
            if ((!canInput && !canActivate) || !size || !viewport) return;
            if (!event.isPrimary || event.button !== 0) return;
            if (event.currentTarget.width !== size.width || event.currentTarget.height !== size.height) return;
            const bounds = event.currentTarget.getBoundingClientRect();
            const point = mapSurfacePoint(event.clientX, event.clientY, bounds, size, viewport);
            if (!point) return;
            down.current = { pointer: event.pointerId, clientX: event.clientX, clientY: event.clientY,
              point: { ...point, ...viewport }, frame: size, bounds, at: event.timeStamp, moved: false };
            event.currentTarget.setPointerCapture?.(event.pointerId);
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
      {!tv && !remote && !status && <nav aria-label={t(strings.nativeDeviceWorkspace.navigation)} className="flex shrink-0 justify-center gap-1 border-t border-wc-default bg-wc-surface-raised">
        <IconButton type="button" size="sm" disabled={!canInput} title={t(strings.nativeDeviceWorkspace.back)} aria-label={t(strings.nativeDeviceWorkspace.back)}
          onClick={() => queueDeviceInput({ kind: "back" })}><ArrowLeft aria-hidden="true" /></IconButton>
        <IconButton type="button" size="sm" disabled={!canInput} title={t(strings.nativeDeviceWorkspace.home)} aria-label={t(strings.nativeDeviceWorkspace.home)}
          onClick={() => queueDeviceInput({ kind: "home" })}><House aria-hidden="true" /></IconButton>
      </nav>}
      {(error || inputError) && <p role="alert" className="shrink-0 px-2 py-1 text-sm text-wc-text-primary">{error || inputError}</p>}
    </section>
  );
}
