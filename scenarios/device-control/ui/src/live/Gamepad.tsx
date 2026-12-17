import { useCallback, useEffect, useMemo, useState } from "react";
import { ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Gamepad2 } from "lucide-react";
import { getSpatialNav } from "@vrooli/iframe-bridge/spatial";
import type { Surface } from "../api/surfaces";
import { updatePreferences, usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { strings } from "../consts/strings";
import type { Control } from "./useControl";
import { keyCommand } from "./inputs";

import {
  axisValues,
  bindings,
  directions,
  holdMilliseconds,
  limitButtons,
  updateMilliseconds,
} from "./controller";
import { useVirtualController } from "./useVirtualController";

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
const neutral: Sample = { down: [], axes: [] };

function padButtons(pad: Gamepad, deadzone: number): Sample {
  return {
    down: pad.buttons.flatMap((button, index) => (button.pressed ? [index] : [])),
    axes: pad.axes.map((value) => (Math.abs(value) < deadzone / 100 ? 0 : Math.round(value * 20) / 20)),
  };
}

export function GamepadControls({ surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const { mappings, deadzone } = usePreferences();
  const [detect, setDetect] = useState(false);
  const [unavailable, setUnavailable] = useState(false);
  const [connected, setConnected] = useState<Pad[]>([]);
  const [current, setCurrent] = useState<number>();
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
  const label = (button: string) => {
    const arrow = arrows.find(([key]) => key === button);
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

  const hasPad = arrows.every(([button]) => commands.includes(button));
  const face = hasPad ? commands.filter((button) => !arrows.some(([key]) => key === button)) : commands;
  return (
    <div className="stack">
      <div className={hasPad ? "virtual-pad" : "virtual-buttons"}>
        {hasPad && (
          <div className="pad-arrows" dir="ltr" role="group" aria-label={t(strings.remote.arrows)}>
            {arrows.map(([button, name, Icon]) => (
              <button
                key={button}
                {...virtual.bind(button)}
                title={t(strings.remote[name])}
                aria-label={t(strings.remote[name])}
              >
                <Icon size={20} aria-hidden />
              </button>
            ))}
          </div>
        )}
        <div className="pad-face">
          {face.map((button) => (
            <button key={button} {...virtual.bind(button)}>
              {label(button)}
            </button>
          ))}
        </div>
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
