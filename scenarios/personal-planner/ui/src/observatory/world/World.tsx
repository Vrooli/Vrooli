import { forwardRef, useEffect, useRef } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useAppearance } from "../state/appearance";
import { usePreferences } from "../state/preferences";
import { CONSTELLATIONS, zodiacForDate } from "./constellations";
import { prepareStarfield } from "./starfield";
import { sceneUrl } from "./scenes";

/** Which plate sits behind each page. Calendar and Settings use framed vignettes. */
export type SceneKey = "today" | "inbox" | "cal" | "goals" | "review" | "settings";

type Layer = { scene: SceneKey; theme: "day" | "night"; className: string; plate: string };

function layersFor(phone: boolean): Layer[] {
  const both = (scene: SceneKey, className: string, day: string, night: string): Layer[] => [
    { scene, theme: "day", className, plate: day },
    { scene, theme: "night", className, plate: night },
  ];
  const instrument = phone ? "instrument-mobile" : "instrument-desktop";
  return [
    ...both("today", "band L-today", "day-wide", "night-wide"),
    ...both("inbox", "band L-inbox", "day-panorama", "night-panorama"),
    ...both("review", "band L-review", "lake-day", "lake-night"),
    ...both("goals", "band L-goals", "day-panorama", "night-panorama"),
    ...both("cal", "L-cal", phone ? "desk-mobile-day" : "desk-day", phone ? "desk-mobile-night" : "desk-night"),
    ...both("settings", "L-settings", instrument, instrument),
  ];
}

/** Four soft clouds at staggered heights, sizes and speeds. */
const CLOUDS = [0, 1, 2, 3].map((i) => ({ top: 8 + i * 9, width: 260 + i * 90, height: 60 + i * 18, duration: 140 + i * 55, delay: i * 47 }));

const STAR_FRAME_MS = 66;

function useStarfield(canvas: React.RefObject<HTMLCanvasElement | null>, active: boolean, still: boolean, kind: "page" | "aperture") {
  useEffect(() => {
    const el = canvas.current;
    if (!el || !active) return;
    let frame = 0;
    let paint = prepareStarfield(el, kind);
    paint?.(0);
    const onResize = () => { paint = prepareStarfield(el, kind); paint?.(performance.now()); };
    const observer = new ResizeObserver(onResize);
    observer.observe(el);
    if (!still) {
      let last = 0;
      const loop = (t: number) => {
        if (t - last > STAR_FRAME_MS) { last = t; paint?.(t); }
        frame = requestAnimationFrame(loop);
      };
      frame = requestAnimationFrame(loop);
    }
    return () => { cancelAnimationFrame(frame); observer.disconnect(); };
  }, [canvas, active, still, kind]);
}

export function StarCanvas({ className, id, kind }: { className?: string; id?: string; kind: "page" | "aperture" }) {
  const ref = useRef<HTMLCanvasElement>(null);
  const { theme, still } = useAppearance();
  const { prefs } = usePreferences();
  // The page sky follows Scenery (none when off) and Ambient life (stars hold still when off).
  const page = kind === "page";
  const shown = !page || (theme === "night" && prefs.scenery !== "off");
  useStarfield(ref, shown, still || (page && !prefs.ambient), kind);
  return <canvas ref={ref} className={className} id={id} />;
}

function ConstellationLayer({ on }: { on: boolean }) {
  const { t } = useTranslation();
  const zodiac = zodiacForDate(new Date());
  const figure = CONSTELLATIONS[zodiac];
  const at = ([x, y]: readonly [number, number, number?]) => [x * 4.2 + 40, y * 3.6 + 40] as const;
  const rings = [0, 1, 2, 3, 4];
  const spokes = [0, 1, 2, 3, 4, 5].map((i) => (i / 6) * Math.PI);
  return (
    <div className={`layer L-constellation${on ? " on" : ""}`}>
      <svg viewBox="0 0 520 470">
        {rings.map((i) => <ellipse key={`r${i}`} className="grid" cx="260" cy="250" rx={60 + i * 55} ry={40 + i * 42} />)}
        {spokes.map((a, i) => (
          <line key={`s${i}`} className="grid" x1={260 - Math.cos(a) * 300} y1={250 - Math.sin(a) * 230} x2={260 + Math.cos(a) * 300} y2={250 + Math.sin(a) * 230} style={{ strokeDasharray: "none" }} />
        ))}
        {figure.lines.map(([from, to], i) => {
          const a = figure.stars[from];
          const b = figure.stars[to];
          if (!a || !b) return null;
          const [x1, y1] = at(a);
          const [x2, y2] = at(b);
          return <line key={`l${i}`} x1={x1} y1={y1} x2={x2} y2={y2} />;
        })}
        {figure.stars.map((s, i) => {
          const [cx, cy] = at(s);
          return <circle key={`c${i}`} cx={cx} cy={cy} r={2.6 * (s[2] ?? 1)} />;
        })}
        <text x="300" y="30" textAnchor="middle">{t(strings.observatory.world.thisMonth, { sign: t(strings.observatory.zodiac[zodiac]) })}</text>
      </svg>
    </div>
  );
}

function Balloon() {
  return (
    <div className="balloon">
      <svg viewBox="0 0 40 58" aria-hidden="true">
        <defs>
          <clipPath id="blnC"><path d="M20 2C9.5 2 3 10 3 19.5 3 28.5 10 34.5 14 40h12c4-5.5 11-11.5 11-20.5C37 10 30.5 2 20 2Z" /></clipPath>
          <radialGradient id="blnH" cx=".34" cy=".3" r=".75"><stop offset="0" stopColor="#fff" stopOpacity=".5" /><stop offset=".45" stopColor="#fff" stopOpacity="0" /></radialGradient>
          <linearGradient id="blnS" x1="0" x2="1"><stop offset=".5" stopColor="#3a1f14" stopOpacity="0" /><stop offset="1" stopColor="#3a1f14" stopOpacity=".38" /></linearGradient>
        </defs>
        <g clipPath="url(#blnC)">
          <rect width="40" height="42" fill="#c0613c" />
          <path fill="#f2e6cf" d="M20 2C12 6 8.5 24 13 40h3.6C14 26 15 9 20 2Z" />
          <path fill="#f2e6cf" d="M20 2c8 4 11.5 22 7 38h-3.6C26 26 25 9 20 2Z" />
          <path fill="#d98a45" d="M3 17h34v3.2H3z" opacity=".9" />
          <rect width="40" height="42" fill="url(#blnS)" />
          <rect width="40" height="42" fill="url(#blnH)" />
        </g>
        <path d="M14 40h12l-1.6 3.4h-8.8Z" fill="#7d3f27" />
        <path d="m15.6 43.4 1.6 6.6m7.2-6.6-1.6 6.6m-3.6-6.6V50" stroke="#5a4334" strokeWidth=".6" fill="none" />
        <rect x="16.3" y="50" width="7.4" height="5.6" rx="1.2" fill="#8b6542" />
        <path d="M16.3 52.3h7.4m-7.4 1.6h7.4" stroke="#6b4a2e" strokeWidth=".5" />
      </svg>
    </div>
  );
}

/**
 * The scenery behind every page: sky gradient, star field (night), clouds and a
 * balloon (day), a rare comet, and one landscape plate per page. Scenery
 * (full, reduced, off) and Ambient life come from the workspace preferences. Switching pages
 * crossfades plates; scrolling the page drives a slow camera dolly via `--cam`.
 */
export const World = forwardRef<HTMLDivElement, { scene: SceneKey }>(function World({ scene }, ref) {
  const { theme, device } = useAppearance();
  const { prefs } = usePreferences();
  const phone = device === "phone";
  // Ambient life: drifting clouds and a balloon by day, the odd comet at night.
  const ambient = prefs.ambient && prefs.scenery !== "off";
  return (
    <div className="world" id="world" data-scene={scene} data-scenery={prefs.scenery} ref={ref} aria-hidden="true">
      <div className="skyg" />
      <StarCanvas className="stars" id="stars" kind="page" />
      {ambient ? CLOUDS.map((c) => (
        <div key={c.top} className="cloud" style={{ top: `${c.top}%`, width: c.width, height: c.height, animationDuration: `${c.duration}s`, animationDelay: `-${c.delay}s` }} />
      )) : null}
      {ambient ? <Balloon /> : null}
      {ambient ? <div className="comet" /> : null}
      {layersFor(phone).map((l) => (
        <div
          key={`${l.scene}-${l.theme}-${l.plate}`}
          className={`layer ${l.className}${l.scene === scene && l.theme === theme ? " on" : ""}`}
          style={{ backgroundImage: `url(${sceneUrl(l.plate)})` }}
        />
      ))}
      <div className={`layer shimmer${scene === "review" && theme === "night" ? " on" : ""}`} />
      <ConstellationLayer on={scene === "goals" && theme === "night"} />
    </div>
  );
});
