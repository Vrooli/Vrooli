import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";

export function appIcon(id: string) {
  return buildApiUrl(
    "/api/v1/apps/" + encodeURIComponent(id) + "/icon?fallback=initials",
    {
      baseUrl: scenarioApiBase,
    },
  );
}
