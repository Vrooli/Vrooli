import { describe, expect, it } from "vitest";
import type { Surface } from "../api/surfaces";
import { strings } from "../consts/strings";
import type { Preferences } from "../app/preferences";
import {
  displayLabel,
  nameOf,
  typeOf,
  availability,
  connectionName,
  discoveryTarget,
  requiresPairing,
  surfaceInfo,
} from "./identity";

function tv(id: string, identity?: string): Surface {
  return {
    id,
    name: "Room TV",
    kind: "tv",
    availability: "offline",
    driver: "idle",
    capabilities: [],
    device: {
      id,
      name: "Room TV",
      kind: "physical",
      strategy_id: "android-tv-remote",
      transport_kind: "tv-remote",
      status: "unavailable",
      health_reason: "pairing_required",
      identity_key: identity,
    },
  };
}

describe("TV connection identity", () => {
  it("never opens devices by a shared suffix or a conflicting hardware identity", () => {
    const right = tv("android-tv:screen", "one");
    const wrong = tv("wifi:android-tv:screen", "two");
    expect(discoveryTarget([wrong, right], { id: "screen" })).toBeUndefined();
    expect(discoveryTarget([wrong, right], { id: right.id })).toBe(right);
    expect(discoveryTarget([wrong, right], { id: right.id, identity_key: "two" })).toBeUndefined();
  });

  it("accepts a merged service only when exactly one identity agrees", () => {
    const right = tv("android-tv:screen", "one");
    const cast = { id: "google-cast:123", identity_key: "one" };
    expect(discoveryTarget([right], cast)).toBe(right);
    expect(discoveryTarget([tv("other", "one"), right], cast)).toBeUndefined();
    expect(discoveryTarget([tv("other", " ")], { id: "candidate", identity_key: " " })).toBeUndefined();
  });

  it("uses a receiver claim on a composed TV and rejects ambiguous Cast claims", () => {
    const target = tv("android-tv:one", "tv-one");
    const service = {
      id: "google-cast:sound",
      transport_kind: "cast",
      identity_kind: "cast-id",
      identity_key: "sound",
    };
    const claim = { kind: "cast-id", value: "sound", strategy_id: "google-cast", evidence: "observed" };
    target.device!.claims = [claim];
    expect(discoveryTarget([target], service)).toBe(target);
    expect(discoveryTarget([target, tv(service.id, "sound")], service)).toBeUndefined();
    target.device!.claims.push({ ...claim, value: "other" });
    expect(discoveryTarget([target], service)).toBeUndefined();
  });

  it("offers direct pairing only for the unavailable Android TV remote", () => {
    const target = tv("android-tv:one");
    expect(availability(target)).toBe(strings.connect.unpaired);
    expect(requiresPairing({ ...target, availability: "ready" })).toBe(false);
    expect(requiresPairing({ ...target, kind: "desktop" })).toBe(false);
    if (!target.device) throw new Error("Missing fixture");
    target.device.transport_kind = "cast";
    expect(availability(target)).toBe(strings.inventory.offline);
    expect(requiresPairing(target)).toBe(false);
    target.device.transport_kind = "tv-remote";
    target.device.health_reason = "connection_failed";
    expect(requiresPairing(target)).toBe(false);
  });
});

describe("connection names", () => {
  it.each([
    ["tv-remote", "mdns", "Android TV Remote"],
    ["ios-simulator", "simctl", "iOS Simulator"],
    ["cast", "cast", "Google Cast"],
    ["other", "mdns", "mDNS"],
    ["adb", "usb", "USB"],
    ["desktop", "local", undefined],
  ])("identifies %s over %s", (transport_kind, transport, label) => {
    expect(connectionName({ transport_kind, transport })).toBe(label);
  });

  it.each([
    "02:35:40:ee:FF:AF",
    "TV-12345678-abcd-1234-5678-aabbccddeeff",
    "Cast-00112233445566778899aabbccddeeff",
    "Bedroom.local:6434",
    "192.0.2.6:9001",
  ])("keeps transport identifiers out of card text for %s", (value) => {
    expect(displayLabel(value)).toBeUndefined();
    const device = tv("fixture").device!;
    expect(
      surfaceInfo({
        ...tv("fixture"),
        device: { ...device, model: value, transport: value, host_node_id: value },
      }),
    ).toBe("Android TV Remote");
    expect(typeOf({ ...tv("fixture"), kind: "speaker" })).toBe("speaker");
  });

  it("gives browser targets distinct titles instead of raw provider defaults", () => {
    const prefs = { devices: {} } as Preferences;
    const browser = (overrides: Partial<Surface>) =>
      ({ ...tv("browser"), kind: "browser", name: "", provider: "managed", ...overrides }) as Surface;
    expect(nameOf(browser({ name: "Default browser", is_default: true }), prefs)).toBe("Virtual browser");
    expect(nameOf(browser({ name: "New browser" }), prefs)).toBe("Virtual browser");
    expect(nameOf(browser({ name: "Research" }), prefs)).toBe("Research");
    expect(nameOf(browser({ provider: "chrome", name: "Google Chrome", url: "https://x.com/home?secret=1" }), prefs)).toBe("Google Chrome");
    expect(surfaceInfo(browser({ provider: "chrome", name: "Google Chrome", url: "https://x.com/home?secret=1" }))).toBe("x.com");
    expect(nameOf(browser({ provider: "browserbase", name: "", is_default: true }), prefs)).toBe("Cloud browser");
  });

  it("shows ADB for a host emulator, independent of the underlying USB selector", () => {
    const target = tv("avd");
    if (!target.device) throw new Error("Missing fixture");
    const device = {
      ...target.device,
      strategy_id: "android-adb",
      transport_kind: "adb",
      transport: "usb",
      os_version: "Android 15",
    };
    expect(surfaceInfo({ ...target, kind: "emulator", device })).toBe("Android 15 · ADB");
    expect(surfaceInfo({ ...target, kind: "device", device })).toBe("Android 15 · USB");
  });
});
