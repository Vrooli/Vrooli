import { useId, useRef, useState, type PointerEvent } from "react";
import {
  ArrowDown,
  ArrowDownToLine,
  ArrowUpToLine,
  ArrowLeftToLine,
  ArrowRightToLine,
  Delete,
  MoveRight,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  CornerDownLeft,
  Gamepad2,
  Hand,
  Home,
  Keyboard,
  Menu,
  MousePointer2,
  Music2,
  Tv,
  Undo2,
  Volume1,
  Volume2,
  VolumeX,
} from "lucide-react";
import { iosSimulator, temporaryAndroid, type Surface, type Point } from "../api/surfaces";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { usePreferences } from "../app/preferences";
import { useTranslation } from "../i18n";
import { clampPoint, keyCommand, pointer, viewport } from "./inputs";
import { ConnectionDetails } from "../devices/DeviceDetails";
import { ObserverControls } from "../components/AgentCursorSetting";
import { GamepadControls } from "./Gamepad";
import { Diagnostics, MediaControls } from "./DeviceState";
import type { Viewer } from "./useViewer";
import type { Control } from "./useControl";

interface Props {
  surface: Surface;
  control: Control;
  viewer: Viewer;
}
const directions = [
  ["DPAD_UP", "up", ArrowUp],
  ["DPAD_LEFT", "left", ArrowLeft],
  ["DPAD_CENTER", "select", CornerDownLeft],
  ["DPAD_RIGHT", "right", ArrowRight],
  ["DPAD_DOWN", "down", ArrowDown],
] as const;
const remoteKeys = [
  ["BACK", "back", Undo2],
  ["HOME", "home", Home],
  ["MENU", "menu", Menu],
  ["VOLUME_DOWN", "volumeDown", Volume1],
  ["VOLUME_MUTE", "mute", VolumeX],
  ["VOLUME_UP", "volumeUp", Volume2],
] as const;

function Remote({ control }: Props) {
  const { t } = useTranslation();
  return (
    <div className="stack remote" data-testid={selectors.pages.deviceRemotePanel}>
      <div className="directional" dir="ltr">
        {directions.map(([key, label, Icon]) => (
          <button
            key={key}
            disabled={!control.enabled}
            aria-label={t(strings.remote[label])}
            onClick={() => control.send({ type: "key", key: "KEYCODE_" + key })}
          >
            {key === "DPAD_CENTER" ? t(strings.remote.select) : <Icon size={22} aria-hidden />}
          </button>
        ))}
      </div>
      <div className="remote-keys">
        {remoteKeys.map(([key, label, Icon]) => (
          <button
            key={key}
            disabled={!control.enabled}
            aria-label={t(strings.remote[label])}
            title={t(strings.remote[label])}
            onClick={() => control.send({ type: "key", key: "KEYCODE_" + key })}
          >
            <Icon size={21} aria-hidden />
          </button>
        ))}
      </div>
    </div>
  );
}

const commonKeys = [
  ["Tab", "tab", MoveRight],
  ["Enter", "enter", CornerDownLeft],
  ["Escape", "escape", Undo2],
  ["Backspace", "erase", Delete],
] as const;
const pageKeys = [
  ["Home", "home", ArrowLeftToLine],
  ["PageUp", "pageUp", ArrowUpToLine],
  ["End", "end", ArrowRightToLine],
  ["PageDown", "pageDown", ArrowDownToLine],
] as const;
const arrowKeys = [
  ["ArrowUp", "up", ArrowUp],
  ["ArrowLeft", "left", ArrowLeft],
  ["ArrowDown", "down", ArrowDown],
  ["ArrowRight", "right", ArrowRight],
] as const;

function KeyboardControls({ surface, control }: Props) {
  const { t } = useTranslation();
  const browser = surface.capabilities.includes("keyboard");
  const extended = browser || surface.kind === "desktop";
  const keycap = (
    [name, label, Icon]: (typeof commonKeys | typeof pageKeys | typeof arrowKeys)[number],
    iconOnly = false,
  ) => {
    const command = keyCommand(surface, name, [], control.routes.input);
    if (!command) return null;
    const title = t(strings.remote[label]);
    return (
      <button
        key={name}
        type="button"
        aria-label={title}
        title={title}
        disabled={!control.enabled}
        onClick={() => control.send(command)}
      >
        <Icon size={iconOnly ? 20 : 17} aria-hidden />
        {!iconOnly && <span>{title}</span>}
      </button>
    );
  };
  return (
    <div className="stack">
      {(browser || surface.capabilities.includes("text")) && (
        <form
          className="stack tight"
          onSubmit={(event) => {
            event.preventDefault();
            const input = new FormData(event.currentTarget).get("value");
            if (!control.enabled || typeof input !== "string" || !input) return;
            control.send(browser ? { type: "keyboard", text: input } : { type: "text", text: input });
            event.currentTarget.reset();
          }}
        >
          <label className="field">
            {t(strings.remote.text)}
            <textarea
              key={String(control.mine)}
              rows={3}
              maxLength={2048}
              disabled={!control.enabled}
              name="value"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              placeholder={t(strings.remote.type)}
            />
          </label>
          <button disabled={!control.enabled}>{t(strings.remote.send)}</button>
        </form>
      )}
      {(extended || surface.capabilities.includes("key")) && (
        <div className="key-cluster" role="group" aria-label={t(strings.remote.shortcuts)}>
          {commonKeys.map((key) => keycap(key))}
        </div>
      )}
      {extended && (
        <>
          <div className="key-cluster" role="group" aria-label={t(strings.remote.navigation)}>
            {pageKeys.map((key) => keycap(key))}
          </div>
          <div className="arrow-cluster" role="group" aria-label={t(strings.remote.arrows)} dir="ltr">
            {arrowKeys.map((key) => keycap(key, true))}
          </div>
        </>
      )}
    </div>
  );
}

function Touchpad({ control, viewer }: Props) {
  const { t } = useTranslation();
  const { sensitivity } = usePreferences();
  const speed = { slow: 1, normal: 2, fast: 3.5 }[sensitivity];
  const { position, mark } = viewer;
  const instructions = useId();
  const { size } = viewer.view;
  const tracking = useRef<{ id: number; x: number; y: number; moved: boolean }>();
  if (!size) return <p>{t(strings.live.inputPaused)}</p>;
  const point = () => clampPoint(position.current ?? { x: size.width / 2, y: size.height / 2 }, size);
  function click(button: "left" | "right" = "left") {
    if (!size || !control.enabled) return;
    const target = point();
    mark(target, "click", "pad");
    control.send(pointer("click", target, size, button));
  }
  function shift(delta: Point) {
    if (!size || !control.enabled) return;
    const from = point();
    const target = clampPoint({ x: from.x + delta.x * speed, y: from.y + delta.y * speed }, size);
    mark(target, "hover", "pad");
    control.send(pointer("move", target, size));
  }
  function move(event: PointerEvent<HTMLButtonElement>) {
    const last = tracking.current;
    if (!last || last.id !== event.pointerId || !event.isPrimary || !control.enabled) return;
    const dx = event.clientX - last.x,
      dy = event.clientY - last.y;
    if (!last.moved && Math.hypot(dx, dy) < 3) return;
    tracking.current = { id: event.pointerId, x: event.clientX, y: event.clientY, moved: true };
    shift({ x: dx, y: dy });
  }
  return (
    <div className="stack">
      <button
        type="button"
        className="trackpad"
        aria-describedby={instructions}
        disabled={!control.enabled}
        onPointerDown={(event) => {
          if (!event.isPrimary || event.button !== 0 || !control.enabled) return;
          event.currentTarget.setPointerCapture(event.pointerId);
          tracking.current = { id: event.pointerId, x: event.clientX, y: event.clientY, moved: false };
        }}
        onPointerMove={move}
        onPointerUp={(event) => {
          if (tracking.current?.id !== event.pointerId) return;
          if (!tracking.current.moved) click();
          tracking.current = undefined;
        }}
        onLostPointerCapture={() => {
          tracking.current = undefined;
        }}
        onClick={(event) => {
          if (event.detail === 0) click();
        }}
        onKeyDown={(event) => {
          const keys: Record<string, Point> = {
            ArrowUp: { x: 0, y: -1 },
            ArrowDown: { x: 0, y: 1 },
            ArrowLeft: { x: -1, y: 0 },
            ArrowRight: { x: 1, y: 0 },
          };
          const direction = keys[event.key];
          if (!direction) return;
          event.preventDefault();
          const distance = event.shiftKey ? 25 : 5;
          shift({ x: direction.x * distance, y: direction.y * distance });
        }}
      >
        <MousePointer2 size={24} aria-hidden />
        <span>{t(strings.remote.instructions)}</span>
      </button>
      <small id={instructions}>{t(strings.remote.trackpadKeys)}</small>
      <div className="row wrap">
        <button className="grow" disabled={!control.enabled} onClick={() => click("right")}>
          {t(strings.remote.rightClick)}
        </button>
        {([-1, 1] as const).map((direction) => (
          <button
            key={direction}
            disabled={!control.enabled}
            aria-label={t(direction > 0 ? strings.remote.down : strings.remote.up)}
            onClick={() =>
              control.send({
                type: "wheel",
                ...point(),
                ...viewport(size),
                delta_x: 0,
                delta_y: direction * 260,
              })
            }
          >
            {direction > 0 ? <ArrowDown aria-hidden size={18} /> : <ArrowUp aria-hidden size={18} />}
          </button>
        ))}
      </div>
    </div>
  );
}

function Touch({ control, surface }: Props) {
  const { t } = useTranslation();
  return (
    <div className="stack">
      <p className="muted">{t(strings.remote.swipe)}</p>
      {surface.capabilities.includes("key") && (
        <div className="remote-keys">
          {remoteKeys.slice(0, 3).map(([key, label, Icon]) => (
            <button
              key={key}
              disabled={!control.enabled}
              onClick={() => control.send({ type: "key", key: "KEYCODE_" + key })}
            >
              <Icon size={18} aria-hidden />
              {t(strings.remote[label])}
            </button>
          ))}
        </div>
      )}
    </div>
  );
}

const modes = [
  ["touch", Hand, Touch, ["tap", "swipe"]],
  ["tv", Tv, Remote, ["key"]],
  ["media", Music2, MediaControls, ["media"]],
  ["keys", Keyboard, KeyboardControls, ["keyboard", "text", "key"]],
  ["pad", MousePointer2, Touchpad, ["pointer"]],
  ["gamepad", Gamepad2, GamepadControls, ["controller", "key", "keyboard"]],
] as const;

function ControlConnections({ control }: { control: Control }) {
  const { t } = useTranslation();
  const { routes, available, chooseRoute, busy, mine } = control;
  const labels = strings.routing;
  const groups = (["input", "media", "property"] as const).filter(
    (group) => routes[group] || (available?.[group]?.length ?? 0) > 1,
  );
  if (!groups.length) return null;
  return (
    <section className="panel stack tight">
      <h3>{t(labels.title)}</h3>
      <small>{t(labels.hint)}</small>
      {groups.map((group) => {
        const choices = available?.[group] ?? [];
        const selected = routes[group] ?? "";
        const missing = selected && !choices.includes(selected);
        return (
          <div className="stack tight" key={group}>
            <label className="field">
              {t(labels[group])}
              <select
                disabled={!mine || !!busy}
                value={selected}
                onChange={(event) => chooseRoute(group, event.currentTarget.value)}
              >
                <option value="">{t(labels.automatic)}</option>
                {missing && (
                  <option disabled value={selected}>
                    {t(labels.offline, { name: selected })}
                  </option>
                )}
                {choices.map((name) => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </select>
            </label>
            {missing && <small role="alert">{t(labels.lost)}</small>}
          </div>
        );
      })}
    </section>
  );
}

export function Controls({
  observing,
  selected,
  setSelected,
  ...props
}: Props & {
  observing: boolean;
  selected: string;
  setSelected: (mode: string) => void;
}) {
  const { surface, control } = props;
  const { t } = useTranslation();
  const tabs = modes.filter(([mode, , , required]) => {
    if (surface.kind === "desktop" && ["tv", "touch", "gamepad"].includes(mode)) return false;
    return required.some((cap) => surface.capabilities.includes(cap));
  });
  const [showDetails, setShowDetails] = useState(false);
  const current = tabs.find(([id]) => id === selected) ?? tabs[0];
  const Panel = current?.[2];
  return (
    <div className="stack">
      {observing && surface.driver === "agent" && <ObserverControls id={surface.id} />}
      {!observing && current && Panel && (
        <div className="stack">
          <h2 className="section-label">{t(strings.live.input)}</h2>
          <div role="group" aria-label={t(strings.live.input)} className="modes">
            {tabs.map(([mode, Icon]) => (
              <button
                className="ghost"
                key={mode}
                aria-pressed={current[0] === mode}
                onClick={() => setSelected(mode)}
              >
                <Icon size={18} aria-hidden />
                {t(strings.remote[mode])}
              </button>
            ))}
          </div>
          {!control.mine && (
            <small>{t(surface.kind === "desktop" ? strings.remote.take : strings.remote.autoTake)}</small>
          )}
          <Panel {...props} />
        </div>
      )}
      <ControlConnections control={control} />
      {surface.device && (
        <details className="panel" onToggle={(event) => setShowDetails(event.currentTarget.open)}>
          <summary>{t(strings.common.details)}</summary>
          {showDetails &&
            (temporaryAndroid(surface) || iosSimulator(surface) ? (
              <ConnectionDetails surface={surface} />
            ) : (
              <Diagnostics surface={surface} control={control} />
            ))}
        </details>
      )}
    </div>
  );
}
