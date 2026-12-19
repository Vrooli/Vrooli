/**
 * Auto sky: Day while the sun is up where you are, Night otherwise.
 * Sunrise and sunset use the NOAA approximation (accurate to a few minutes).
 */

export type SkyMode = "auto" | "day" | "night";
export type Theme = "day" | "night";

export type SkyPlace = {
  /** Display name, e.g. "New York area". */
  name: string;
  lat: number;
  lon: number;
  /** How the place was found. */
  source: "device" | "settings" | "timezone";
};

/** Representative coordinates for common IANA time zones. */
const TZ_PLACES: Readonly<Record<string, readonly [string, number, number]>> = {
  "America/New_York": ["New York area", 40.71, -74.0],
  "America/Chicago": ["Chicago area", 41.88, -87.63],
  "America/Denver": ["Denver area", 39.74, -104.99],
  "America/Phoenix": ["Phoenix area", 33.45, -112.07],
  "America/Los_Angeles": ["Los Angeles area", 34.05, -118.24],
  "America/Toronto": ["Toronto area", 43.65, -79.38],
  "America/Vancouver": ["Vancouver area", 49.28, -123.12],
  "Europe/London": ["London area", 51.51, -0.13],
  "Europe/Dublin": ["Dublin area", 53.35, -6.26],
  "Europe/Paris": ["Paris area", 48.86, 2.35],
  "Europe/Berlin": ["Berlin area", 52.52, 13.4],
  "Europe/Madrid": ["Madrid area", 40.42, -3.7],
  "Europe/Rome": ["Rome area", 41.9, 12.5],
  "Europe/Amsterdam": ["Amsterdam area", 52.37, 4.9],
  "Asia/Tokyo": ["Tokyo area", 35.68, 139.69],
  "Asia/Kolkata": ["India", 22.57, 77.0],
  "Asia/Singapore": ["Singapore", 1.35, 103.82],
  "Australia/Sydney": ["Sydney area", -33.87, 151.21],
  "Pacific/Auckland": ["Auckland area", -36.85, 174.76],
};

/** Best guess of where the user is from the time zone alone. */
export function placeFromTimeZone(timeZone: string, now: Date): SkyPlace {
  const known = TZ_PLACES[timeZone];
  if (known) return { name: known[0], lat: known[1], lon: known[2], source: "timezone" };
  const offsetHours = -now.getTimezoneOffset() / 60;
  return { name: "", lat: 40, lon: offsetHours * 15, source: "timezone" };
}

export type SunTimes =
  | { kind: "normal"; rise: number; set: number }
  | { kind: "polar"; up: boolean };

/** Sunrise and sunset as local minutes after midnight for `date` at a place. */
export function sunTimes(date: Date, lat: number, lon: number): SunTimes {
  const start = new Date(date.getFullYear(), 0, 0);
  const dayOfYear = Math.floor((date.getTime() - start.getTime()) / 864e5);
  const g = ((2 * Math.PI) / 365) * (dayOfYear - 1);
  const eqTime = 229.18 * (0.000075 + 0.001868 * Math.cos(g) - 0.032077 * Math.sin(g) - 0.014615 * Math.cos(2 * g) - 0.040849 * Math.sin(2 * g));
  const decl = 0.006918 - 0.399912 * Math.cos(g) + 0.070257 * Math.sin(g) - 0.006758 * Math.cos(2 * g) + 0.000907 * Math.sin(2 * g) - 0.002697 * Math.cos(3 * g) + 0.00148 * Math.sin(3 * g);
  const rad = Math.PI / 180;
  const cosHa = Math.cos(90.833 * rad) / (Math.cos(lat * rad) * Math.cos(decl)) - Math.tan(lat * rad) * Math.tan(decl);
  if (cosHa > 1) return { kind: "polar", up: false };
  if (cosHa < -1) return { kind: "polar", up: true };
  const ha = Math.acos(cosHa) / rad;
  const tz = -date.getTimezoneOffset();
  const wrap = (v: number) => ((Math.round(v + tz) % 1440) + 1440) % 1440;
  return { kind: "normal", rise: wrap(720 - 4 * (lon + ha) - eqTime), set: wrap(720 - 4 * (lon - ha) - eqTime) };
}

export type SkyNow = {
  theme: Theme;
  /** Local minutes; null near the poles. */
  rise: number | null;
  set: number | null;
  /** The next switch, when there is one. */
  next: { to: Theme; at: number } | null;
};

export function skyAt(now: Date, place: SkyPlace): SkyNow {
  const t = sunTimes(now, place.lat, place.lon);
  if (t.kind === "polar") return { theme: t.up ? "day" : "night", rise: null, set: null, next: null };
  const minute = now.getHours() * 60 + now.getMinutes();
  const isDay = minute >= t.rise && minute < t.set;
  return { theme: isDay ? "day" : "night", rise: t.rise, set: t.set, next: isDay ? { to: "night", at: t.set } : { to: "day", at: t.rise } };
}

export function resolveTheme(mode: SkyMode, sky: SkyNow): Theme {
  return mode === "auto" ? sky.theme : mode;
}
