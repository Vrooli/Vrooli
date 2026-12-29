import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";
import { listCloudDeployments, type CloudDeploymentOption } from "../lib/api";

export const landingApp = "landing-page-business-suite";
const preference = "deployment-manager:website";

type Health = {
  http: number;
  ready: boolean;
  build?: string;
  dependencies?: Record<string, boolean>;
};
export type WebsiteStatus = {
  domain: string;
  live: boolean;
  mode: "Waitlist" | "Waitlist off" | "Testing" | "Live catalog" | "Unknown";
  catalog?: string;
  plans?: number;
  downloads?: number;
  sign_in?: number;
  checked_at: string;
  homepage: number;
  local_build?: string;
  ui: Health;
  api: Health;
  build?: string;
};

// This browser remembers which site to display. Deployment authority and
// server selection always come from the owner inventory and release review.
export function preferredSite() {
  try {
    return localStorage.getItem(preference) || "vrooli.com";
  } catch {
    return "vrooli.com";
  }
}
export function rememberSite(domain: string) {
  try {
    localStorage.setItem(preference, domain);
  } catch {
    /* The current view still works without persistence. */
  }
}

export function inspectSite(domain: string) {
  return request<WebsiteStatus>("website?domain=" + encodeURIComponent(domain));
}
export function useWebsite(domain = preferredSite()) {
  return useQuery({
    queryKey: ["website", domain],
    queryFn: () => inspectSite(domain),
    staleTime: 30000,
    retry: false,
  });
}
export function useWebsiteInventory() {
  return useQuery({
    queryKey: ["cloud-deployments", landingApp],
    queryFn: () => listCloudDeployments(landingApp),
    retry: false,
    refetchOnWindowFocus: "always",
  });
}

export function matchingServers(
  rows: CloudDeploymentOption[],
  domain: string,
  environment: string,
) {
  return rows.filter(
    (row) =>
      row.scenario_id === landingApp &&
      !!row.deployment_id &&
      !!row.target_id &&
      !row.retired_by_operation_id &&
      row.environment?.toLowerCase() === environment &&
      row.domain?.toLowerCase() === domain,
  );
}

export function useWebsiteConnection(domain: string) {
  const inventory = useWebsiteInventory();

  const rows = Array.isArray(inventory.data?.deployments)
    ? inventory.data.deployments
    : [];
  const failed =
    inventory.isError ||
    !!(
      inventory.data &&
      (inventory.data.scenario_id !== landingApp ||
        !Array.isArray(inventory.data.deployments) ||
        rows.some(
          (row) =>
            !row.deployment_id ||
            !row.target_id ||
            !row.environment ||
            row.scenario_id !== landingApp,
        ) ||
        new Set(rows.map((r) => r.deployment_id)).size !== rows.length)
    );
  const production = matchingServers(rows, domain, "production");
  const preview = matchingServers(rows, "staging." + domain, "staging");
  const connected = !failed && production.length > 0;
  return { inventory, failed, production, preview, connected };
}
