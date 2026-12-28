import type { DeploymentProfile } from "../api/profiles";

export const destinations = {
  cloud: { name: "Cloud", detail: "Run a site or service on a server." },
  desktop: {
    name: "Desktop",
    detail: "Build an installer and test the download.",
  },
  plugin: { name: "Agent plugin", detail: "Package tools for an assistant." },
} as const;
export type Destination = keyof typeof destinations;
export type Preset = Destination | "web-console/staging";

export function destination(
  profile: DeploymentProfile,
): Destination | undefined {
  const target = profile.settings?.delivery_target;
  if (target === "plugin" || target === "desktop" || target === "cloud")
    return target;
  // Before delivery_target existed, both local installers and assistant
  // tools used tier 2. Keep a saved registry profile accessible. A mixed
  // profile still supports more than one setup.
  const shops = profile.settings?.shops;
  if (shops && typeof shops === "object" && "dir" in shops && shops.dir) {
    return Object.keys(shops).length === 1 ? "plugin" : undefined;
  }
  if (profile.id === "web-console/staging") return "cloud";
  if (profile.tiers.length === 1 && profile.tiers[0] === 4) return "cloud";
  if (profile.tiers.length === 1 && profile.tiers[0] === 2) return "desktop";
}
