import { useEffect, useRef, useState, type RefObject } from "react";
import { ArrowLeft, House, Loader2, Smartphone } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { mapSurfacePoint, type SurfaceSize } from "./remoteSurface";
import { deviceScreenBlocked, type DeviceTarget } from "./workspaceTargetAPI";

interface DeviceFramePoint extends SurfaceSize {
  x: number;
  y: number;
}

export type DeviceInput =
  | (DeviceFramePoint & { kind: "tap" })
  | (DeviceFramePoint & { kind: "swipe"; end_x: number; end_y: number; duration_ms: number })
  | { kind: "back" | "home" };

interface NativeDeviceWorkspacePaneProps {
  canvasRef: RefObject<HTMLCanvasElement>;
  target: DeviceTarget;
  size?: SurfaceSize;
  controller: boolean;
  busy: boolean;
  frameError: boolean;
  error?: string;
  onRelease: () => void;
  onRetry: () => void;
  onPrepare?: () => void;
  onInput: (input: DeviceInput) => Promise<void>;
}

export function NativeDeviceWorkspacePane({
  canvasRef, target, size, controller, busy, frameError, error, onRelease, onRetry, onPrepare, onInput,
}: NativeDeviceWorkspacePaneProps) {
  const down = useRef<{ pointer: number; clientX: number; clientY: number; point: DeviceFramePoint; size: SurfaceSize; at: number }>();
  const sending = useRef(false);
  const [inputPending, setInputPending] = useState(false);
  const [inputError, setInputError] = useState("");
  const connected = target.availability === "ready";
  const offlineEmulator = !connected && target.kind === "emulator";
  const blocked = deviceScreenBlocked(target);
  const prepare = connected && blocked ? onPrepare : undefined;
  const canInput = connected && !blocked && Boolean(size) && controller && target.can_control !== false && !frameError && !busy;
  const screenUnavailable = connected && (frameError || target.can_observe === false);
  const recoveringEmulator = connected && target.kind === "emulator" && (blocked || screenUnavailable) && target.driver === "idle";
  const status = offlineEmulator ? "Emulator offline. Start its profile to resume Live." :
    !connected ? (target.connection_issue === "authorization_required"
    ? "Approve the debugging prompt on Android, then check again."
    : "Device offline. Reconnect it to Device Control to resume.") :
    target.screen_state === "off" ? prepare ? "Android screen is off." : "Android screen is off. Wake the device and unlock it if prompted." :
    target.lock_state === "locked" ? prepare ? "Android is locked." : "Android is locked. Unlock the device to resume Live." :
    screenUnavailable ? "Live screen unavailable." : size ? undefined : "Opening the live device screen…";
  const connection = !connected ? "Offline" : status ? "Connected" : "Live";
  const recoveryLabel = prepare ? busy ? "Preparing device…" :
    target.screen_state === "off" ? target.lock_state === "locked" ? "Wake and unlock" : "Wake device" : "Unlock device" :
    offlineEmulator ? "Start an emulator" : recoveringEmulator ? blocked ? "Wake emulator" : "Reconnect emulator" :
    !connected && !target.connection_issue ? "Reconnect device" : "Check device";
  const frameHeight = "min(64dvh, 40rem)";
  const aspect = size ? size.width / size.height : 9 / 16;
  useEffect(() => {
    if (!canInput) down.current = undefined;
  }, [canInput]);
  useEffect(() => {
    if (controller) setInputError("");
  }, [controller]);

  const sendInput = (input: DeviceInput) => {
    if (!canInput || sending.current) return;
    sending.current = true;
    setInputPending(true);
    setInputError("");
    void onInput(input).catch((failure: unknown) => {
      setInputError(failure instanceof Error ? failure.message : "The device rejected the input.");
    }).finally(() => {
      sending.current = false;
      setInputPending(false);
    });
  };

  return (
    <section aria-label="Live device" className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm text-wc-text-secondary">{target.kind === "emulator" ? "Emulator" : "Physical device"} · {connection}</span>
        {controller && <Button type="button" variant="secondary" disabled={busy} onClick={onRelease}>Release control</Button>}
      </div>
      <div className={`mx-auto max-w-full overflow-hidden rounded-xl border border-wc-default ${status ? "w-full bg-wc-surface-raised" : "bg-black"}`}
        style={status ? undefined : { width: `calc(${frameHeight} * ${aspect})`, aspectRatio: aspect }}>
        <canvas ref={canvasRef} aria-label="Live device frame" hidden={Boolean(status)}
          className="block h-full w-full object-contain" style={{ touchAction: canInput ? "none" : undefined, display: status ? "none" : undefined }}
          onPointerDown={(event) => {
            if (!canInput || sending.current || !size || !event.isPrimary || event.button !== 0) return;
            const bounds = event.currentTarget.getBoundingClientRect();
            const point = mapSurfacePoint(event.clientX, event.clientY, bounds, size, size);
            if (!point) return;
            down.current = { pointer: event.pointerId, clientX: event.clientX, clientY: event.clientY, point: { ...point, ...size }, size, at: event.timeStamp };
            event.currentTarget.setPointerCapture?.(event.pointerId);
          }}
          onPointerCancel={(event) => { if (down.current?.pointer === event.pointerId) down.current = undefined; }}
          onLostPointerCapture={(event) => { if (down.current?.pointer === event.pointerId) down.current = undefined; }}
          onPointerUp={(event) => {
            const start = down.current;
            if (!start || start.pointer !== event.pointerId) return;
            down.current = undefined;
            if (!canInput || !size || start.size !== size) return;
            if (Math.hypot(event.clientX - start.clientX, event.clientY - start.clientY) <= 12) {
              sendInput({ kind: "tap", ...start.point });
              return;
            }
            const end = mapSurfacePoint(event.clientX, event.clientY, event.currentTarget.getBoundingClientRect(), size, size, true);
            if (!end || (end.x === start.point.x && end.y === start.point.y)) return;
            const duration = Math.max(100, Math.min(1_000, Math.round(event.timeStamp - start.at)));
            sendInput({ kind: "swipe", ...start.point, end_x: end.x, end_y: end.y, duration_ms: duration });
          }} />
        {status && <div className="flex min-h-36 flex-col items-center justify-center gap-3 px-4 py-6 text-center">
          <span className="grid size-9 place-items-center rounded-lg bg-wc-accent/10 text-wc-accent">
            {busy || (!size && connected && !blocked && !screenUnavailable) ?
              <Loader2 className="size-4 animate-spin motion-reduce:animate-none" aria-hidden="true" /> : <Smartphone className="size-4" aria-hidden="true" />}
          </span>
          <p role="status" className="max-w-sm text-sm text-wc-text-secondary">{status}</p>
          {(!connected || screenUnavailable || blocked) && (
            <Button type="button" variant={prepare || recoveringEmulator ? "primary" : "secondary"} disabled={busy} onClick={prepare ?? onRetry}>
              {recoveryLabel}
            </Button>
          )}
        </div>}
      </div>
      {!status && <nav aria-label="Android navigation" className="flex justify-center gap-2">
        <Button type="button" variant="secondary" size="sm" disabled={!canInput || inputPending}
          aria-label="Android Back" icon={<ArrowLeft aria-hidden="true" />} onClick={() => sendInput({ kind: "back" })}>Back</Button>
        <Button type="button" variant="secondary" size="sm" disabled={!canInput || inputPending}
          aria-label="Android Home" icon={<House aria-hidden="true" />} onClick={() => sendInput({ kind: "home" })}>Home</Button>
      </nav>}
      {(error || inputError) && <p role="alert" className="text-sm text-wc-text-primary">{error || inputError}</p>}
    </section>
  );
}
