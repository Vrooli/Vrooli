import { useEffect, useLayoutEffect, useRef, type PointerEvent, type KeyboardEvent, type RefObject } from "react";
import { MousePointer2 } from "lucide-react";
import type { Surface, Point, Size } from "../api/surfaces";
import { usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import { Failure, Loading } from "../components/Feedback";
import { Cover } from "../devices/Cover";
import { nameOf, typeOf } from "../devices/identity";
import { isPhoneViewport, keyCommand, logicalPoint, modifiers, pointer, touch, viewport, type Button } from "./inputs";
import { AgentPresentation } from "./AgentPresentation";
import type { Control } from "./useControl";
import type { Viewer } from "./useViewer";
import { LockScreen } from "./LockScreen";

interface Press {
  id: number;
  start: Point;
  last: Point;
  size: Size;
  button: Button;
  at: number;
  dragged: boolean;
  touch: boolean;
  nativeTouch: boolean;
  clickCount?: 2 | 3;
  revision?: string;
}

export function Display({
  surface,
  control,
  viewer,
  description,
  obscured,
  checking,
  activity,
}: {
  activity: RefObject<HTMLSpanElement>;
  obscured?: boolean;
  // The device's state is being read again, so a stopped picture is not yet a failure.
  checking?: boolean;
  description: string;
  surface: Surface;
  control: Control;
  viewer: Viewer;
}) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const { send, enabled } = control;
  const { view, canvas, mark, cursor, pulse } = viewer;
  const { size } = view;
  const gesture = useRef<Press>();
  // Refreshing surface metadata changes the sender, but does not end a press.
  const currentSend = useRef(send);
  useLayoutEffect(() => { currentSend.current = send; }, [send]);
  const [width, height] = [size?.width ?? 16, size?.height ?? 9];
  const supports = (kind: string) => surface.capabilities.includes(kind);
  const pointing = supports("pointer");
  const atomic = supports("atomic-pointer");
  const scrolling = supports("wheel");
  const interactive = enabled && !!size && (pointing || supports("tap") || supports("swipe"));
  const keyboard = enabled && (supports("keyboard") || supports("key") || supports("text"));

  function down(event: PointerEvent<HTMLCanvasElement>) {
    // A pinch is not a swipe. Do not turn either finger into an action.
    if (!event.isPrimary && event.pointerType === "touch" && gesture.current?.nativeTouch) {
      gesture.current = undefined;
      mark();
      return;
    }
    if (!interactive || gesture.current || !event.isPrimary) return;
    // A secondary or auxiliary click must not turn into a primary tap.
    if ((!pointing && event.button !== 0) || event.button < 0 || event.button > 2) return;
    if (atomic && (event.button === 1 || modifiers(event).length > 0)) return;
    const point = logicalPoint(event.currentTarget.getBoundingClientRect(), size, event.clientX, event.clientY);
    event.currentTarget.focus({ preventScroll: true });
    event.currentTarget.setPointerCapture(event.pointerId);
    const button = event.button === 2 ? "right" : event.button === 1 ? "middle" : "left";
    gesture.current = {
      id: event.pointerId,
      start: point,
      last: point,
      size,
      button,
      at: performance.now(),
      dragged: false,
      touch: event.pointerType === "touch",
      nativeTouch: !atomic && surface.kind === "browser" && event.pointerType === "touch" && isPhoneViewport(size),
      revision: viewer.painted.current?.revision,
    };
    mark(point, "press");
  }

  function move(event: PointerEvent<HTMLCanvasElement>) {
    if (!interactive || !event.isPrimary) return;
    const point = logicalPoint(event.currentTarget.getBoundingClientRect(), size, event.clientX, event.clientY);
    const press = gesture.current;
    if (press && press.id !== event.pointerId) return;
    mark(point, press ? "press" : "hover");
    if (!press) {
      if (control.mine && pointing && !event.buttons && event.pointerType !== "touch" && (!atomic || !modifiers(event).length))
        send(pointer("move", point, size, "left", modifiers(event)));
      return;
    }
    const touchScroll = press.touch && scrolling;
    if (!press.dragged && Math.hypot(point.x - press.start.x, point.y - press.start.y) > (press.touch ? 8 : 3)) {
      if (pointing && !atomic && !touchScroll && !press.nativeTouch)
        send(pointer("down", press.start, size, press.button, modifiers(event)));
      press.dragged = true;
    }
    if (!press.dragged || press.nativeTouch) return;
    if (touchScroll) {
      send({
        type: "wheel",
        ...press.start,
        ...viewport(size),
        delta_x: press.last.x - point.x,
        delta_y: press.last.y - point.y,
      });
    } else if (pointing && !atomic) send(pointer("move", point, size, press.button, modifiers(event)));
    press.last = point;
  }

  function up(event: PointerEvent<HTMLCanvasElement>) {
    const press = gesture.current;
    if (!press || press.id !== event.pointerId || !size) return;
    gesture.current = undefined;
    if (press.revision !== viewer.painted.current?.revision) {
      mark();
      return;
    }
    const point = logicalPoint(event.currentTarget.getBoundingClientRect(), size, event.clientX, event.clientY);
    if (press.dragged || !(pointing || supports("tap"))) mark(press.touch ? undefined : point);
    else mark(point, press.touch ? "tap" : "click");
    if (pointing) {
      if (press.nativeTouch) {
        const command = touch(press.start, point, press.size, performance.now() - press.at, press.dragged);
        if (command) send(command);
        return;
      }
      if (press.dragged && press.touch && scrolling) return;
      if (press.dragged && atomic) {
        if (press.button === "left" && (point.x !== press.start.x || point.y !== press.start.y))
          send({ type: "pointer", action: "drag", button: "left", ...press.start, ...viewport(size), x2: point.x, y2: point.y });
        return;
      }
      send(
        pointer(
          press.dragged ? "up" : "click",
          point,
          size,
          press.button,
          atomic ? [] : modifiers(event),
          atomic && press.button !== "left" ? undefined : press.clickCount,
        ),
      );
    } else if (press.dragged && supports("swipe") && (point.x !== press.start.x || point.y !== press.start.y)) {
      send({
        type: "swipe",
        ...press.start,
        ...size,
        x2: point.x,
        y2: point.y,
        duration_ms: Math.max(1, Math.min(1000, Math.round(performance.now() - press.at))),
      });
    } else if (!press.dragged && supports("tap")) send({ type: "tap", ...point, ...size });
  }

  function onKey(event: KeyboardEvent<HTMLCanvasElement>) {
    if (!keyboard || event.nativeEvent.isComposing) return;
    if (event.key === "Escape") {
      event.currentTarget.blur();
      return;
    }
    const command = keyCommand(surface, event.key, modifiers(event), control.routes.input);
    if (!command) return;
    event.preventDefault();
    event.stopPropagation();
    send(command);
  }

  useEffect(() => {
    const el = canvas.current;
    if (!el || !size || !interactive) return;
    const end = () => {
      const press = gesture.current;
      gesture.current = undefined;
      if (pointing && !atomic && press?.dragged && !press.nativeTouch && !(press.touch && scrolling))
        currentSend.current(pointer("up", press.last, press.size, press.button));
      mark();
    };
    const release = () => {
      if (gesture.current) end();
    };
    const wheel = (event: WheelEvent) => {
      if (!scrolling || event.ctrlKey || document.activeElement !== el) return;
      event.preventDefault();
      const point = logicalPoint(el.getBoundingClientRect(), size, event.clientX, event.clientY);
      const unit =
        (prefs.invertScroll ? -1 : 1) * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? size.height : 1);
      currentSend.current({
        type: "wheel",
        ...point,
        ...viewport(size),
        delta_x: event.deltaX * unit,
        delta_y: event.deltaY * unit,
      });
    };
    el.addEventListener("wheel", wheel, { passive: false });
    el.addEventListener("lostpointercapture", release);
    el.addEventListener("pointercancel", end);
    window.addEventListener("blur", end);
    return () => {
      end();
      window.removeEventListener("blur", end);
      el.removeEventListener("wheel", wheel);
      el.removeEventListener("pointercancel", end);
      el.removeEventListener("lostpointercapture", release);
    };
  }, [canvas, interactive, size, pointing, atomic, scrolling, mark, prefs.invertScroll, control.mine, surface.id, surface.control_id]);

  // Only a device that is asleep or locked has state to show on its picture.
  const idle = surface.availability === "ready" && (surface.lock_state === "locked" || surface.screen_state === "off");
  if (!viewer.observable)
    return (
      <div className="remote-cover">
        <Cover
          kind={typeOf(surface)}
          id={surface.id}
          hidden={prefs.privateCovers || prefs.devices[surface.id]?.cover === "private"}
        >
          {idle && <LockScreen surface={surface} />}
        </Cover>
      </div>
    );
  const label = t(strings.live.screen, { name: nameOf(surface, prefs) });
  return (
    <div className="display">
      <div
        className="screen"
        style={{
          aspectRatio: width / height,
          maxWidth: `calc(var(--max-screen-height) * ${width / height})`,
        }}
      >
        <canvas
          ref={canvas}
          aria-label={label}
          aria-describedby="screen-hint"
          className={interactive ? "interactive" : undefined}
          data-cursor={prefs.cursor}
          tabIndex={keyboard || interactive ? 0 : -1}
          onKeyDown={onKey}
          onPointerDown={down}
          onMouseDown={(event) => {
            // PointerEvent.detail is zero. Only the paired trusted mouse
            // event supplies the browser's multi-click ordinal.
            const press = gesture.current;
            if (
              surface.kind === "browser" &&
              press &&
              !press.touch &&
              event.nativeEvent.isTrusted &&
              event.button === 0 &&
              (event.detail === 2 || event.detail === 3)
            )
              press.clickCount = event.detail;
          }}
          onPointerMove={move}
          onPointerUp={up}
          onPointerLeave={() => {
            if (!gesture.current) mark();
          }}
          onContextMenu={(event) => {
            if (interactive) event.preventDefault();
          }}
        />
        {!obscured && !control.busy && !control.mine && viewer.ready && surface.driver === "agent" && (
          <AgentPresentation surface={surface} viewer={viewer} status={activity} />
        )}
        <span className={`presentation-cursor ${prefs.cursor}`} ref={cursor} aria-hidden>
          {prefs.cursor === "pointer" && <MousePointer2 size={30} strokeWidth={1.5} />}
        </span>
        <span className="presentation-hit" ref={pulse} aria-hidden />
      </div>
      {!view.mode && (
        <div className="display-wait">
          {!viewer.supported ? (
            <p role="status">{t(strings.live.unsupportedDisplay)}</p>
          ) : view.needsSharing ? (
            <div className="stack">
              <p>{t(strings.live.portalPrompt)}</p>
              <button onClick={viewer.requestScreen}>{t(strings.live.requestScreen)}</button>
            </div>
          ) : view.error && !checking ? (
            <div className="stack">
              <Failure error={view.error} heading={t(strings.live.lost)} retry={viewer.requestScreen} />
              <p>{t(surface.desktop_portal ? strings.live.portalPrompt : strings.live.inputPaused)}</p>
            </div>
          ) : (
            <Loading>{t(surface.desktop_portal ? strings.live.portalWaiting : strings.live.starting)}</Loading>
          )}
        </div>
      )}
      <span className="sr-only" id="screen-hint">
        {description}
      </span>
    </div>
  );
}
