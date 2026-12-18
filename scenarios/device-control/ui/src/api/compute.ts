import { useQuery } from "@tanstack/react-query";

import { useOperatorGeneration } from "../app/operator";
import { request } from "./client";
import type { Inventory } from "./surfaces";

export interface Offer {
  provider: string;
  name: string;
  size: string;
  label: string;
  regions: string[];
  cpus: number;
  memory_gb: number;
  slots: number;
  seconds: number;
  lease_seconds: number;
  review_path: string;
}

export interface Estimate {
  currency: string;
  monthly_minor: number;
  tax: "pre-tax" | "tax-inclusive";
  observed: string;
}

export interface Rental {
  id: string;
  provider: string;
  region?: string;
  size?: string;
  state: string;
  cleanup?: string;
  estimate?: Estimate;
}

interface Compute {
  manager_url?: string;
  online: boolean;
  offers: Offer[];
  can_quote?: boolean;
  rentals?: Rental[];
}

interface Price {
  estimate?: Estimate;
  expires?: string;
  cap_minor?: number;
  within_cap: boolean;
  ready: boolean;
}

const path = "/api/v1/surfaces/compute";

export function useCompute(manage = false) {
  const generation = useOperatorGeneration();
  return useQuery({
    queryKey: ["compute", generation, manage],
    queryFn: ({ signal }) => request<Compute>(manage ? path + "?manage=1" : path, { signal }),
    staleTime: manage ? 0 : 30_000,
    gcTime: manage ? 0 : 60_000,
    retry: false,
  });
}

export function checkPrice({ provider, size }: Offer, region: string, signal: AbortSignal) {
  const params = new URLSearchParams({ provider, size, region });
  return request<Price>(path + "/price?" + params.toString(), { signal });
}

// Match the hosted browser launcher's prerequisites. A saved project alone
// cannot start a session until this installation has a current approval.
export function hostedLimit(inventory?: Inventory) {
  const view = inventory?.browserbase;
  if (
    inventory?.browser_available !== false &&
    inventory?.browser_providers?.includes("browserbase") &&
    view?.ready &&
    !view.paused &&
    view.approval_id &&
    view.max_seconds &&
    view.max_seconds >= 60 &&
    view.max_seconds <= 3600
  )
    return view.max_seconds;
}
