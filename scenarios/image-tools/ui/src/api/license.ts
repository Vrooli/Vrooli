import { useQuery } from "@tanstack/react-query";
import { decodeApiError, makeApiError, restApiUrl } from "./client";

export const licenseKey = ["desktop-license"];
type LicenseStatus = { enabled: false; batch: true } | {
  enabled: true;
  batch: boolean;
  status: "free" | "active" | "refunded" | "newer_release" | "unavailable";
  updates_through?: string;
};

function status(value: unknown): value is LicenseStatus {
  if (!value || typeof value !== "object") return false;
  return "enabled" in value && typeof value.enabled === "boolean" &&
    "batch" in value && typeof value.batch === "boolean" &&
    (!value.enabled ? value.batch : ("status" in value && typeof value.status === "string" &&
      ["free","active","refunded","newer_release","unavailable"].includes(value.status))) &&
    (!("updates_through" in value) || (typeof value.updates_through === "string" &&
      Number.isFinite(Date.parse(value.updates_through))));
}

// Keep the file out of query keys, persistent browser storage and mutation history.
export async function readLicense(file?: File): Promise<LicenseStatus> {
  if (file && file.size > 65536) throw makeApiError("invalid_request", "Choose an Image Tools license file.", 400);
  const response = await fetch(restApiUrl("/license"), {
    method: file ? "POST" : "GET",
    cache: "no-store",
    headers: file ? { "Content-Type": "application/json" } : {},
    body: file ? JSON.stringify({ token: await file.text() }) : undefined,
  });
  if (!response.ok) throw await decodeApiError(response);
  const current: unknown = await response.json();
  if (!status(current)) throw new Error("Could not check this computer’s license.");
  return current;
}

export function useLicense() {
  return useQuery({ queryKey: licenseKey, queryFn: () => readLicense(), retry: false });
}
