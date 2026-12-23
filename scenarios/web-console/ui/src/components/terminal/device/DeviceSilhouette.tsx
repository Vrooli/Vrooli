import { useId } from "react";
import type { DeviceArchetype } from "../../../lib/deviceArchetype";
import { deviceGeometryFor, screenBox } from "../../../lib/deviceGeometry";
import { type LeaderSurface } from "../../../lib/leaderSurface";
import { Camera, ChinMark, Enclosure, HomeBar, Island, KeyPlate, MonitorStand, ScreenChrome, SideButtons, WedgeBase } from "./silhouetteParts";

export interface DeviceSilhouetteProps {
  archetype: DeviceArchetype;
  /** Fraction of the screen aperture the leader's keyboard covers, from the bottom. */
  keyboardShare: number;
  /** Draw the leader's virtual keyboard in the space its grid vacated. */
  kbOpen: boolean;
  /** Light the screen when this device owns a session's lease. */
  screenLit?: boolean;
  /** The leader's declared window composition, or null for a bare screen. */
  surface?: LeaderSurface | null;
}

/**
 * One archetype's enclosure, drawn in device units.
 *
 * The viewBox aspect equals the element aspect — the frame is sized from the
 * same geometry table — so the default `preserveAspectRatio` scales everything
 * uniformly. Corner radii stay circular and details keep their proportions at
 * every size, which the previous stretched unit-square viewBox could not do.
 *
 * The enclosure is material, not line art: a graded body, a lit top edge, a
 * recessed glass screen and the leader's chrome inside it. Screen content is
 * clipped to the recess so nothing overhangs the bezel.
 */
export function DeviceSilhouette({ archetype, keyboardShare, kbOpen, screenLit = false, surface = null }: DeviceSilhouetteProps) {
  const geometry = deviceGeometryFor(archetype, surface?.aspect ?? null);
  const box = screenBox(geometry);
  const plateHeight = box.height * Math.min(1, Math.max(0, keyboardShare));
  const screenClip = `wc-screen-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;
  const bodyGradient = `wc-body-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;
  const glassGradient = `wc-glass-${useId().replace(/[^a-zA-Z0-9]/g, "")}`;

  return <svg
    data-testid="device-silhouette"
    data-screen-lit={screenLit ? "true" : "false"}
    aria-hidden="true"
    className="absolute inset-0 h-full w-full overflow-visible"
    viewBox={`0 0 ${String(geometry.width)} ${String(geometry.height)}`}
  >
    <defs>
      <clipPath id={screenClip}>
        <rect x={box.x} y={box.y} width={box.width} height={box.height} rx={geometry.screenRadius} />
      </clipPath>
      <linearGradient id={bodyGradient} x1="0" y1="0" x2="0" y2="1">
        <stop offset="0" stopColor="var(--wc-device-body-hi)" />
        <stop offset="1" stopColor="var(--wc-device-body-lo)" />
      </linearGradient>
      <linearGradient id={glassGradient} x1="0" y1="0" x2="0.35" y2="1">
        <stop offset="0" stopColor="var(--wc-device-screen-hi)" />
        <stop offset="0.55" stopColor="var(--wc-device-screen)" />
        <stop offset="1" stopColor="var(--wc-device-screen)" />
      </linearGradient>
    </defs>
    {geometry.base === "wedge" && <WedgeBase geometry={geometry} />}
    {geometry.base === "stand" && <MonitorStand geometry={geometry} />}
    <Enclosure
      geometry={geometry}
      bodyFill={`url(#${bodyGradient})`}
      screenFill={screenLit ? "rgb(var(--wc-accent) / 0.32)" : `url(#${glassGradient})`}
    />
    {surface && <ScreenChrome geometry={geometry} surface={surface} keyboardShare={keyboardShare} kbOpen={kbOpen} clipId={screenClip} />}
    {kbOpen && plateHeight > 0 && <g clipPath={`url(#${screenClip})`}>
      <KeyPlate x={box.x} y={box.y + box.height - plateHeight} width={box.width} height={plateHeight} />
    </g>}
    {archetype === "phone" && <><Island geometry={geometry} /><HomeBar geometry={geometry} /><SideButtons geometry={geometry} /></>}
    {archetype === "tablet" && <><Camera geometry={geometry} /><HomeBar geometry={geometry} /></>}
    {archetype === "laptop" && <Camera geometry={geometry} />}
    {(archetype === "monitor" || archetype === "ultrawide") && <ChinMark geometry={geometry} />}
  </svg>;
}
