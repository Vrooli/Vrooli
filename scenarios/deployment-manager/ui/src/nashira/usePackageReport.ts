import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";

export type Shop = "win" | "mac";
export interface Report {
  schema: string;
  app: string;
  shop: Shop;
  version: string;
  status: "local_only" | "gatekeeper_refused";
  file: string;
  architecture: string;
  bytes: number;
  sha256: string;
  identity: string;
  checks: string[];
  created_at: string;
}
export function usePackageReport(
  app: string,
  shop: Shop,
  version?: string,
  enabled = true,
) {
  const path = (v?: string) =>
    "shops/" +
    shop +
    "/packages?" +
    new URLSearchParams({ app, ...(v ? { version: v } : {}) }).toString();
  const packageKey = ["shops", app, shop, "package"];
  const query = useQuery({
    queryKey: [...packageKey, version ?? ""],
    queryFn: () => request<Report | { status: "unverified" }>(path(version)),
    enabled,
    retry: false,
  });
  return { query, packageKey, path };
}
