import { buildApiUrl } from "@vrooli/api-base";
import { API_BASE } from "../../api/client";
export type DatasetReply = Record<string, unknown>;
export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(buildApiUrl(path, { baseUrl: API_BASE }), {
    ...init,
    cache: "no-store",
    headers: { "Content-Type": "application/json" },
  });
  const payload = (await response.json()) as T & { error?: string };
  if (!response.ok)
    throw new Error(payload.error ?? `Request failed (${response.status})`);
  return payload;
}
