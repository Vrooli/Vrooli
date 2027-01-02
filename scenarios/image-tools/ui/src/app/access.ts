import { useEffect } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { makeApiError } from "../api/client";
import { jsonRequest } from "../photos/data";

export interface Access {
  mode: string;
  guest: boolean;
}

// Bound only the small read. Uploads, inference and durable jobs have their own budgets.
export async function readAccess(signal: AbortSignal): Promise<Access> {
  signal.throwIfAborted();
  const controller = new AbortController();
  const cancel = () => controller.abort();
  signal.addEventListener("abort", cancel, { once: true });
  const timer = setTimeout(() => controller.abort(makeApiError("timeout", "No reply", 408)), 12_000);
  try {
    const value = await jsonRequest<Access | null>("/access", "GET", undefined, controller.signal);
    if (typeof value?.guest !== "boolean") throw makeApiError("invalid_response", "Incomplete reply", 200);
    return value;
  } catch (error) {
    // Reading the response body can throw AbortError even for a timeout.
    controller.signal.throwIfAborted();
    throw error;
  } finally {
    clearTimeout(timer);
    signal.removeEventListener("abort", cancel);
  }
}

const key = ["access"];
export function useAccess() {
  const client = useQueryClient();
  useEffect(() => {
    const channel = typeof BroadcastChannel === "function" ? new BroadcastChannel("tarazed-view") : null;
    if (channel)
      channel.onmessage = () => {
        client.clear();
        window.location.replace(".");
      };
    return () => channel?.close();
  }, [client]);
  return useQuery({
    queryKey: key,
    queryFn: async ({ signal }) => {
      const previous = client.getQueryData<Access>(key);
      const next = await readAccess(signal);
      if (!signal.aborted && previous && (next.guest !== previous.guest || next.mode !== previous.mode)) {
        client.removeQueries({ predicate: query => query.queryKey[0] !== "access" });
        client.getMutationCache().clear();
      }
      return next;
    },
    networkMode: "always",
    retry: false,
    refetchOnWindowFocus: "always",
    refetchInterval: 15_000,
  });
}
