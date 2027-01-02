import { useMutation, useQueryClient } from "@tanstack/react-query";
import { request, type Shop, type Receipt } from "./shops";
import type { DeploymentProfile } from "../api/profiles";

export const labels: Record<string, string> = {
  check: "Check requirements",
  status: "Check status",
  observe: "Check the public copy",
  submit: "send for review",
  halt: "pause updates",
  open: "open",
  withdraw: "close",
  restore: "restore",
  pack: "prepare files",
  put: "upload privately",
  report: "Get report",
};

export function useShopAction(shop: Shop, profile: DeploymentProfile) {
  const queryClient = useQueryClient();
  return useMutation({
    mutationFn: (verb: string) =>
      request<Receipt>("shops/" + encodeURIComponent(shop.id) + "/" + verb, {
        key: crypto.randomUUID(),
        app: profile.scenario,
        platform: shop.platform ?? "linux",
        profile: profile.id,
        version: shop.version,
        digest: shop.digest,
        approval_id: ["halt", "withdraw", "restore"].includes(verb)
          ? shop.release_id || shop.approval_id
          : shop.approval_id,
        note:
          (labels[verb] ?? verb) +
          " " +
          profile.scenario +
          " " +
          (shop.version ?? "") +
          " on " +
          shop.name,
      }),
    retry: false,
    onSettled: () =>
      queryClient.invalidateQueries({ queryKey: ["shops", profile.scenario] }),
  });
}
export type ShopAction = ReturnType<typeof useShopAction>;
