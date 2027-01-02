import type { Device, DeviceTransport, OnboardingReport, OnboardingRung } from "../../api/deviceControl";
import { hasTransportKind } from "../../api/topology";

// A device "situation" is the plain-language read of why a device is (or is
// not) reachable, and what the person should do next. It is derived from the
// server's onboarding ladder or from a device's transport health — never from
// invented state. The component layer owns the copy and the illustration; this
// module only classifies.

export type Tone = "ready" | "attention" | "blocked";

export type SituationId =
  | "ready"
  | "pair"
  | "wirelessOff"
  | "phoneSetup"
  | "cable"
  | "tools"
  | "replug"
  | "reconnect"
  | "offline";

export type ArtKey = SituationId;

export interface Situation {
  id: SituationId;
  tone: Tone;
  art: ArtKey;
  rungs: OnboardingRung[];
}

const TONES: Record<SituationId, Tone> = {
  ready: "ready",
  pair: "attention",
  wirelessOff: "attention",
  phoneSetup: "attention",
  cable: "blocked",
  tools: "blocked",
  replug: "attention",
  reconnect: "attention",
  offline: "attention",
};

export function toneOf(id: SituationId): Tone {
  return TONES[id];
}

function make(id: SituationId, rungs: OnboardingRung[] = []): Situation {
  return { id, tone: TONES[id], art: id, rungs };
}

// The Android onboarding ladder reports one rung per prerequisite. The first
// unmet prerequisite decides the headline; the rest stay available behind the
// technical disclosure. `android-sdk` is scenario-owned, so it outranks the
// phone-side rungs.
const ANDROID_RUNGS = ["android-sdk", "usb-bus", "usb-debugging", "wireless-adb"];

export function situationFromReport(report: OnboardingReport | undefined): Situation | null {
  const rungs = report?.rungs ?? [];
  // Only the Android ladder maps onto these situations; an iOS or TV report is
  // left to the existing checks list.
  if (!rungs.some((rung) => ANDROID_RUNGS.includes(rung.id))) return null;
  const rung = (id: string) => rungs.find((item) => item.id === id);
  const available = (id: string) => rung(id)?.status === "available";
  // A missing platform-tools rung is not the same as a failed one; only an
  // explicit unmet sdk rung outranks the phone-side guidance.
  if (rung("android-sdk") && !available("android-sdk")) return make("tools", rungs);
  if (available("wireless-adb")) return make("ready", rungs);
  // A phone advertising wireless debugging over mDNS is reachable in principle
  // but not yet paired with this host, so guide to pairing before the cable.
  if (rung("wireless-adb")?.advertised) return make("pair", rungs);
  if (available("usb-debugging")) return make("wirelessOff", rungs);
  if (available("usb-bus")) return make("phoneSetup", rungs);
  return make("cable", rungs);
}

// A wireless transport that uses classic TCP ADB (port 5555) is the legacy
// mode Android 10 and older use. It is turned off by every phone restart, so a
// phone that drops off wireless is almost always waiting for the cable again.
export function isLegacyWireless(transport: DeviceTransport): boolean {
  if (transport.name !== "wireless") return false;
  const endpoints = [transport.endpoint, ...(transport.endpoints ?? [])].filter(Boolean) as string[];
  return endpoints.some((endpoint) => endpoint.endsWith(":5555"));
}

// The device view only knows transport health. When the phone is unreachable
// and it previously used legacy wireless, the truthful next step is the cable,
// not a vague "offline". A phone still reachable over USB but whose legacy
// wireless link dropped is a softer "turn wireless back on".
export function situationFromDevice(surface: { availability: string; device?: Device }): Situation | null {
  const device = surface.device;
  if (!device) return null;
  const transports = device.transports ?? [];
  const legacyWireless = transports.some(isLegacyWireless);
  if (surface.availability !== "ready") {
    if (legacyWireless) return make("replug");
    // A phone we cannot reach gets actionable steps; other device kinds keep
    // the short offline note.
    if (hasTransportKind(device, "adb")) return make("reconnect");
    return make("offline");
  }
  const wirelessDropped =
    legacyWireless && transports.some((transport) => transport.name === "wireless" && transport.health !== "available");
  return make(wirelessDropped ? "wirelessOff" : "ready");
}
