import { EmbeddedScenarioFrame } from "../companion/EmbeddedScenarioFrame";
import type { SurfaceDescriptor } from "../../api/surfaces";
import { canEmbedScenario } from "./scenarioEmbeddability";

export function ScenarioWidget({ surface, compact = false }: { surface: SurfaceDescriptor; compact?: boolean }) {
  const owner = surface.ref?.ownerScenario.trim() ?? "";
  if (!canEmbedScenario(surface)) return null;
  return (
    <section aria-label={surface.displayLabel} className="space-y-2">
      <EmbeddedScenarioFrame
        src={`/embedded/${owner}/`}
        title={surface.displayLabel}
        className={`w-full rounded border border-app-border ${compact ? "min-h-72" : "min-h-96"}`}
      />
      <p className="text-xs text-app-muted-foreground">{owner}/{surface.ref?.surfaceId}</p>
    </section>
  );
}
