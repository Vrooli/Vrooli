import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react";
import { flushSync } from "react-dom";
import { placeFromTimeZone, resolveTheme, skyAt, type SkyMode, type SkyNow, type SkyPlace, type Theme } from "../sky/sun";
import { setHourCycle, type HourCycle } from "../model/time";
import { usePreferences } from "./preferences";

/** Below this width Planner uses the phone composition (bottom bar, sheets, day strip). */
export const PHONE_MAX_WIDTH = 760;
const SKY_RECHECK_MS = 60_000;
/** This device's time format; a device trait, so it lives beside the locale, not on the workspace. */
const CLOCK_KEY = "planner.clock.v1";

export type Device = "desktop" | "phone";

type Appearance = {
  skyMode: SkyMode;
  theme: Theme;
  sky: SkyNow;
  place: SkyPlace;
  device: Device;
  calm: boolean;
  /** True when motion should stop: Calm, or the device asks for reduced motion. */
  still: boolean;
  /** How times of day are written: 24-hour or 12-hour. */
  clock: HourCycle;
  setSkyMode: (mode: SkyMode) => void;
  setCalm: (calm: boolean) => void;
  setClock: (clock: HourCycle) => void;
};

const AppearanceContext = createContext<Appearance | null>(null);

function useMediaQuery(query: string): boolean {
  const [matches, setMatches] = useState(() => typeof window !== "undefined" && window.matchMedia(query).matches);
  useEffect(() => {
    const mq = window.matchMedia(query);
    const onChange = () => setMatches(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, [query]);
  return matches;
}

function useMinuteClock(): Date {
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const id = window.setInterval(() => setNow(new Date()), SKY_RECHECK_MS);
    return () => window.clearInterval(id);
  }, []);
  return now;
}

function currentTimeZone(): string {
  try {
    return Intl.DateTimeFormat().resolvedOptions().timeZone;
  } catch {
    return "";
  }
}

/**
 * Browser and phone chrome (status bar, Safari toolbar tint) take the top of
 * the current sky. The colour is read from the stylesheet's `--sky-top`, so
 * the theme tokens stay the one source; every theme-color meta gets it, since
 * the media-scoped launch guesses would otherwise follow the device scheme.
 */
function paintBrowserChrome() {
  const color = getComputedStyle(document.body).getPropertyValue("--sky-top").trim();
  if (!color) return;
  for (const meta of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) meta.content = color;
}

/** Runs a theme change inside a view transition when motion is allowed. */
function withViewTransition(still: boolean, apply: () => void) {
  const doc = document as Document & { startViewTransition?: (cb: () => void) => unknown };
  if (still || typeof doc.startViewTransition !== "function") {
    apply();
    return;
  }
  doc.startViewTransition(() => flushSync(apply));
}

export function AppearanceProvider({ children }: { children: ReactNode }) {
  const { prefs, update } = usePreferences();
  const phone = useMediaQuery(`(max-width: ${PHONE_MAX_WIDTH}px)`);
  const reducedMotion = useMediaQuery("(prefers-reduced-motion: reduce)");
  const now = useMinuteClock();
  const place = useMemo<SkyPlace>(() => prefs.skyPlace ?? placeFromTimeZone(currentTimeZone(), now), [prefs.skyPlace, now]);
  const sky = useMemo(() => skyAt(now, place), [now, place]);
  const target = resolveTheme(prefs.sky, sky);
  const [theme, setTheme] = useState<Theme>(target);
  const [clock, setClockState] = useState<HourCycle>(readClock);
  const device: Device = phone ? "phone" : "desktop";
  const still = prefs.calm || reducedMotion;

  // Times across every page read the module value; keep it in step with this device.
  useEffect(() => { setHourCycle(clock); }, [clock]);

  useEffect(() => {
    if (target !== theme) withViewTransition(still, () => setTheme(target));
  }, [target, theme, still]);

  useEffect(() => {
    document.body.className = `${theme} ${device}${prefs.calm ? " calm" : ""}`;
    paintBrowserChrome();
  }, [theme, device, prefs.calm]);

  const setSkyMode = useCallback((mode: SkyMode) => update({ sky: mode }), [update]);
  const setCalm = useCallback((calm: boolean) => update({ calm }), [update]);
  const setClock = useCallback((next: HourCycle) => {
    setClockState(next);
    try { window.localStorage.setItem(CLOCK_KEY, next); } catch { /* blocked storage: keep it for this visit */ }
  }, []);

  const value = useMemo<Appearance>(
    () => ({ skyMode: prefs.sky, theme, sky, place, device, calm: prefs.calm, still, clock, setSkyMode, setCalm, setClock }),
    [prefs.sky, prefs.calm, theme, sky, place, device, still, clock, setSkyMode, setCalm, setClock],
  );
  return <AppearanceContext.Provider value={value}>{children}</AppearanceContext.Provider>;
}

/** This device's saved time format, or 24-hour, which the plan uses by default. */
function readClock(): HourCycle {
  try {
    return window.localStorage.getItem(CLOCK_KEY) === "12" ? "12" : "24";
  } catch {
    return "24";
  }
}

// Prime the formatter before the first render so a 12-hour device never flashes 24-hour.
if (typeof window !== "undefined") setHourCycle(readClock());

export function useAppearance(): Appearance {
  const value = useContext(AppearanceContext);
  if (!value) throw new Error("useAppearance must be used inside AppearanceProvider");
  return value;
}
