import { buildApiUrl } from "@vrooli/api-base";
import { scenarioApiBase } from "../api/transport";

export type Owner =
  | "compute-manager"
  | "scenario-to-cloud"
  | "scenario-to-desktop"
  | "tunnel-manager";
export async function discoverOwner(owner: Owner) {
  const response = await fetch(
    buildApiUrl("/embedded/" + owner + "/external-url", {
      baseUrl: scenarioApiBase,
    }),
    { cache: "no-store", signal: AbortSignal.timeout(10000) },
  );
  if (!response.ok) throw new Error("Owner unavailable");
  const result: unknown = await response.json();
  if (
    !result ||
    typeof result !== "object" ||
    !("scenario" in result) ||
    result.scenario !== owner ||
    !("url" in result) ||
    typeof result.url !== "string"
  )
    throw new Error("Unexpected destination");
  const url = new URL(result.url, window.location.origin);
  if (
    !["https:", "http:"].includes(url.protocol) ||
    url.username ||
    url.password
  )
    throw new Error("Invalid destination");
  url.search = "";
  url.hash = "";
  return url.href.replace(/\/$/, "");
}
