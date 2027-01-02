import { useCallback, useEffect, useMemo, useState } from "react";
import { Gamepad2 } from "lucide-react";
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
  type ControllerSlots,
} from "./controller";
import { useVirtualController } from "./useVirtualController";
import { GamepadShell } from "./GamepadShell";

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
  ["DPAD_UP", "up"],
  ["DPAD_LEFT", "left"],
  ["DPAD_RIGHT", "right"],
  ["DPAD_DOWN", "down"],
] as const;
const neutral: Sample = { down: [], axes: [] };

const tvKeyCommands = [
  "DPAD_UP", "DPAD_DOWN", "DPAD_LEFT", "DPAD_RIGHT", "DPAD_CENTER",
  "BACK", "HOME", "MENU", "VOLUME_UP", "VOLUME_DOWN", "VOLUME_MUTE",
  "MEDIA_PLAY_PAUSE", "MEDIA_NEXT", "MEDIA_PREVIOUS", "SEARCH", "POWER",
];

function allowedKeys(surface: Surface): Set<string> | undefined {
  const capability = surface.device?.capabilities?.find((item) => item.name === "input");
  const support = capability?.key_support;
  if (!support || support.mode === "any") return undefined;
  return new Set((support.keys ?? []).map((key) => key.replace(/^KEYCODE_/i, "").toUpperCase()));
}

function tvBindings(commands: string[]): Record<number, string> {
  const allowed = new Set(commands.map((command) => command.toUpperCase()));
  const pick = (command: string) => (allowed.has(command) ? command : undefined);
  const entries: Array<[number, string]> = [
    [0, "DPAD_CENTER"], [1, "BACK"], [2, "MENU"], [3, "SEARCH"],
    [4, "MEDIA_PREVIOUS"], [5, "MEDIA_NEXT"], [6, "VOLUME_DOWN"], [7, "VOLUME_UP"],
    [8, "VOLUME_MUTE"], [9, "MEDIA_PLAY_PAUSE"], [10, "VOLUME_MUTE"], [11, "POWER"],
    [12, "DPAD_UP"], [13, "DPAD_DOWN"], [14, "DPAD_LEFT"], [15, "DPAD_RIGHT"], [16, "HOME"],
  ];
  return Object.fromEntries(
    entries.flatMap(([index, command]) => {
      const value = pick(command);
      return value ? [[index, value]] : [];
    }),
  );
}

function padButtons(pad: Gamepad, deadzone: number): Sample {
  return {
    down: pad.buttons.flatMap((button, index) => (button.pressed ? [index] : [])),
    axes: pad.axes.map((value) => (Math.abs(value) < deadzone / 100 ? 0 : Math.round(value * 20) / 20)),
  };
}

export function GamepadControls({ surface, control }: { surface: Surface; control: Control }) {
  const { t } = useTranslation();
  const prefs = usePreferences();
  const { mappings, deadzone, gamepadLayout } = prefs;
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
  const keySurface = !canHold && !keyboard && surface.capabilities.includes("key");
  const tvCommands = useMemo(() => {
    if (!keySurface) return undefined;
    const allowed = allowedKeys(surface);
    return allowed ? tvKeyCommands.filter((key) => allowed.has(key)) : tvKeyCommands;
  }, [keySurface, surface]);
  const commands = useMemo(() => {
    const names = profile?.buttons?.map(({ name }) => name);
    if (canHold) return names ?? [];
    return keySurface ? (tvCommands ?? []) : Object.keys(browser);
  }, [profile, canHold, keySurface, tvCommands]);
  const key = JSON.stringify([surface.id, pad?.id ?? ""]);
  const map = mappings[key];
  const { send, enabled } = control;
  const defaults = useMemo(
    () => (keySurface ? tvBindings(commands) : bindings(profile?.buttons, commands)),
    [keySurface, profile, commands],
  );
  const mapping = useCallback((index: number) => map?.[index] ?? defaults[index], [defaults, map]);
  const tvSlots = useMemo<ControllerSlots | undefined>(() => {
    if (!keySurface) return undefined;
    const allowed = allowedKeys(surface);
    const pick = (command: string) => (!allowed || allowed.has(command) ? command : undefined);
    return {
      pad: {
        DPAD_UP: pick("DPAD_UP"),
        DPAD_DOWN: pick("DPAD_DOWN"),
        DPAD_LEFT: pick("DPAD_LEFT"),
        DPAD_RIGHT: pick("DPAD_RIGHT"),
      },
      face: {
        south: pick("DPAD_CENTER"),
        east: pick("BACK"),
        west: pick("MENU"),
        north: pick("SEARCH"),
      },
      shoulders: {
        l1: pick("MEDIA_PREVIOUS"),
        r1: pick("MEDIA_NEXT"),
        l2: pick("VOLUME_DOWN"),
        r2: pick("VOLUME_UP"),
      },
      center: {
        select: pick("VOLUME_MUTE"),
        start: pick("MEDIA_PLAY_PAUSE"),
        home: pick("HOME"),
      },
      sticks: { l3: pick("VOLUME_MUTE"), r3: pick("POWER") },
      extra: [],
    };
  }, [keySurface, surface]);
  const slots = useMemo(
    () => tvSlots ?? controllerSlots(profile, commands),
    [tvSlots, profile, commands],
  );
  const resolvedLayout: GamepadLayout = gamepadLayout;
  const label = (button: string) => {
    const arrow = arrows.find(([key]) => key === button || key.slice(6) === button.toUpperCase());
    if (arrow) return t(strings.remote[arrow[1]]);
    if (button === "DPAD_CENTER") return t(keyboard ? strings.remote.enter : strings.remote.select);
    if (button === "BACK") return t(keyboard ? strings.remote.escape : strings.remote.back);
    if (button === "MENU") return t(keyboard ? strings.remote.tab : strings.remote.menu);
    if (button === "HOME") return t(strings.remote.home);
    if (button === "VOLUME_UP") return t(strings.remote.volumeUp);
    if (button === "VOLUME_DOWN") return t(strings.remote.volumeDown);
    if (button === "VOLUME_MUTE") return t(strings.remote.mute);
    if (button === "MEDIA_PLAY_PAUSE") return t(strings.remote.playPause);
    if (button === "MEDIA_NEXT") return t(strings.remote.next);
    if (button === "MEDIA_PREVIOUS") return t(strings.remote.previous);
    if (button === "SEARCH") return t(strings.remote.search);
    if (button === "POWER") return t(strings.remote.power);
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
    const first = connected[0];
    if (!first) return;
    if (current === undefined) setCurrent(first.index);
    else if (!connected.some((item) => item.index === current)) setCurrent(first.index);
  }, [connected, current]);

  useEffect(() => {
    if (current !== undefined && !pad) {
      setCurrent(undefined);
      setTransmit(false);
      setDisconnected(true);
      setSample(neutral);
    }
    if (!enabled) setTransmit(false);
  }, [current, pad, enabled]);

  const activeStyle = t(strings.remote.styles[resolvedLayout]);
  const padFallback = {
    up: slots.pad.DPAD_UP,
    down: slots.pad.DPAD_DOWN,
    left: slots.pad.DPAD_LEFT,
    right: slots.pad.DPAD_RIGHT,
  };
  const extraCommands = useMemo(() => {
    const all = [
      ...Object.values(slots.face),
      ...Object.values(slots.shoulders),
      ...Object.values(slots.center),
      ...Object.values(slots.pad),
      ...Object.values(slots.sticks),
      ...slots.extra,
    ].filter((command): command is string => !!command);
    const used = new Set<string>();
    if (resolvedLayout === "xbox") {
      all.forEach((command) => used.add(command));
    } else if (resolvedLayout === "switch") {
      Object.values(slots.face).forEach((command) => command && used.add(command));
      Object.values(slots.shoulders).forEach((command) => command && used.add(command));
      [slots.center.start, slots.center.home, slots.sticks.l3].forEach((command) => command && used.add(command));
    } else {
      Object.values(slots.pad).forEach((command) => command && used.add(command));
      [slots.face.south, slots.face.west, slots.face.east].forEach((command) => command && used.add(command));
      Object.values(slots.center).forEach((command) => command && used.add(command));
    }
    return [...new Set([...slots.extra, ...all.filter((command) => !used.has(command))])];
  }, [slots, resolvedLayout]);
  return (
    <div className="stack">
      <div className="controller-setup stack tight">
        <label className="field controller-style-field">
          <span>{t(strings.remote.controllerStyle)}</span>
          <select
            value={gamepadLayout}
            onChange={(event) => updatePreferences({ gamepadLayout: event.target.value as GamepadLayout })}
          >
            {(["xbox", "switch", "wii"] as const).map((style) => (
              <option key={style} value={style}>
                {t(strings.remote.styles[style])}
              </option>
            ))}
          </select>
        </label>
        <GamepadShell
          layout={resolvedLayout}
          slots={slots}
          label={label}
          virtual={virtual}
          canHold={canHold}
          hasAxes={!!profile?.axes?.length}
          fallback={padFallback}
          stickLabels={{ left: t(strings.remote.leftStick), right: t(strings.remote.rightStick) }}
          ariaLabel={`${t(strings.remote.gamepad)} · ${activeStyle}`}
        />
        {!!extraCommands.length && (
          <div className="controller-extra row wrap" role="group" aria-label={t(strings.remote.moreControls)}>
            {extraCommands.map((command) => (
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
          {connected.length > 0 && (
            <label className="field">
              {t(strings.controller.selector)}
              <select
                value={current === undefined ? "" : String(current)}
                onChange={(event) => {
                  const value = event.target.value;
                  setTransmit(false);
                  setSample(neutral);
                  setDisconnected(false);
                  setCurrent(value === "" ? undefined : Number(value));
                }}
              >
                <option value="">{t(strings.controller.anyConnected)}</option>
                {connected.map((item) => (
                  <option key={item.index} value={item.index}>
                    {prefs.devices[item.id]?.name || item.id}
                  </option>
                ))}
              </select>
            </label>
          )}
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
