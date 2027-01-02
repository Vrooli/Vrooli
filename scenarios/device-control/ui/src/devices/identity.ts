import { AppWindow, Globe, Layers, Monitor, Smartphone, Speaker, Tv } from "lucide-react";
import type { Inventory, LinkedComputer, Surface } from "../api/surfaces";
import { strings } from "../consts/strings";
import type { Preferences } from "../app/preferences";
import { hasTransportKind, transportKindOf } from "../api/topology";

const systems = new Map([["macos", "macOS"], ["linux", "Linux"], ["windows", "Windows"]]);

export function computerInfo(computer: LinkedComputer) {
  return systems.get(computer.os) ?? displayLabel(computer.os) ?? "";
}

export function computerName(computer: LinkedComputer) {
  return displayLabel(computer.name) || computerInfo(computer);
}

export const kinds = {
  browser: Globe,
  device: Smartphone,
  desktop: Monitor,
  tv: Tv,
  speaker: Speaker,
  emulator: Layers,
  other: AppWindow,
} as const;
export type Kind = keyof typeof kinds;

export function browserUnavailable(inventory: Inventory) {
  return inventory.browser_issue === "credential_store_unavailable"
    ? strings.errors.credentialStore
    : strings.connect.unavailable;
}

export function typeOf(surface: Surface): Kind {
  return Object.prototype.hasOwnProperty.call(kinds, surface.kind) ? surface.kind : "other";
}

// Keep transport addresses in diagnostics. DNS-SD often uses a receiver's
// hardware address or a generated UUID as the fallback friendly name.
export function displayLabel(value?: string) {
  const label = value?.trim();
  if (
    !label ||
    /(?:[0-9a-f]{2}[:-]){5}[0-9a-f]{2}|[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}|[0-9a-f]{12,}|(?:[0-9]{1,3}\.){3}[0-9]{1,3}|\.local\b/iu.test(
      label,
    )
  )
    return;
  return label;
}

export function nameOf(surface: Surface, prefs: Preferences) {
  const chosen = prefs.devices[surface.id]?.name;
  if (chosen) return chosen;
  if (surface.kind === "browser") {
    const name = surface.name.trim();
    if (surface.provider === "chrome") return name && name !== "Chrome" ? name : "Google Chrome";
    if (surface.provider === "browserbase") return name || "Cloud browser";
    if (surface.is_default || ["", "Default browser", "New browser", "Browser"].includes(name))
      return "Virtual browser";
    return name || "Chromium";
  }
  return (
    displayLabel(surface.name) ||
    displayLabel(surface.device?.model) ||
    transportKindNames.get(transportKindOf(surface.device) ?? "") ||
    "Device"
  );
}

const transportKindNames = new Map([
  ["tv-remote", "Android TV Remote"],
  ["cast", "Google Cast"],
  ["adb", "Android · ADB"],
  ["desktop", "Desktop"],
  ["ios-simulator", "iOS Simulator"],
  ["ios-device", "iOS · XCUITest"],
  ["home-assistant", "Home Assistant"],
]);

const transportNames = new Map([
  ["usb", "USB"],
  ["wireless", "Wi-Fi"],
  ["mdns", "mDNS"],
  ["simctl", "iOS Simulator"],
  ["cast", "Google Cast"],
]);

export function connectionName({
  transport,
  transport_kind,
}: {
  transport?: string;
  transport_kind?: string;
}) {
  if (!transport || transport === "local") return;
  if (transport === "mdns" && transport_kind && transportKindNames.has(transport_kind)) {
    return transportKindNames.get(transport_kind);
  }
  return transportNames.get(transport) ?? displayLabel(transport);
}

export function surfaceInfo(surface: Surface) {
  const { device, kind, provider } = surface;
  // AVDs use the host's ADB selector and have no physical USB connection.
  const connection =
    kind === "emulator" && hasTransportKind(device, "adb") ? "ADB" : device && connectionName(device);
  const info = [displayLabel(device?.host_node_id), displayLabel(device?.os_version), connection].filter(
    Boolean,
  );
  if (info.length) return info.join(" · ");
  if (kind === "browser") {
    if (provider === "chrome") {
      if (surface.url) {
        try {
          return new URL(surface.url).hostname;
        } catch {
          /* Keep only known labels when the page URL is malformed. */
        }
      }
      return "Chrome tab";
    }
    return provider === "browserbase" ? "Browserbase" : "Chromium";
  }
  return displayLabel(device?.model) || transportKindNames.get(transportKindOf(device) ?? "") || "";
}

// A discovered endpoint may have been merged into a single device with
// several transports. Only an exact service ID or one verified identity
// can select its Live destination. Similar names and suffixes are not IDs.
export function discoveryTarget(
  surfaces: Surface[],
  service: {
    id: string;
    identity_key?: string;
    identity_kind?: string;
    transport_kind?: string;
  },
): Surface | undefined {
  // A merged TV may show an ADB serial as its primary identity. Only
  // the Cast claim can identify its receiver. Never match by address.
  const cast =
    service.identity_kind === "cast-id" || service.transport_kind === "cast";
  if (cast && service.identity_key?.trim()) {
    const key = service.identity_key.toLowerCase();
    const matches = surfaces.filter(({ id, device }) => {
      const claims = device?.claims?.filter((claim) => claim.kind === "cast-id") ?? [];
      if (claims.length) return claims.every((claim) => claim.value.toLowerCase() === key);
      return id === service.id && (!device?.identity_key || device.identity_key.toLowerCase() === key);
    });
    return matches.length === 1 ? matches[0] : undefined;
  }
  const exact = surfaces.find(({ id }) => !!service.id && id === service.id);
  if (exact) {
    const identity = exact.device?.identity_key;
    if (identity && service.identity_key && service.identity_key !== identity) return;
    return exact;
  }
  if (!service.identity_key?.trim()) return;
  const merged = surfaces.filter(({ device }) => device?.identity_key === service.identity_key);
  return merged.length === 1 ? merged[0] : undefined;
}

export function requiresPairing(surface: Surface) {
  return (
    surface.kind === "tv" &&
    surface.availability === "offline" &&
    hasTransportKind(surface.device, "tv-remote") &&
    surface.device?.health_reason === "pairing_required"
  );
}

export function availability(surface: Surface) {
  if (requiresPairing(surface)) return strings.connect.unpaired;
  if (surface.availability !== "ready") return strings.inventory.offline;
  if (surface.driver === "agent") return strings.inventory.agent;
  if (surface.driver === "human") return strings.inventory.human;
  if (surface.driver === "releasing") return strings.inventory.releasing;
  if (surface.lock_state === "locked") return strings.inventory.locked;
  if (surface.screen_state === "off") return strings.inventory.asleep;
  if (!surface.capabilities.includes("frame") && !surface.capabilities.includes("frame-stream"))
    return strings.inventory.remote;
  if (!surface.capabilities.includes("input")) return strings.inventory.watching;
  return strings.inventory.ready;
}
