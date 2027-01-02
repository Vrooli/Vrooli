import { useQuery } from "@tanstack/react-query";
import { type channels, questions, type Observations } from "./deviceTargets";
import { request } from "./shops";

export const devicePath = "shopper/device-checks";
export type Scope = { app: string; profile: string; shop: string };
export type Report = Observations & {
  name: string;
  system: string;
  previous_version?: string;
  reported_at: string;
};
export type DeviceCheck = Scope & {
  id: string;
  version: string;
  digest: string;
  channel: keyof typeof channels;
  created_at: string;
  can_report: boolean;
  recheck_of?: string;
  report?: Report;
};

export function useChecks(scope: Scope, id?: string) {
  const search = new URLSearchParams(scope);
  if (id) search.set("id", id);
  return useQuery({
    queryKey: [devicePath, scope, id ?? ""],
    queryFn: () => request<DeviceCheck[]>(devicePath + "?" + search.toString()),
    retry: false,
  });
}
export function checkLink(check: DeviceCheck) {
  const url = new URL(location.href);
  url.hash = "";
  url.search = new URLSearchParams({
    page: "device-check",
    app: check.app,
    shop: check.shop,
    profile: check.profile,
    check: check.id,
  }).toString();
  return url.href;
}

export function failedSteps(check: DeviceCheck) {
  return questions(check.shop).filter(
    ([key]) => key !== "clean_start" && check.report?.[key] === "failed",
  );
}
