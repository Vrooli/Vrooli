import type { NetworkAccess } from "./api";

export function networkAccessLabel(access: NetworkAccess): string {
  if (access === "none") return "Blocked network";
  if (access === "localhost") return "Unrestricted network (legacy localhost)";
  return "Unrestricted network";
}

export function networkAccessDetails(access: NetworkAccess): string {
  if (access === "none") return "The process cannot use network interfaces.";
  if (access === "localhost") {
    return "This legacy setting is unrestricted. Current backends cannot enforce loopback-only access.";
  }
  return "The process can use unrestricted network access.";
}
