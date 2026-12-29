import type { DeploymentManifest } from "../types/deployment";

// Only the app, environment and public DNS name can be supplied by the
// manager. The owner still resolves dependencies and requires server selection,
// credential review, preflight and explicit deployment approval.
export function websiteSetup(hash: string) {
  if (!hash.startsWith("#wizard?")) return;
  const query = new URLSearchParams(hash.slice(8));
  const scenario_id = query.get("scenario");
  const domain = query.get("domain")?.toLowerCase();
  const environment = query.get("environment");
  if (
    scenario_id !== "landing-page-business-suite" ||
    !domain ||
    domain.length > 253 ||
    !/^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}$/.test(domain)
  )
    return;
  if (environment !== "staging" && environment !== "production") return;
  if (environment === "staging" && !domain.startsWith("staging.")) return;
  return { scenario_id, domain, environment };
}

export function checkWebsiteManifest(
  setup: ReturnType<typeof websiteSetup>,
  manifest: DeploymentManifest,
) {
  if (
    setup &&
    (manifest?.scenario?.id !== setup.scenario_id ||
      manifest?.edge?.domain !== setup.domain ||
      manifest?.environment !== setup.environment)
  ) {
    throw new Error(
      "Use the selected website, environment and domain. Open a separate wizard to choose a different deployment.",
    );
  }
}
