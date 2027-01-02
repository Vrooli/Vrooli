import type { BrowserExtensionOption } from "../../../../device-control/extension-client/availability";
export type { BrowserExtensionOption } from "../../../../device-control/extension-client/availability";
import { authenticatedLocalFetch } from "./client";

/** Shared owner catalog served by Web Console from browserextension-go. */
export async function fetchBrowserExtensions(signal?: AbortSignal): Promise<BrowserExtensionOption[]> {
  const response = await authenticatedLocalFetch("/api/v1/browser/extensions", { signal });
  if (!response.ok) throw new Error("Extensions unavailable");
  const data = await response.json() as { extensions?: BrowserExtensionOption[] };
  return Array.isArray(data.extensions) ? data.extensions : [];
}
