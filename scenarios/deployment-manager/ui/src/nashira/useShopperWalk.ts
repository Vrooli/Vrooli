import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { request, type Shop } from "./shops";

export interface Step {
  id: string;
  observed_state?: string;
  expected_state?: string;
  started_at?: string;
  completed_at?: string;
  decision?: {
    verdict: string;
    reason?: string;
    person?: string;
    money?: string;
    judge?: string;
    offer?: {
      currency: string;
      amount_minor: number;
      interval: string;
      trial_days: number;
      audience: string;
    };
  };
  evidence?: {
    id: string;
    uri?: string;
    checksum?: string;
    redacted?: boolean;
  }[];
}

interface Repair {
  step: string;
  attempt: number;
  task_id?: string;
  exhausted?: boolean;
}

interface Result {
  repair?: Repair;
  repair_error?: boolean;
  pictures?: { capture_id: string; png: string }[];
  picture_error?: boolean;
  disposition: string;
  reason?: string;
  walk?: {
    id?: string;
    device?: string;
    system_version?: string;
    download_sha256?: string;
    destroyed?: boolean;
    reason?: string;
    destinations?: string[];
    destinations_incomplete?: boolean;
  };
  steps?: Step[];
}

type Visit = {
  app: string;
  shop: Pick<Shop, "id" | "state" | "version" | "digest" | "platform">;
};

export function useShopperWalk({ app, shop }: Visit) {
  const params = new URLSearchParams({
    app,
    shop: shop.id,
    platform: shop.platform ?? "linux",
    version: shop.version ?? "",
    digest: shop.digest ?? "",
    include: "pictures",
  });
  // A tool is checked in an assistant. Its listing cannot carry checkout
  // evidence from a Linux application at the same version.
  const assistant = shop.id === "dir" || shop.platform === "tool";
  const enabled = !assistant && Boolean(app && shop.version && shop.digest);
  const client = useQueryClient();
  const queryKey = ["shops", app, "walk", params.toString()];
  const query = useQuery({
    queryKey,
    queryFn: () => request<Result>("shopper/walk?" + params.toString()),
    enabled,
    retry: false,
  });

  const result = !enabled || query.isError ? undefined : query.data;

  const prepare = useMutation({
    retry: false,
    mutationFn: async (walkId: string) => {
      const repair = await request<Repair>("shopper/repair", {
        walk_id: walkId,
      });
      if (!repair.task_id && !repair.exhausted)
        throw new Error("Missing repair task");
      return repair;
    },
    onSuccess(repair, walkId) {
      client.setQueryData<Result>(queryKey, (current) =>
        current?.walk?.id === walkId ? { ...current, repair } : current,
      );
    },
  });

  const opened = result?.steps?.find((step) => step.id === "opens");
  const pictures =
    opened?.decision?.verdict === "got_through"
      ? (result?.pictures?.filter(
          (frame) =>
            frame.png.startsWith("data:image/png;base64,") &&
            opened.evidence?.some(
              (ref) =>
                ref.redacted && ref.checksum && ref.id === frame.capture_id,
            ),
        ) ?? [])
      : [];
  const reason = !enabled
    ? "A verified build is needed before a shopper can visit."
    : query.isError
      ? "Couldn’t read the latest walk."
      : query.isPending
        ? "Looking for a walk on this version…"
        : result?.reason || result?.walk?.reason;
  const stopped = result?.steps?.find(
    (step) => step.decision?.verdict === "turned_back",
  );
  const [selected, select] = useState<{ key: string; step: string }>();
  const key = params.toString();
  const inspect = (step: string) => select({ key, step });
  const dismiss = () => select(undefined);
  return {
    app,
    shop,
    assistant,
    enabled,
    query,
    result,
    reason,
    stopped,
    prepare,
    pictures,
    inspect,
    dismiss,
    selected: selected?.key === key ? selected.step : undefined,
  };
}
