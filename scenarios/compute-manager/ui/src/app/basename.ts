import { getProxyInfo } from "@vrooli/api-base/client/detect";

/** Where this app begins in the address: "/", or a longer path when another app shows it. */
export function basename(): string {
  const proxy = getProxyInfo();
  return (proxy?.primary.path ?? proxy?.basePath ?? "/").replace(/\/+$/, "") || "/";
}
