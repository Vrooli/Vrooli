import type { DeviceGeometry, EnclosureGeometry } from "../../../lib/deviceGeometry";
import { KEYBOARD_COLUMNS, KEYBOARD_ROWS, keyboardColumns, keyboardKeyHeight, screenBox } from "../../../lib/deviceGeometry";
import { surfaceChromeBands, type LeaderSurface, type Rect } from "../../../lib/leaderSurface";
import type { MachineGeometry, MachineState } from "../../../lib/machineGeometry";

/**
 * Shared drawing primitives for the device silhouettes.
 *
 * [REQ:P0-002e] These draw a recognisable enclosure, never a specific product.
 * The leader's device class is self-declared and operator-editable, so the
 * silhouette must not imply a hardware identity the console cannot verify.
 *
 * Every shape is in device units from `DEVICE_GEOMETRY` and rendered through a
 * viewBox whose aspect matches its element, so nothing is stretched.
 */

/**
 * The enclosure body: filled panel, rim highlight, and the recessed opening.
 *
 * `faceFill` overrides what fills that opening, which is how a lit state stays
 * one prop rather than a fork per caller: a device passes the lit-screen token
 * while it drives a session, a machine passes the live-face token while it is
 * dispatchable, and everything else passes nothing.
 */
export function Enclosure({ geometry, faceFill, bodyFill, screenFill }: { geometry: EnclosureGeometry; faceFill?: string; bodyFill?: string; screenFill?: string }) {
  const box = screenBox(geometry);
  const radius = geometry.radius;
  return <>
    {/* Outer edge: a hairline darker than the pane, so the body sits in front
        of the surface behind it rather than merging with it. */}
    <rect x="0" y="0" width={geometry.width} height={geometry.height} rx={radius} fill={bodyFill ?? "var(--wc-device-body)"} stroke="var(--wc-device-edge)" strokeWidth="1" />
    {/* Recessed screen. */}
    <rect
      x={box.x}
      y={box.y}
      width={box.width}
      height={box.height}
      rx={geometry.screenRadius}
      fill={faceFill ?? screenFill ?? "var(--wc-device-screen)"}
    />
    {/* Inner bezel shadow: the recess reads as cut into the body. */}
    <rect
      x={box.x - 0.5}
      y={box.y - 0.5}
      width={box.width + 1}
      height={box.height + 1}
      rx={geometry.screenRadius + 0.5}
      fill="none"
      stroke="var(--wc-device-screen-rim)"
      strokeWidth="1"
    />
    {/* Lit top edge — the one highlight that makes the panel a lit object. */}
    <path
      d={`M${String(radius * 0.9)} 1.1 H${String(geometry.width - radius * 0.9)}`}
      fill="none"
      stroke="var(--wc-device-rim-bright)"
      strokeWidth="1.2"
      strokeLinecap="round"
      opacity="0.7"
    />
  </>;
}

/** A laptop's wedge base, wider than its lid, drawn below the panel. */
export function WedgeBase({ geometry }: { geometry: DeviceGeometry }) {
  const top = geometry.height + 2;
  const bottom = geometry.height + geometry.baseHeight;
  const lip = geometry.width * 0.035;
  const inset = 9;
  return <>
    <path
      d={`M${String(-lip)} ${String(top)} H${String(geometry.width + lip)} L${String(geometry.width + lip - inset)} ${String(bottom)} H${String(-lip + inset)} Z`}
      fill="var(--wc-device-body-shade)"
    />
    <path d={`M${String(-lip)} ${String(top)} H${String(geometry.width + lip)}`} stroke="var(--wc-device-rim)" strokeWidth="1.2" fill="none" />
    {/* Trackpad recess — the one detail that reads "laptop" rather than "slab". */}
    <rect
      x={geometry.width / 2 - geometry.width * 0.09}
      y={top + (bottom - top) * 0.28}
      width={geometry.width * 0.18}
      height={(bottom - top) * 0.34}
      rx="2"
      fill="var(--wc-device-screen)"
      opacity="0.55"
    />
  </>;
}

/** A monitor's neck and foot, drawn below the panel. */
export function MonitorStand({ geometry }: { geometry: DeviceGeometry }) {
  const centre = geometry.width / 2;
  const top = geometry.height;
  const neckWidth = geometry.width * 0.09;
  const neckHeight = geometry.baseHeight * 0.72;
  const footWidth = geometry.width * 0.34;
  const footHeight = geometry.baseHeight - neckHeight;
  return <>
    <path
      d={`M${String(centre - neckWidth / 2)} ${String(top)} H${String(centre + neckWidth / 2)} L${String(centre + neckWidth / 2 + 4)} ${String(top + neckHeight)} H${String(centre - neckWidth / 2 - 4)} Z`}
      fill="var(--wc-device-body-shade)"
    />
    <rect
      x={centre - footWidth / 2}
      y={top + neckHeight}
      width={footWidth}
      height={footHeight}
      rx={footHeight / 2}
      fill="var(--wc-device-body)"
    />
  </>;
}

/** Phone speaker island, inside the screen's top margin. */
export function Island({ geometry }: { geometry: DeviceGeometry }) {
  const width = geometry.width * 0.21;
  const height = geometry.bezel * 0.95;
  return <rect
    x={geometry.width / 2 - width / 2}
    y={geometry.bezel + height * 0.55}
    width={width}
    height={height}
    rx={height / 2}
    fill="var(--wc-device-body-shade)"
  />;
}

/** Phone home indicator, in the chin. */
export function HomeBar({ geometry }: { geometry: DeviceGeometry }) {
  const width = geometry.width * 0.35;
  return <rect
    x={geometry.width / 2 - width / 2}
    y={geometry.height - geometry.chin / 2 - 1.4}
    width={width}
    height="2.8"
    rx="1.4"
    fill="var(--wc-device-detail)"
  />;
}

/** A small lens dot centred in the top bezel. */
export function Camera({ geometry }: { geometry: DeviceGeometry }) {
  return <circle cx={geometry.width / 2} cy={geometry.bezel / 2} r={Math.min(2.2, geometry.bezel / 3)} fill="var(--wc-device-detail)" />;
}

/** Phone side buttons, drawn just outside the enclosure edges. */
export function SideButtons({ geometry }: { geometry: DeviceGeometry }) {
  const unit = geometry.height / 400;
  return <>
    <rect x={geometry.width - 1} y={86 * unit} width="3" height={46 * unit} rx="1.5" fill="var(--wc-device-body-shade)" />
    <rect x="-2" y={74 * unit} width="3" height={24 * unit} rx="1.5" fill="var(--wc-device-body-shade)" />
    <rect x="-2" y={106 * unit} width="3" height={24 * unit} rx="1.5" fill="var(--wc-device-body-shade)" />
  </>;
}

/** A brand-neutral relief mark in a monitor's chin. */
export function ChinMark({ geometry }: { geometry: DeviceGeometry }) {
  const width = geometry.width * 0.07;
  return <rect
    x={geometry.width / 2 - width / 2}
    y={geometry.height - geometry.chin / 2 - 1.2}
    width={width}
    height="2.4"
    rx="1.2"
    fill="var(--wc-device-detail)"
    opacity="0.55"
  />;
}

/**
 * A stylised key plate filling screen space the leader's keyboard covers.
 *
 * It is deliberately glyphless and non-interactive: it explains why the
 * follower is suddenly seeing fewer rows, and must never read as something a
 * viewer could type on.
 */
export function KeyPlate({ x, y, width, height }: { x: number; y: number; width: number; height: number }) {
  const { gap, padX, keyWidth } = keyboardColumns(width);
  const keyHeight = keyboardKeyHeight(width, height);
  if (keyHeight <= 0.5 || keyWidth <= 0.5) return null;
  const radius = Math.min(keyWidth, keyHeight) / 4;
  // Padding is whatever the key rows leave over, split top and bottom, which
  // stands in for a real keyboard's suggestion strip.
  const rowsHeight = KEYBOARD_ROWS * keyHeight + (KEYBOARD_ROWS - 1) * gap;
  const padY = Math.max(0, (height - rowsHeight) / 2);
  const inner = width - padX * 2;

  // Row key counts and their left/right inset, which is what makes a keyboard
  // read as staggered rather than as a grid.
  const layout = [
    { count: KEYBOARD_COLUMNS, inset: 0 },
    { count: KEYBOARD_COLUMNS - 1, inset: 0.05 },
    { count: KEYBOARD_COLUMNS - 2, inset: 0.11 },
  ];

  const keys: { x: number; y: number; width: number; height: number }[] = [];
  layout.forEach(({ count, inset: insetRatio }, row) => {
    const inset = inner * insetRatio;
    const available = inner - inset * 2;
    const rowKeyWidth = (available - gap * (count - 1)) / count;
    for (let index = 0; index < count; index++) {
      keys.push({
        x: x + padX + inset + index * (rowKeyWidth + gap),
        y: y + padY + row * (keyHeight + gap),
        width: Math.max(0.5, rowKeyWidth),
        height: keyHeight,
      });
    }
  });
  // Bottom row: modifier, space, modifier.
  const bottomY = y + padY + 3 * (keyHeight + gap);
  const modifier = inner * 0.16;
  const space = inner - modifier * 2 - gap * 2;
  keys.push({ x: x + padX, y: bottomY, width: modifier, height: keyHeight });
  keys.push({ x: x + padX + modifier + gap, y: bottomY, width: Math.max(0.5, space), height: keyHeight });
  keys.push({ x: x + padX + modifier + space + gap * 2, y: bottomY, width: modifier, height: keyHeight });

  return <g aria-hidden="true">
    <rect x={x} y={y} width={width} height={height} fill="var(--wc-device-keyplate)" />
    {keys.map((key, index) => (
      <rect key={index} x={key.x} y={key.y} width={key.width} height={key.height} rx={radius} fill="var(--wc-device-keycap)" />
    ))}
  </g>;
}

// ── Leader screen chrome ─────────────────────────────────────────────────────
//
// The simplified picture of the window that owns the session: its sidebar, side
// panel, header and composer, drawn exactly where the leader declared them. The
// bands are the complement of the declared terminal rect, so the terminal the
// follower mirrors always lands in the hole the chrome leaves. Every shape is
// low-contrast: this explains the leader's layout; it is never the follower's
// own UI.

function clamp01(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(1, Math.max(0, value));
}

/** Horizontal padding inside a chrome band, kept clear of hairline widths. */
function bandPad(rect: Rect, share: number, min: number): number {
  return Math.max(min, Math.min(rect.width, rect.height) * share);
}

export function ScreenChrome({
  geometry,
  surface,
  keyboardShare,
  kbOpen,
  clipId,
}: {
  geometry: DeviceGeometry;
  surface: LeaderSurface;
  keyboardShare: number;
  kbOpen: boolean;
  clipId: string;
}) {
  const box = screenBox(geometry);
  const plateHeight = kbOpen ? box.height * clamp01(keyboardShare) : 0;
  const usable: Rect = { x: box.x, y: box.y, width: box.width, height: Math.max(1, box.height - plateHeight) };
  const bands = surfaceChromeBands(surface, usable);
  const has = (kind: LeaderSurface["chrome"][number]): boolean => surface.chrome.includes(kind);
  return <g clipPath={`url(#${clipId})`} aria-hidden="true" data-testid="device-screen-chrome" data-chrome={surface.chrome.join(",")}>
    {has("sidebar") && bands.sidebar.width > 0.5 && <SidebarBand rect={bands.sidebar} />}
    {has("panel") && bands.panel.width > 0.5 && <PanelBand rect={bands.panel} />}
    {has("header") && bands.header.height > 0.5 && <HeaderBand rect={bands.header} />}
    {has("composer") && bands.composer.height > 0.5 && <ComposerBand rect={bands.composer} />}
  </g>;
}

/** A left rail of session rows. */
function SidebarBand({ rect }: { rect: Rect }) {
  const pad = bandPad(rect, 0.14, 1.4);
  const rowHeight = Math.max(1.2, Math.min(rect.height * 0.028, rect.width * 0.1));
  const gap = rowHeight * 0.95;
  const headerRow = rowHeight * 1.15;
  const startY = rect.y + pad + headerRow + pad;
  const available = rect.y + rect.height - pad - startY;
  const rows = Math.max(0, Math.min(10, Math.floor((available + gap) / (rowHeight + gap))));
  const full = Math.max(1, rect.width - pad * 2);
  return <g>
    <rect x={rect.x} y={rect.y} width={rect.width} height={rect.height} fill="var(--wc-device-chrome)" />
    <rect x={rect.x + rect.width - 0.6} y={rect.y} width="0.6" height={rect.height} fill="var(--wc-device-chrome-line)" />
    {/* Brand chip and title, so the rail reads as an app sidebar. */}
    <rect x={rect.x + pad} y={rect.y + pad} width={headerRow} height={headerRow} rx={headerRow * 0.3} fill="var(--wc-device-chrome-accent)" opacity="0.9" />
    <rect x={rect.x + pad + headerRow + pad * 0.7} y={rect.y + pad + headerRow * 0.25} width={Math.max(1, full * 0.5)} height={headerRow * 0.5} rx={headerRow * 0.25} fill="var(--wc-device-chrome-strong)" />
    {Array.from({ length: rows }).map((_, index) => (
      <rect
        key={index}
        x={rect.x + pad}
        y={startY + index * (rowHeight + gap)}
        rx={rowHeight / 2}
        width={index === 0 ? full : full * (0.66 + ((index * 7) % 6) / 20)}
        height={rowHeight}
        fill={index === 0 ? "var(--wc-device-chrome-strong)" : "var(--wc-device-chrome-item)"}
      />
    ))}
  </g>;
}

/** A right inspector rail. */
function PanelBand({ rect }: { rect: Rect }) {
  const pad = bandPad(rect, 0.13, 1.4);
  const bar = Math.max(1.1, Math.min(rect.height * 0.03, rect.width * 0.1));
  const full = Math.max(1, rect.width - pad * 2);
  const blocks = [0.6, 0.92, 0.72, 0.88, 0.5, 0.8, 0.66, 0.9];
  return <g>
    <rect x={rect.x} y={rect.y} width={rect.width} height={rect.height} fill="var(--wc-device-chrome)" />
    <rect x={rect.x} y={rect.y} width="0.6" height={rect.height} fill="var(--wc-device-chrome-line)" />
    <rect x={rect.x + pad} y={rect.y + pad} width={Math.max(1, rect.width * 0.34)} height={bar * 1.2} rx={bar * 0.6} fill="var(--wc-device-chrome-strong)" />
    {blocks.map((share, index) => (
      <rect
        key={index}
        x={rect.x + pad}
        y={rect.y + pad * 2.2 + bar * 1.8 + index * (bar + pad * 0.7)}
        width={full * share}
        height={bar * 0.8}
        rx={bar * 0.4}
        fill="var(--wc-device-chrome-item)"
      />
    ))}
  </g>;
}

/** A title bar above the terminal. */
function HeaderBand({ rect }: { rect: Rect }) {
  const pad = bandPad(rect, 0.22, 1);
  const height = Math.max(1.2, rect.height - pad * 2);
  const rightW = Math.max(1.2, Math.min(rect.width * 0.12, height * 2.4));
  return <g>
    <rect x={rect.x} y={rect.y} width={rect.width} height={rect.height} fill="var(--wc-device-chrome-raised)" />
    <rect x={rect.x} y={rect.y + rect.height - 0.6} width={rect.width} height="0.6" fill="var(--wc-device-chrome-line)" />
    <rect x={rect.x + pad} y={rect.y + pad} width={Math.max(1, rect.width * 0.3)} height={height} rx={height / 2} fill="var(--wc-device-chrome-strong)" />
    <rect
      x={rect.x + rect.width - pad - rightW}
      y={rect.y + pad}
      width={rightW}
      height={height}
      rx={height / 2}
      fill="var(--wc-device-chrome-item)"
    />
  </g>;
}

/** The input bar at the foot of the window: a compact field and a send button
 * that together occupy the middle of the band rather than filling it. */
function ComposerBand({ rect }: { rect: Rect }) {
  const field = Math.max(1.4, rect.height * 0.52);
  const padX = Math.max(1.2, rect.width * 0.04);
  const button = field;
  const fieldWidth = Math.max(1, rect.width - padX * 3 - button);
  const y = rect.y + (rect.height - field) / 2;
  return <g>
    <rect x={rect.x} y={rect.y} width={rect.width} height={rect.height} fill="var(--wc-device-chrome-raised)" />
    <rect x={rect.x} y={rect.y} width={rect.width} height="0.6" fill="var(--wc-device-chrome-line)" />
    <rect x={rect.x + padX} y={y} width={fieldWidth} height={field} rx={field / 2} fill="var(--wc-device-chrome)" stroke="var(--wc-device-chrome-line)" strokeWidth="0.8" />
    <rect x={rect.x + padX + field * 0.5} y={y + field * 0.34} width={Math.max(1, fieldWidth * 0.4)} height={field * 0.32} rx={field * 0.16} fill="var(--wc-device-chrome-item)" />
    <circle cx={rect.x + rect.width - padX - button / 2} cy={rect.y + rect.height / 2} r={button / 2} fill="var(--wc-device-chrome-accent)" />
  </g>;
}

// ── Machine chassis parts ────────────────────────────────────────────────────
//
// A machine is compute, not a screen. Most are headless, and all the console
// knows about one is `kind`, `os` and `arch` — so the enclosure stays neutral
// and the recess reads as a vent face rather than as glass. What tells an
// operator whether a machine is usable is the lamp, not the shape.

/**
 * The vent grille filling the run of the face the lamp does not claim.
 *
 * It is the chassis equivalent of the screen: the one recess that says what the
 * enclosure is for. Slots run in columns on a wide chassis and in rows on a
 * tall one, so the grille reads as venting rather than as a stretched pattern.
 */
export function VentFace({ geometry, live = false }: { geometry: MachineGeometry; live?: boolean }) {
  const box = screenBox(geometry);
  const fill = live ? "var(--wc-machine-lamp-live)" : "var(--wc-device-detail)";
  const opacity = live ? 0.5 : 0.62;
  const run = geometry.ventRun;
  const count = geometry.vents;
  const slots: { x: number; y: number; width: number; height: number }[] = [];

  if (geometry.ventDirection === "horizontal") {
    // Rows: the slot and the gap are equal, so `count` slots and `count - 1`
    // gaps fill the band exactly.
    const band = box.height * 0.62;
    const step = band / (count * 2 - 1);
    for (let index = 0; index < count; index++) {
      slots.push({ x: box.x + box.width * 0.18, y: box.y + box.height * 0.19 + index * step * 2, width: box.width * run, height: step });
    }
  } else {
    const band = box.width * run;
    const step = band / (count * 2 - 1);
    const height = box.height * 0.58;
    for (let index = 0; index < count; index++) {
      slots.push({ x: box.x + box.width * 0.1 + index * step * 2, y: box.y + (box.height - height) / 2, width: step, height });
    }
  }

  return <g>
    {slots.map((slot, index) => (
      <rect
        key={index}
        x={slot.x}
        y={slot.y}
        width={slot.width}
        height={slot.height}
        rx={Math.min(slot.width, slot.height) / 2}
        fill={fill}
        opacity={opacity}
      />
    ))}
  </g>;
}

/**
 * The status lamp, and the reason the chassis needs only one shape.
 *
 * A second, permanently unlit lamp sits below it so a single lit lamp reads as
 * a state rather than as a detail that happens to be there. An unenrolled
 * machine drops the halo entirely: it has never answered, and a glow would
 * imply it had.
 */
export function StatusLamp({ geometry, state }: { geometry: MachineGeometry; state: MachineState }) {
  const box = screenBox(geometry);
  const cx = box.x + box.width * 0.885;
  const cy = box.y + box.height / 2;
  const radius = Math.max(5, box.width * 0.026);
  const fill = state === "dispatchable"
    ? "var(--wc-machine-lamp-live)"
    : state === "offline" ? "var(--wc-machine-lamp-offline)" : "var(--wc-machine-lamp-dark)";

  return <g>
    {state !== "unenrolled" && <circle
      cx={cx}
      cy={cy}
      r={radius * 2.6}
      fill={fill}
      opacity="0.32"
      className={state === "dispatchable" ? "wc-machine-lamp-halo" : undefined}
    />}
    <circle cx={cx} cy={cy} r={radius} fill={fill} />
    <circle cx={cx} cy={cy + radius * 3.4} r={radius * 0.62} fill="var(--wc-device-detail)" opacity="0.5" />
  </g>;
}

/** Two low feet, drawn below the panel. The chassis analogue of a stand. */
export function ChassisFeet({ geometry }: { geometry: MachineGeometry }) {
  const width = geometry.width * 0.13;
  return <>
    <rect x={geometry.width * 0.11} y={geometry.height} width={width} height={geometry.baseHeight} rx={geometry.baseHeight / 2} fill="var(--wc-device-body-shade)" />
    <rect x={geometry.width * 0.76} y={geometry.height} width={width} height={geometry.baseHeight} rx={geometry.baseHeight / 2} fill="var(--wc-device-body-shade)" />
  </>;
}

/** Mounting ears, drawn just outside a rack chassis' left and right edges. */
export function RackEars({ geometry }: { geometry: MachineGeometry }) {
  const height = geometry.height * 0.52;
  const y = (geometry.height - height) / 2;
  return <>
    <rect x="-7" y={y} width="7" height={height} rx="2" fill="var(--wc-device-body-shade)" />
    <rect x={geometry.width} y={y} width="7" height={height} rx="2" fill="var(--wc-device-body-shade)" />
  </>;
}
