import type { CSSProperties } from "react";
import type { ControllerLayout, ControllerSlots } from "./controller";
import type { useVirtualController } from "./useVirtualController";
import { ControllerArtwork, controllerArtViews } from "../devices/ControllerArtwork";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Side = "left" | "right";
interface ViewBox { x: number; y: number; w: number; h: number }

interface ButtonSpec {
  id: string;
  label: string;
  cx: number;
  cy: number;
  w: number;
  h: number;
  round?: boolean;
  command?: string;
}
interface StickSpec {
  id: string;
  label: string;
  side: Side;
  hookSide: Side;
  cx: number;
  cy: number;
  s: number;
  click?: string;
}

function boxStyle(box: { cx: number; cy: number; w: number; h: number }, view: ViewBox): CSSProperties {
  const pct = (value: number, start: number, size: number) => `${((value - start) / size) * 100}%`;
  return {
    left: pct(box.cx - box.w / 2, view.x, view.w),
    top: pct(box.cy - box.h / 2, view.y, view.h),
    width: pct(box.w, 0, view.w),
    height: pct(box.h, 0, view.h),
  };
}

function viewFor(layout: ControllerLayout): ViewBox {
  const [x, y, w, h] = controllerArtViews[layout].viewBox.split(/\s+/).map(Number);
  return { x: x ?? 0, y: y ?? 0, w: w ?? 1, h: h ?? 1 };
}

function button(id: string, label: string, cx: number, cy: number, size: number, command?: string): ButtonSpec {
  return { id, label, cx, cy, w: size, h: size, round: true, command };
}
function shoulder(id: string, label: string, cx: number, cy: number, w: number, h: number, command?: string): ButtonSpec {
  return { id, label, cx, cy, w, h, command };
}

function controlsFor(layout: ControllerLayout, slots: ControllerSlots, t: (key: string) => string) {
  const face = slots.face;
  const pad = slots.pad;
  const shoulders = slots.shoulders;
  const center = slots.center;
  const stickCommands = slots.sticks;
  if (layout === "xbox") {
    const buttons: ButtonSpec[] = [
      shoulder("LT", "LT", 212, 207, 86, 46, shoulders.l2),
      shoulder("LB", "LB", 268, 228, 84, 42, shoulders.l1),
      shoulder("RT", "RT", 788, 207, 86, 46, shoulders.r2),
      shoulder("RB", "RB", 732, 228, 84, 42, shoulders.r1),
      button("Guide", "Guide", 498.2, 245.9, 78, center.home),
      button("View", "View", 427.4, 344.6, 46, center.select),
      button("Menu", "Menu", 569.1, 344.6, 46, center.start),
      button("Y", "Y", 750.5, 280.3, 72, face.north),
      button("B", "B", 815.9, 345.2, 72, face.east),
      button("A", "A", 750.5, 410.9, 72, face.south),
      button("X", "X", 685.3, 345.2, 72, face.west),
      button("Up", t(strings.remote.up), 370.25, 455, 58, pad.DPAD_UP),
      button("Down", t(strings.remote.down), 370.25, 552, 58, pad.DPAD_DOWN),
      button("Left", t(strings.remote.left), 322, 503.45, 58, pad.DPAD_LEFT),
      button("Right", t(strings.remote.right), 418.5, 503.45, 58, pad.DPAD_RIGHT),
    ];
    const sticks: StickSpec[] = [
      { id: "L3", label: "Left stick", side: "left", hookSide: "left", cx: 247.9, cy: 343.4, s: 139, click: stickCommands.l3 },
      { id: "R3", label: "Right stick", side: "right", hookSide: "right", cx: 625.9, cy: 489.9, s: 139, click: stickCommands.r3 },
    ];
    return { buttons, sticks };
  }
  if (layout === "switch") {
    const buttons: ButtonSpec[] = [
      shoulder("ZL", "ZL", 195, 56, 102, 46, shoulders.l2),
      shoulder("L", "L", 84, 78, 118, 56, shoulders.l1),
      shoulder("SL", "SL", 444.7, 284.2, 46, 134),
      shoulder("SR", "SR", 444.7, 658.2, 46, 134),
      button("Minus", "−", 277.2, 127.0, 60, center.select),
      button("Capture", "Capture", 234.6, 712.5, 62),
      button("Up", t(strings.remote.up), 183.4, 463.4, 74, pad.DPAD_UP),
      button("Down", t(strings.remote.down), 183.4, 602.0, 74, pad.DPAD_DOWN),
      button("Left", t(strings.remote.left), 109.8, 535.0, 74, pad.DPAD_LEFT),
      button("Right", t(strings.remote.right), 252.9, 535.0, 74, pad.DPAD_RIGHT),
      shoulder("ZR", "ZR", 805, 56, 102, 46, shoulders.r2),
      shoulder("R", "R", 916, 78, 118, 56, shoulders.r1),
      shoulder("SLR", "SL", 555.4, 284.2, 46, 134),
      shoulder("SRR", "SR", 555.4, 658.2, 46, 134),
      button("Plus", "Plus", 721.9, 143.8, 62, center.start),
      button("PlusRail", "Plus", 607.2, 143.8, 54, center.start),
      button("X", "X", 819.4, 201.5, 72, face.north),
      button("A", "A", 888.9, 273.2, 72, face.east),
      button("B", "B", 819.4, 340.1, 72, face.south),
      button("Y", "Y", 745.8, 273.2, 72, face.west),
      button("Home", t(strings.remote.home), 764.5, 712.5, 74, center.home),
    ];
    const sticks: StickSpec[] = [
      { id: "L3", label: "Left stick", side: "left", hookSide: "left", cx: 181.25, cy: 273.15, s: 143, click: stickCommands.l3 },
      { id: "R3", label: "Right stick", side: "right", hookSide: "right", cx: 817.14, cy: 535.03, s: 143, click: stickCommands.r3 },
    ];
    return { buttons, sticks };
  }
  const buttons: ButtonSpec[] = [
    button("Power", "Power", 438.7, 65.1, 52),
    button("Up", t(strings.remote.up), 500.8, 143, 48, pad.DPAD_UP),
    button("Down", t(strings.remote.down), 500.8, 211, 48, pad.DPAD_DOWN),
    button("Left", t(strings.remote.left), 467, 177, 48, pad.DPAD_LEFT),
    button("Right", t(strings.remote.right), 534.5, 177, 48, pad.DPAD_RIGHT),
    button("A", "A", 500.9, 320.5, 78, face.south),
    button("Minus", "−", 435.8, 480.4, 46, center.select),
    button("Home", t(strings.remote.home), 501.1, 480.4, 46, center.home),
    button("Plus", "+", 566.4, 480.4, 46, center.start),
    button("One", "1", 501.6, 728.7, 56, face.west),
    button("Two", "2", 501.6, 812.0, 56, face.east),
  ];
  return { buttons, sticks: [] as StickSpec[] };
}

export function GamepadShell({
  layout,
  slots,
  label,
  virtual,
  canHold,
  hasAxes,
  fallback,
  stickLabels,
  ariaLabel,
}: {
  layout: ControllerLayout;
  slots: ControllerSlots;
  label: (command: string) => string;
  virtual: ReturnType<typeof useVirtualController>;
  canHold: boolean;
  hasAxes: boolean;
  fallback: Partial<Record<"up" | "down" | "left" | "right", string>>;
  stickLabels: Record<Side, string>;
  ariaLabel: string;
}) {
  const { t } = useTranslation();
  const view = viewFor(layout);
  const { buttons, sticks } = controlsFor(layout, slots, t as unknown as (key: string) => string);
  const hasFallback = !!fallback && Object.values(fallback).some(Boolean);
  const stick = (spec: StickSpec) => {
    const style = boxStyle({ cx: spec.cx, cy: spec.cy, w: spec.s, h: spec.s }, view);
    const interactive = canHold ? (hasAxes || hasFallback || !!spec.click) : hasFallback || !!spec.click;
    const position = virtual.positions[spec.hookSide];
    const knob = (
      <span
        className="gp-stick-knob"
        style={{ "--kx": position.x, "--ky": position.y } as CSSProperties}
        aria-hidden="true"
      />
    );
    const display = spec.label === "Left stick" ? stickLabels.left : spec.label === "Right stick" ? stickLabels.right : spec.label;
    if (!interactive) {
      return (
        <span key={spec.id} className="gp-hotspot gp-stick" style={style} aria-hidden="true">
          {knob}
        </span>
      );
    }
    const bind = virtual.bindStick(spec.hookSide, {
      click: spec.click,
      fallback,
    });
    return (
      <button
        type="button"
        key={spec.id}
        className="gp-hotspot gp-stick"
        style={style}
        aria-label={spec.click ? label(spec.click) : display}
        title={spec.click ? `${display} · ${label(spec.click)}` : display}
        {...bind}
      >
        <span className="gp-label" aria-hidden="true">
          {display}
        </span>
        {knob}
      </button>
    );
  };
  return (
    <div className="controller-stage" data-layout={layout}>
      <div
        className="controller-shell"
        data-layout={layout}
        style={{ "--controller-aspect": controllerArtViews[layout].aspect } as CSSProperties}
        role="group"
        aria-label={ariaLabel}
      >
        <div className="controller-art-layer" aria-hidden="true">
          <ControllerArtwork layout={layout} />
        </div>
        {buttons.map((spec) => {
          const style = boxStyle(spec, view);
          const className = `gp-hotspot${spec.round ? " round" : ""}`;
          if (!spec.command) {
            return <span key={spec.id} className={className} style={style} aria-hidden="true" />;
          }
          return (
            <button
              type="button"
              key={spec.id}
              className={className}
              style={style}
              aria-label={spec.label}
              title={spec.command ? `${spec.label} · ${label(spec.command)}` : spec.label}
              {...virtual.bind(spec.command)}
            >
              <span className="gp-label" aria-hidden="true">
                {spec.label}
              </span>
            </button>
          );
        })}
        {sticks.map(stick)}
      </div>
    </div>
  );
}
