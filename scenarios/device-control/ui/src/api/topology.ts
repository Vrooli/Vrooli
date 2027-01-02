import type { Device } from "./deviceControl";

// Transport kind is declared by the adapter profile and carried by the API on
// the device and its transport rows. UI behavior reads that declaration instead
// of switching on a concrete strategy identifier.
export function hasTransportKind(device: Device | undefined, kind: string): boolean {
  if (!device) return false;
  if (device.transport_kind === kind) return true;
  return !!device.transports?.some((transport) => transport.transport_kind === kind);
}

export function transportKindOf(device: Device | undefined): string | undefined {
  if (!device) return undefined;
  if (device.transport_kind) return device.transport_kind;
  const kinds = (device.transports ?? []).map((transport) => transport.transport_kind).filter(Boolean);
  return kinds[0];
}

export function hasDeclaredCapability(device: Device | undefined, name: string): boolean {
  if (!device) return false;
  if (device.capabilities?.some((capability) => capability.name === name && capability.status === "available")) {
    return true;
  }
  return !!device.transports?.some(
    (transport) => transport.capabilities?.[name]?.status === "available",
  );
}
