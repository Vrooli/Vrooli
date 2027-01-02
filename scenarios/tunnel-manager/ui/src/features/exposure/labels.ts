import { strings } from "../../consts/strings";
import type { StatusTone as BadgeTone } from "@vrooli/react-component-library/StatusBadge/1";
export function tierTone(tier: string): BadgeTone {
  if (tier === "core") return "info";
  if (tier === "leased") return "success";
  return "neutral";
}

type TierKey = (typeof strings.exposure.tier)[keyof typeof strings.exposure.tier];

export function tierLabel(tier: string): TierKey {
  if (tier === "core") return strings.exposure.tier.core;
  if (tier === "leased") return strings.exposure.tier.leased;
  return strings.exposure.tier.unknown;
}

export function routeKey(value: string): string {
  return value.trim().toLowerCase();
}

export function hostnameFor(url: string): string {
  try {
    return new URL(url).hostname;
  } catch {
    return "—";
  }
}
