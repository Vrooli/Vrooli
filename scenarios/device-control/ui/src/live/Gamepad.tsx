import { useCallback, useEffect, useMemo, useState } from "react";
import { ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Gamepad2 } from "lucide-react";
import { getSpatialNav } from "@vrooli/iframe-bridge/spatial";
import type { Surface } from "../api/surfaces";
import { updatePreferences, usePreferences, type GamepadLayout } from "../app/preferences";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import type { Control } from "./useControl";
import { keyCommand } from "./inputs";

import {
  axisValues,
  bindings,
  controllerSlots,
  directions,
  holdMilliseconds,
  limitButtons,
  updateMilliseconds,
  type ControllerFaceSlot,
} from "./controller";
import { useVirtualController } from "./useVirtualController";

type ResolvedLayout = Exclude<GamepadLayout, "auto">;
const browser: Record<string, string> = {
  DPAD_UP: "ArrowUp",
  DPAD_DOWN: "ArrowDown",
  DPAD_LEFT: "ArrowLeft",
  DPAD_RIGHT: "ArrowRight",
  DPAD_CENTER: "Enter",
  BACK: "Escape",
  MENU: "Tab",
  HOME: "Home",
};
interface Pad {
  index: number;
  id: string;
  count: number;
  axes: number;
}
interface Sample {
  down: number[];
  axes: number[];
}
const arrows = [
  ["DPAD_UP", "up", ArrowUp],
  ["DPAD_LEFT", "left", ArrowLeft],
  ["DPAD_RIGHT", "right", ArrowRight],
  ["DPAD_DOWN", "down", ArrowDown],
] as const;
const faceOrder: ControllerFaceSlot[] = ["north", "west", "east", "south"];
const neutral: Sample = { down: [], axes: [] };

const faceGlyphs: Record<ResolvedLayout, Record<ControllerFaceSlot, string>> = {
  generic: { south: "A", east: "B", west: "X", north: "Y" },
  xbox: { south: "A", east: "B", west: "X", north: "Y" },
  playstation: { south: "✕", east: "○", west: "□", north: "△" },
  switch: { south: "B", east: "A", west: "Y", north: "X" },
};
const shoulderGlyphs: Record<ResolvedLayout, Record<"l1" | "r1" | "l2" | "r2", string>> = {
  generic: { l1: "L1", r1: "R1", l2: "L2", r2: "R2" },
  xbox: { l1: "LB", r1: "RB", l2: "LT", r2: "RT" },
  playstation: { l1: "L1", r1: "R1", l2: "L2", r2: "R2" },
  switch: { l1: "L", r1: "R", l2: "ZL", r2: "ZR" },
};
const centerGlyphs: Record<ResolvedLayout, { select: string; start: string }> = {
  generic: { select: "SELECT", start: "START" },
  xbox: { select: "VIEW", start: "MENU" },
  playstation: { select: "SHARE", start: "OPTIONS" },
  switch: { select: "−", start: "+" },
};

function layoutFromPadId(id: string): ResolvedLayout | undefined {
  const lower = id.toLowerCase();
  if (/(dualsense|dualshock|playstation|sony|054c)/.test(lower)) return "playstation";
  if (/(xbox|xinput|microsoft|045e)/.test(lower)) return "xbox";
  if (/(nintendo|switch|pro controller|joy-con|057e)/.test(lower)) return "switch";
  return undefined;
}

function padButtons(pad: Gamepad, deadzone: number): Sample {
  return {
    down: pad.buttons.flatMap((button, index) => (button.pressed ? [index] : [])),
    axes: pad.axes.map((value) => (Math.abs(value) < deadzone / 100 ? 0 : Math.round(value * 20) / 20)),
  };
}

export function GamepadControls({ surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const { mappings, deadzone, gamepadLayout } = usePreferences();
  const [detect, setDetect] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const [connected, setConnected] = useState<Pad[]>([]);
  const [current, setCurrent] = useState<number>();
  const [detectedLayout, setDetectedLayout] = useState<ResolvedLayout>();
  const [sample, setSample] = useState<Sample>(neutral);
  const [disconnected, setDisconnected] = useState(false);
  const [transmit, setTransmit] = useState(false);
  const pad = connected.find((entry) => entry.index === current);
  const canHold = surface.capabilities.includes("controller");
  const profile = surface.controller_profile;
  const keyboard = surface.capabilities.includes("keyboard");
  const commands = useMemo(() => {
    const names = profile?.buttons?.map(({ name }) => name);
    return canHold ? (names ?? []) : Object.keys(browser);
  }, [profile, canHold]);
  const key = JSON.stringify([surface.id, pad?.id ?? ""]);
  const map = mappings[key];
  const { send, enabled } = control;
  const defaults = useMemo(() => bindings(profile?.buttons, commands), [profile, commands]);
  const mapping = useCallback((index: number) => map?.[index] ?? defaults[index], [defaults, map]);
  const slots = useMemo(() => controllerSlots(profile, commands), [profile, commands]);
  const resolvedLayout: ResolvedLayout = gamepadLayout === "auto" ? (detectedLayout ?? "generic") : gamepadLayout;
  const label = (button: string) => {
    const arrow = arrows.find(([key]) => key === button || key.slice(6) === button.toUpperCase());
    if (arrow) return t(strings.remote[arrow[1]]);
    if (button === "DPAD_CENTER") return t(keyboard ? strings.remote.enter : strings.remote.select);
    if (button === "BACK") return t(keyboard ? strings.remote.escape : strings.remote.back);
    if (button === "MENU") return t(keyboard ? strings.remote.tab : strings.remote.menu);
    if (button === "HOME") return t(strings.remote.home);
    return button.replace(/_/g, " ");
  };

  const dispatch = useCallback(
    (button: string) => {
      if (canHold) send({ type: "controller", buttons: [button], duration_ms: 140 });
      else if (surface.capabilities.includes("keyboard")) {
        const event = keyCommand(surface, browser[button] ?? button);
        if (event) send(event);
      } else send({ type: "key", key: "KEYCODE_" + button });
    },
    [canHold, send, surface],
  );

  const virtual = useVirtualController(enabled && !transmit, canHold, profile, send, dispatch);

  useEffect(() => {
    const read = () => {
      try {
        const pads = Array.from(navigator.getGamepads()).flatMap((item) => (item?.connected ? [item] : []));
        const active = pads.find((item) => item.index === current) ?? pads[0];
        setDetectedLayout(active ? layoutFromPadId(active.id) : undefined);
      } catch {
        setDetectedLayout(undefined);
      }
    };
    read();
    window.addEventListener("gamepadconnected", read);
    window.addEventListener("gamepaddisconnected", read);
    return () => {
      window.removeEventListener("gamepadconnected", read);
      window.removeEventListener("gamepaddisconnected", read);
    };
  }, [current]);

  useEffect(() => {
    if (!detect) return;
    const release = getSpatialNav()?.registerActionHandler(document.body, () => true);
    const poll = () => {
      try {
        const pads = Array.from(navigator.getGamepads()).flatMap((item) =>
          item?.connected
            ? [{ index: item.index, id: item.id, count: item.buttons.length, axes: item.axes.length }]
            : [],
        );
        setConnected((old) =>
          old.length === pads.length &&
          old.every((item, index) => item.id === pads[index]?.id && item.index === pads[index].index)
            ? old
            : pads,
        );
      } catch {
        setUnavailable(true);
        setDetect(false);
      }
    };
    poll();
    const timer = window.setInterval(poll, 750);
    window.addEventListener("gamepadconnected", poll);
    window.addEventListener("gamepaddisconnected", poll);
    return () => {
      window.removeEventListener("gamepadconnected", poll);
      window.removeEventListener("gamepaddisconnected", poll);
      window.clearInterval(timer);
      release?.();
    };
  }, [detect]);

  useEffect(() => {
    if (!detect || !pad) return;
    let previous: Sample | undefined;
    let frame = 0;
    let lastUpdate = 0;
    let armed = false;
    let holding = false;
    const active = enabled && transmit;
    const clear = () => {
      if (holding) send({ type: "clear" });
      holding = false;
    };
    const muted = () => {
      clear();
      previous = undefined;
      armed = false;
      setSample(neutral);
      setTransmit(false);
    };
    const poll = (time: number) => {
      if (document.hidden || !document.hasFocus() || document.querySelector("dialog[open]")) {
        if (previous || transmit) muted();
        frame = requestAnimationFrame(poll);
        return;
      }
      let physical: Gamepad | null | undefined;
      try {
        physical = navigator.getGamepads()[pad.index];
      } catch {
        setUnavailable(true);
      }
      if (!physical?.connected || physical.id !== pad.id) {
        muted();
        setDisconnected(true);
        setCurrent(undefined);
        return;
      }
      const next = padButtons(physical, deadzone);
      if (JSON.stringify(previous) !== JSON.stringify(next)) setSample(next);
      if (!next.down.length && !next.axes.some(Boolean)) armed = true;
      if (active && armed && previous) {
        const edges = next.down.filter((index) => !previous?.down.includes(index));
        if (canHold) {
          const presses = profile?.axes?.length ? next.down : [...next.down, ...directions(next.axes)];
          const buttons = limitButtons(
            profile,
            presses.map(mapping).filter((value): value is string => !!value && commands.includes(value)),
          );
          const axes = axisValues(profile, next.axes);
          // Refresh bounded held state before it expires. If focus, the pad
          // or a frame is lost, the receiver also times out independently.
          if (!buttons.length && !axes.length) clear();
          else if (edges.length || !holding || time - lastUpdate >= updateMilliseconds) {
            send({ type: "controller", buttons, axes, duration_ms: holdMilliseconds });
            lastUpdate = time;
            holding = true;
          }
        } else {
          for (const index of edges) {
            const command = mapping(index);
            if (command && commands.includes(command)) dispatch(command);
          }
          for (const axis of [0, 1]) {
            const nextAxis = next.axes[axis] ?? 0;
            if (Math.abs(nextAxis) < 0.7 || Math.abs(previous.axes[axis] ?? 0) >= 0.7) continue;
            dispatch(
              axis === 0 ? (nextAxis < 0 ? "DPAD_LEFT" : "DPAD_RIGHT") : nextAxis < 0 ? "DPAD_UP" : "DPAD_DOWN",
            );
          }
        }
      }
      previous = next;
      frame = requestAnimationFrame(poll);
    };
    frame = requestAnimationFrame(poll);
    window.addEventListener("blur", muted);
    return () => {
      window.removeEventListener("blur", muted);
      cancelAnimationFrame(frame);
      clear();
    };
  }, [detect, deadzone, pad, enabled, transmit, canHold, profile, commands, mapping, dispatch, send]);

  useEffect(() => {
    if (current !== undefined && !pad) {
      setCurrent(undefined);
      setTransmit(false);
      setDisconnected(true);
      setSample(neutral);
    }
    if (!enabled) setTransmit(false);
  }, [current, pad, enabled]);

  const hasPad = arrows.some(([button]) => slots.pad[button]);
  const selectedFace = slots.face;
  const shoulder = slots.shoulders;
  const center = slots.center;
  const sticks = slots.sticks;
  const activeStyle = t(strings.remote.styles[gamepadLayout]);
  return (
    <div className="stack">
      <div className="controller-setup stack tight">
        <label className="field controller-style-field">
          <span>{t(strings.remote.controllerStyle)}</span>
          <select
            value={gamepadLayout}
            onChange={(event) => updatePreferences({ gamepadLayout: event.target.value as GamepadLayout })}
          >
            {(["auto", "generic", "xbox", "playstation", "switch"] as const).map((style) => (
              <option key={style} value={style}>
                {t(strings.remote.styles[style])}
              </option>
            ))}
          </select>
        </label>
        <div
          className={`controller-shell layout-${resolvedLayout}`}
          role="group"
          aria-label={`${t(strings.remote.gamepad)} · ${activeStyle}`}
          data-layout={resolvedLayout}
        >
          <svg className="controller-shape" viewBox="0 0 320 210" preserveAspectRatio="none" aria-hidden>
            <defs>
              <linearGradient id="controller-body-gradient" x1="0" y1="0" x2="1" y2="0">
                <stop offset="0" style={{ stopColor: "var(--controller-grip-left)" }} />
                <stop offset="0.36" style={{ stopColor: "var(--controller-body)" }} />
                <stop offset="0.64" style={{ stopColor: "var(--controller-body)" }} />
                <stop offset="1" style={{ stopColor: "var(--controller-grip-right)" }} />
              </linearGradient>
              <linearGradient id="controller-shine" x1="0" y1="0" x2="0" y2="1">
                <stop offset="0" stopColor="#ffffff" stopOpacity=".2" />
                <stop offset=".55" stopColor="#ffffff" stopOpacity="0" />
              </linearGradient>
            </defs>
            <path
              d="M106 32h108c29 0 49 20 57 50l21 68c9 30-11 52-38 42l-49-20c-11-5-22-7-35-7h-20c-13 0-24 2-35 7l-49 20c-27 10-47-12-38-42l21-68c8-30 28-50 57-50z"
              fill="url(#controller-body-gradient)"
              stroke="var(--controller-edge)"
              strokeWidth="3"
            />
            <path
              d="M106 32h108c29 0 49 20 57 50l6 20c-22-14-48-22-77-22H100c-29 0-55 8-77 22l6-20c8-30 28-50 57-50z"
              fill="url(#controller-shine)"
            />
          </svg>
          {shoulder.l2 && (
            <button
              type="button"
              className="controller-shoulder trigger left"
              {...virtual.bind(shoulder.l2)}
              aria-label={label(shoulder.l2)}
              title={label(shoulder.l2)}
            >
              {shoulderGlyphs[resolvedLayout].l2}
            </button>
          )}
          {shoulder.r2 && (
            <button
              type="button"
              className="controller-shoulder trigger right"
              {...virtual.bind(shoulder.r2)}
              aria-label={label(shoulder.r2)}
              title={label(shoulder.r2)}
            >
              {shoulderGlyphs[resolvedLayout].r2}
            </button>
          )}
          {shoulder.l1 && (
            <button
              type="button"
              className="controller-shoulder bumper left"
              {...virtual.bind(shoulder.l1)}
              aria-label={label(shoulder.l1)}
              title={label(shoulder.l1)}
            >
              {shoulderGlyphs[resolvedLayout].l1}
            </button>
          )}
          {shoulder.r1 && (
            <button
              type="button"
              className="controller-shoulder bumper right"
              {...virtual.bind(shoulder.r1)}
              aria-label={label(shoulder.r1)}
              title={label(shoulder.r1)}
            >
              {shoulderGlyphs[resolvedLayout].r1}
            </button>
          )}
          {hasPad && (
            <div className="controller-dpad" role="group" aria-label={t(strings.remote.arrows)} dir="ltr">
              {arrows.map(([button, direction, Icon]) => {
                const command = slots.pad[button];
                const name = t(strings.remote[direction]);
                return command ? (
                  <button
                    type="button"
                    key={button}
                    className={`dpad-control dpad-${direction}`}
                    {...virtual.bind(command)}
                    aria-label={name}
                    title={name}
                  >
                    <Icon size={15} aria-hidden />
                  </button>
                ) : (
                  <span key={button} className={`dpad-control dpad-${direction}`} aria-hidden />
                );
              })}
            </div>
          )}
          <div className="controller-sticks">
            {sticks.l3 ? (
              <button
                type="button"
                className="controller-stick left"
                {...virtual.bind(sticks.l3)}
                aria-label={label(sticks.l3)}
                title={label(sticks.l3)}
              >
                <span aria-hidden />
              </button>
            ) : (
              <span className="controller-stick left" aria-hidden>
                <span />
              </span>
            )}
            <span className="controller-stick-decor" aria-hidden />
            {sticks.r3 ? (
              <button
                type="button"
                className="controller-stick right"
                {...virtual.bind(sticks.r3)}
                aria-label={label(sticks.r3)}
                title={label(sticks.r3)}
              >
                <span aria-hidden />
              </button>
            ) : (
              <span className="controller-stick right" aria-hidden>
                <span />
              </span>
            )}
          </div>
          <div className="controller-face" role="group" aria-label={t(strings.remote.faceButtons)}>
            {faceOrder.map((slot) => {
              const command = selectedFace[slot];
              if (!command) return null;
              return (
                <button
                  type="button"
                  key={slot}
                  className={`face-button face-${slot}`}
                  {...virtual.bind(command)}
                  aria-label={label(command)}
                  title={label(command)}
                >
                  <span aria-hidden>{faceGlyphs[resolvedLayout][slot]}</span>
                </button>
              );
            })}
          </div>
          <div className="controller-center">
            {center.select && (
              <button
                type="button"
                className="controller-mini select"
                {...virtual.bind(center.select)}
                aria-label={label(center.select)}
                title={label(center.select)}
              >
                {centerGlyphs[resolvedLayout].select}
              </button>
            )}
            {center.home && (
              <button
                type="button"
                className="controller-mini home"
                {...virtual.bind(center.home)}
                aria-label={label(center.home)}
                title={label(center.home)}
              >
                <span aria-hidden>⌂</span>
              </button>
            )}
            {center.start && (
              <button
                type="button"
                className="controller-mini start"
                {...virtual.bind(center.start)}
                aria-label={label(center.start)}
                title={label(center.start)}
              >
                {centerGlyphs[resolvedLayout].start}
              </button>
            )}
          </div>
        </div>
        {!!slots.extra.length && (
          <div className="controller-extra row wrap" role="group" aria-label={t(strings.remote.moreControls)}>
            {slots.extra.map((command) => (
              <button type="button" key={command} className="ghost" {...virtual.bind(command)}>
                {label(command)}
              </button>
            ))}
          </div>
        )}
      </div>
      {canHold && (
        <button
          disabled={!enabled}
          onClick={() => {
            setTransmit(false);
            if (!virtual.clear()) send({ type: "clear" });
          }}
        >
          {t(strings.remote.release)}
        </button>
      )}
      <h3>{t(strings.remote.hardware)}</h3>
      {unavailable || typeof navigator.getGamepads !== "function" ? (
        <p>{t(strings.remote.notSupported)}</p>
      ) : !detect ? (
        <button onClick={() => setDetect(true)}>
          <Gamepad2 size={20} aria-hidden />
          {t(strings.remote.connect)}
        </button>
      ) : (
        <>
          {disconnected && <p role="status">{t(strings.remote.disconnected)}</p>}
          {!connected.length && <p className="muted">{t(strings.remote.noGamepad)}</p>}
          {connected.map((item) => (
            <button
              key={item.index}
              aria-pressed={item.index === current}
              onClick={() => {
                setTransmit(false);
                setSample(neutral);
                setDisconnected(false);
                setCurrent(item.index);
              }}
            >
              {item.id}
            </button>
          ))}
          {pad && (
            <>
              <div className="segments">
                <button aria-pressed={!transmit} onClick={() => setTransmit(false)}>
                  {t(strings.remote.inputOff)}
                </button>
                <button disabled={!enabled} aria-pressed={transmit} onClick={() => setTransmit(true)}>
                  {t(strings.remote.inputOn)}
                </button>
              </div>
              <small>{t(strings.remote.local)}</small>
              <div className="pad-sample">
                <span>{t(strings.remote.press)}</span>
                <strong>
                  {sample.down.map((index) => t(strings.remote.button, { index })).join(" + ") || "—"}
                </strong>
                <div className="row">
                  {sample.axes.map((value, index) => (
                    <meter key={index} min={-1} max={1} value={value} aria-label={String(index + 1)} />
                  ))}
                </div>
              </div>
              <details>
                <summary>{t(strings.remote.remap)}</summary>
                <div className="stack tight">
                  {Array.from({ length: pad.count }, (_, index) => (
                    <label key={index} className="mapping row">
                      {t(strings.remote.button, { index })}
                      <select
                        value={mapping(index) ?? ""}
                        onChange={(event) => {
                          setTransmit(false);
                          updatePreferences({
                            mappings: { ...mappings, [key]: { ...map, [index]: event.target.value } },
                          });
                        }}
                      >
                        <option value="">{t(strings.remote.unassigned)}</option>
                        {commands.map((name) => (
                          <option value={name} key={name}>
                            {label(name)}
                          </option>
                        ))}
                      </select>
                    </label>
                  ))}
                  <button
                    onClick={() => {
                      setTransmit(false);
                      updatePreferences({ mappings: { ...mappings, [key]: {} } });
                    }}
                  >
                    {t(strings.common.reset)}
                  </button>
                </div>
              </details>
            </>
          )}
          <button
            onClick={() => {
              setTransmit(false);
              setCurrent(undefined);
              setConnected([]);
              setDetect(false);
            }}
          >
            {t(strings.common.close)}
          </button>
        </>
      )}
    </div>
  );
}
