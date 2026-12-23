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

// The transport declares its accepted key vocabulary in the input capability
// (key_support). Offer a key only when every admitted input route can accept it;
// do not infer capability from a strategy id.
export function acceptsAndroidKey(surface: Surface, key: string, selected?: string) {
  const routes = active(surface, "input", selected);
  if (!routes.length) return true;
  return routes.every((profile) => {
    const capability = profile.capabilities?.input;
    if (!capability) return true;
    if (capability.input_steps && !capability.input_steps.includes("key")) return false;
    const support = capability.key_support;
    if (!support) return true;
    if (support.mode === "any") return true;
    if (support.mode !== "exact") return false;
    const normalized = key.trim().toUpperCase().replace(/^KEYCODE_/, "");
    if (!normalized) return false;
    if ((support.keys ?? []).some((accepted) => accepted.trim().toUpperCase().replace(/^KEYCODE_/, "") === normalized)) return true;
    return Boolean(support.allows_numeric && /^\d+$/.test(normalized));
  });
}
