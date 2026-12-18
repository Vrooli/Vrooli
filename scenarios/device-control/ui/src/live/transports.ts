import type { Surface, TransportGroup } from "../api/surfaces";

function active(surface: Surface, group: TransportGroup, selected?: string) {
  const admitted = surface.transports?.[group] ?? [];
  return (
    surface.device?.transports?.filter(
      ({ name }) => admitted.includes(name) && (!selected || selected === name),
    ) ?? []
  );
}

// A receiver can support volume changes without advertising any playback
// commands. The owner routes an unpinned operation among matching transports.
export function mediaOperations(surface: Surface, selected?: string) {
  if (!surface.capabilities.includes("media")) return new Set<string>();
  return new Set(active(surface, "media", selected).flatMap((profile) => profile.operations ?? []));
}

export function propertyWritable(surface: Surface, name: string, selected?: string, domain?: string) {
  if (!surface.capabilities.includes("property")) return false;
  return active(surface, "property", selected).some((profile) =>
    profile.properties?.some(
      (field) =>
        field.name === name &&
        field.writable &&
        (!domain || !field.state_domain || domain === field.state_domain),
    ),
  );
}

// Android TV Remote understands navigation and text but fewer named keys
// than Android Debug Bridge. Do not offer keys the chosen route rejects.
export function acceptsAndroidKey(surface: Surface, key: string, selected?: string) {
  if (!["Tab", "PageUp", "PageDown", "End", "Delete"].includes(key)) return true;
  const routes = active(surface, "input", selected);
  if (routes.length) return routes.every((profile) => profile.strategy_id !== "android-tv-remote");
  return surface.device?.strategy_id !== "android-tv-remote";
}
