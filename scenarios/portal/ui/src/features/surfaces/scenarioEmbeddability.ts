import type { SurfaceDescriptor } from "../../api/surfaces";

const scenarioName = /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/;

export function canEmbedScenario(surface: SurfaceDescriptor): boolean {
  const owner = surface.ref?.ownerScenario.trim() ?? "";
  return surface.protocolVersions.includes("vrooli.scenario.embed.v1") && scenarioName.test(owner);
}
