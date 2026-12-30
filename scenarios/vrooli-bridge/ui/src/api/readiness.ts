import { buildApiUrl } from "@vrooli/api-base";

import { authedFetch, decodeApiError, REST_API_BASE } from "./client";

export interface BridgeReadiness {
  status: "ready" | "not_ready" | "candidate_blocked";
  endpoint: string;
  port: number;
  endpoint_source: "configured" | "tunnel" | "derived";
  install_base_url?: string;
  reachability_mode: "lan" | "tunnel" | "manual";
  local_api: boolean;
  last_candidate?: { host: string; endpoint: string; mode: string; state: string; category?: string; source_ip?: string };
  pending_join?: { host: string; endpoint: string; mode: string; state: string; category?: string; source_ip?: string };
  firewall?: {
    available: boolean;
    inspectable: boolean;
    active: boolean;
    rule_found: boolean;
    managed?: boolean;
    privileged: boolean;
    broker_available: boolean;
    broker_status?: string;
    candidate_ip?: string;
  };
  profiles?: BridgeSetupProfile[];
}

export interface BridgeSetupProfile {
  name: string;
  description?: string;
  aliases?: string[];
  environment?: string;
  resources?: string;
  scenarios?: string;
  onboarding?: string;
  bootstrap_tools?: string[];
  skip_generated_packages?: boolean;
  skip_scenario_clis?: boolean;
  skip_resource_artifacts?: boolean;
}

export interface BridgeJoinCommandsRequest {
  os?: string;
  name?: string;
  profile?: string;
  endpoint?: string;
  installBase?: string;
  pairingCode?: string;
}

export interface BridgeJoinCommandsResponse {
  version: string;
  os?: string;
  profile: string;
  control_plane_url: string;
  install_base_url: string;
  commands: { unix: string; windows: string };
}

export interface BridgeFirewallActionResult {
  status: string;
  code?: string;
  changed?: boolean;
  action?: string;
  subject?: { scenario?: string; candidate_ip?: string; port?: number };
  evidence?: { available: boolean; active: boolean; rule_found: boolean; managed: boolean };
}

export async function fetchBridgeReadiness(): Promise<BridgeReadiness> {
  const response = await authedFetch(buildApiUrl("/readiness", { baseUrl: REST_API_BASE }), { cache: "no-store" });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<BridgeReadiness>;
}

/**
 * Ask the control plane to render the canonical node-join commands. The API
 * owns the setup-profile registry and shell escaping, so the UI never
 * re-implements command construction.
 */
export async function fetchBridgeJoinCommands(input: BridgeJoinCommandsRequest): Promise<BridgeJoinCommandsResponse> {
  const response = await authedFetch(buildApiUrl("/readiness/join-command", { baseUrl: REST_API_BASE }), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({
      os: input.os ?? "",
      name: input.name ?? "",
      profile: input.profile ?? "",
      endpoint: input.endpoint ?? "",
      install_base: input.installBase ?? "",
      pairing_code: input.pairingCode ?? "",
    }),
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<BridgeJoinCommandsResponse>;
}

export type BridgeFirewallAction = "preview" | "inspect" | "verify" | "allow" | "revoke";
export type BridgeFirewallCandidateOrigin = "machine";

export async function performBridgeFirewallAction(
  action: BridgeFirewallAction,
  candidateIP: string,
  confirm = false,
  candidateOrigin?: BridgeFirewallCandidateOrigin,
): Promise<BridgeFirewallActionResult> {
  const payload: Record<string, unknown> = { action, candidate_ip: candidateIP, confirm };
  if (candidateOrigin) payload.candidate_origin = candidateOrigin;
  const response = await authedFetch(buildApiUrl("/readiness/firewall", { baseUrl: REST_API_BASE }), {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
  if (!response.ok) throw await decodeApiError(response);
  return response.json() as Promise<BridgeFirewallActionResult>;
}
