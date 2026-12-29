import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useRef } from "react";
import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/client";

export interface Corpus {
  id: string;
  name: string;
  description: string;
  art: number;
  kind: string;
  revision: number;
  updatedAt: string;
  archived: boolean;
  train: number;
  holdout: number;
  exclude: number;
  total: number;
  manifest?: string;
  authorId: string;
  sourceKind: string;
  jobs?: string[];
}
export const uses = {
  train: strings.studioTraining.train2,
  holdout: strings.studioTraining.holdOut,
  exclude: strings.studioTraining.excludeOne,
} as const;
export interface Sample {
  id: string;
  revision: number;
  sourceKind: string;
  authorId: string;
  sourceId: string;
  title: string;
  text: string;
  threadId?: string;
  use: keyof typeof uses;
  rights: "own" | "permission" | "unknown";
  evidence: string;
  withdrawn: boolean;
  archived: boolean;
  localInference: boolean;
}
export type Page<T> = { items: T[]; total: number; revision: number };
export const url = (c: Corpus, view = "samples") =>
  "/training/" + encodeURIComponent(c.id) + "/" + view;
export const path = (c: Corpus) => "corpora/" + encodeURIComponent(c.id);
export const endpoint = (route: string) =>
  buildApiUrl("/api/v1/models/" + route, { baseUrl: API_BASE });
export class ModelError extends Error {
  constructor(
    readonly status: number,
    message: string,
  ) {
    super(message);
  }
}
export async function call<T>(
  route: string,
  init: RequestInit = {},
): Promise<T> {
  const response = await fetch(endpoint(route), { cache: "no-store", ...init });
  const data = (await response.json()) as T & {
    error?: string;
    message?: string;
  };
  if (!response.ok) {
    if ([409, 412].includes(response.status) && route.startsWith("corpora/"))
      throw new Error(
        i18n.t(strings.studioTraining.conflictMessage) +
          (data.error || i18n.t(strings.studioTraining.changedSet)) +
          i18n.t(strings.studioTraining.reopenSet),
      );
    throw new ModelError(
      response.status,
      data.error ||
        data.message ||
        i18n.t(strings.studioTraining.failedRequest) +
          String(response.status) +
          ").",
    );
  }
  return data;
}
export function useData<T>(route: string, interval?: number) {
  return useQuery({
    queryKey: ["training", route],
    queryFn: ({ signal }) => call<T>(route, { signal }),
    enabled: !!route,
    retry: false,
    refetchInterval: interval,
    refetchOnWindowFocus: false,
    gcTime: 0,
  });
}

type Write = <T>(
  route: string,
  body?: object,
  revision?: number,
  method?: string,
) => Promise<T>;
/** Keep the same keys across retries of an interrupted multi-step operation. */
export function useAction() {
  const cache = useQueryClient();
  const keys = useRef(new Map<string, string>());
  const write: Write = (route, body = {}, revision, method = "POST") => {
    const json = JSON.stringify(body);
    const request = JSON.stringify([method, route, revision, json]);
    const key =
      keys.current.get(request) ??
      Array.from(crypto.getRandomValues(new Uint32Array(4)), (n) =>
        n.toString(16).padStart(8, "0"),
      ).join("");
    keys.current.set(request, key);
    const headers: Record<string, string> = {
      "Content-Type": "application/json",
      "Idempotency-Key": key,
    };
    if (revision !== undefined) headers["If-Match"] = String(revision);
    return call(route, { method, headers, body: json });
  };
  const mutation = useMutation({
    mutationFn: async (task: (send: Write) => Promise<void>) => {
      await task(write);
      keys.current.clear();
      await cache.invalidateQueries({ queryKey: ["training"] });
    },
    retry: false,
    gcTime: 0,
  });
  return {
    reset: () => {
      keys.current.clear();
      mutation.reset();
    },
    run: mutation.mutate,
    busy: mutation.isPending,
    error: mutation.error,
  };
}
