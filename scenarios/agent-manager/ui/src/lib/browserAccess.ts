type BrowserAccess = { label: string; summary: string };

export function browserAccess(raw?: string): BrowserAccess | null {
  if (!raw?.trim()) return null;
  try {
    const capability = JSON.parse(raw) as {
      enabled?: boolean;
      mode?: string;
      permissions?: { profileMode?: string; level?: string; allowedOrigins?: unknown; requireApprovalFor?: unknown; view?: boolean; control?: boolean };
      budget?: { sessionMinutes?: number; actions?: number; bytes?: number };
    };
    if (capability.enabled !== true) return null;
    const permissions = capability.permissions;
    const label = capability.mode === "managed" && permissions?.profileMode === "fresh"
      ? "Isolated browser"
      : capability.mode === "user-attached" ? "Requires tab sharing" : "Browser access";
    if (!permissions) return { label, summary: "Permission details unavailable" };
    const origins = Array.isArray(permissions.allowedOrigins)
      ? permissions.allowedOrigins.filter((origin): origin is string => typeof origin === "string" && origin.trim() !== "")
      : [];
    const access = permissions.level === "act" && permissions.control
      ? "observe and act"
      : permissions.view ? "observe" : "view disabled";
    const approval = permissions.level !== "act" || !permissions.control
      ? "browser actions disabled"
      : Array.isArray(permissions.requireApprovalFor) && permissions.requireApprovalFor.includes("control")
        ? "browser actions require approval"
        : "browser actions need no per-action approval";
    const originScope = origins.length ? origins.join(", ") : "no allowed origins";
    const minutes = capability.budget?.sessionMinutes;
    const actions = capability.budget?.actions;
    const bytes = capability.budget?.bytes;
    const dataLimit = typeof bytes !== "number" || !Number.isFinite(bytes)
      ? "data limit unavailable"
      : bytes >= 1024 * 1024
        ? `${(bytes / (1024 * 1024)).toFixed(bytes % (1024 * 1024) === 0 ? 0 : 1)} MiB`
        : `${new Intl.NumberFormat().format(bytes)} bytes`;
    return { label, summary: `${access} · ${capability.mode ?? "browser"} · ${originScope} · ${approval} · ${minutes ?? "?"} min · ${actions ?? "?"} actions · ${dataLimit}` };
  } catch {
    return null;
  }
}
