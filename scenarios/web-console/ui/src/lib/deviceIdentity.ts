import { newCorrelationId } from "./requestId";
import type { DeviceArchetype } from "./deviceArchetype";

const DEVICE_ID_KEY = "wc.deviceId";
const DEVICE_LABEL_KEY = "wc.deviceLabel";

export interface DeviceIdentity {
  id: string;
  label: string;
  /**
   * Display-only device family, used by a follower to frame this client's
   * session. It is derived from `screen`, which — unlike the terminal grid —
   * does not change when a virtual keyboard opens. It is never an
   * authorization signal and never a hardware identity claim.
   */
  deviceClass: DeviceArchetype;
}

export function deviceIdentity(): DeviceIdentity {
  const storedID = localStorage.getItem(DEVICE_ID_KEY);
  const id = storedID || newCorrelationId();
  if (!storedID) localStorage.setItem(DEVICE_ID_KEY, id);
  const storedLabel = localStorage.getItem(DEVICE_LABEL_KEY);
  const label = storedLabel || defaultDeviceLabel();
  if (!storedLabel) localStorage.setItem(DEVICE_LABEL_KEY, label);
  return { id, label, deviceClass: deviceClassFromScreen() };
}

export function setDeviceLabel(label: string): void { localStorage.setItem(DEVICE_LABEL_KEY, label.trim()); }

/**
 * Classify this device from its physical screen.
 *
 * The label is operator-editable and free-form, so it cannot drive geometry.
 * The terminal grid can, but must not: it shrinks whenever a virtual keyboard
 * opens, which would make a phone reclassify itself as a laptop mid-session.
 * `screen.width`/`screen.height` are stable for the life of the device.
 *
 * The aspect thresholds mirror `archetypeForGrid` so the declared class and
 * the grid-derived fallback agree on the same device.
 */
export function deviceClassFromScreen(): DeviceArchetype {
  if (typeof screen === "undefined") return "laptop";
  const width = screen.width;
  const height = screen.height;
  if (!width || !height) return "laptop";
  const short = Math.min(width, height);
  const long = Math.max(width, height);
  // Touch devices are sized by their short edge; a desktop display is not.
  const touch = typeof navigator !== "undefined" && navigator.maxTouchPoints > 0;
  const aspect = long / short;
  if (touch && short < 600) return "phone";
  // A tablet is a touch device that is not obviously landscape. Testing the
  // short edge alone classified a 1080p touch laptop as a tablet (short 1080),
  // which drew a portrait frame around a landscape desktop.
  if (touch && short < 1100 && aspect < 1.6) return "tablet";
  if (aspect >= 2.1) return "ultrawide";
  if (long >= 2000) return "monitor";
  return "laptop";
}

function defaultDeviceLabel(): string {
  const agent = typeof navigator === "undefined" ? "" : navigator.userAgent;
  const deviceClass = deviceClassFromScreen();
  if (/iPhone/i.test(agent) && deviceClass === "phone") return "iPhone";
  if (/iPad|Tablet/i.test(agent) && deviceClass === "tablet") return "Tablet";
  if (/Android/i.test(agent) && deviceClass === "phone") return "Android phone";
  switch (deviceClass) {
    case "phone": return "Phone";
    case "tablet": return "Tablet";
    case "monitor": return "Monitor";
    case "ultrawide": return "Ultrawide display";
    case "laptop": return "Desktop";
  }
  return "Desktop";
}
