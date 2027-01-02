import type { SetupReceipt } from "./useSetupRequest";

export type Receipt = {
  run_id: string;
  status: string;
  progress: number;
  files: number;
  review_url?: string;
  setup?: SetupReceipt;
  observation?: {
    domain: string;
    checked_at: string;
    homepage: number;
    ui: number;
    api: number;
    ui_ready: boolean;
    api_ready: boolean;
  };
};

export const states: Record<string, string> = {
  pending: "Waiting for a runner",
  starting: "Starting the sandbox",
  running: "Investigating issues",
  parked: "Waiting for input",
  needs_review: "Changes ready for review",
  complete: "Investigation complete",
  failed: "Investigation failed",
  cancelled: "Task stopped",
};

export function active(status?: string) {
  return status === "pending" || status === "starting" || status === "running";
}

export function action(issue: string) {
  if (/developer account/i.test(issue)) return "Check enrollment requirements";
  if (/business/i.test(issue)) return "Check seller requirements";
  if (/credential|secret|token|keyring|signing|access|permission/i.test(issue))
    return "Check how the app references credentials";
  if (/dns|domain|cname|hostname/i.test(issue))
    return "Check hostname configuration";
  if (/listing|store|description/i.test(issue))
    return "Check required listing fields";
  if (/build|package|bundle|installer/i.test(issue))
    return "Trace the build configuration";
  if (/test|check|proof|evidence/i.test(issue))
    return "Investigate the failed check";
  return "Identify the cause and next steps";
}

// Keep only an opaque lookup reference across navigation. Prompts and the
// durable run remain with Agent Manager.
export function remember(key: string, value?: string) {
  try {
    if (value === "") sessionStorage.removeItem(key);
    else if (value) sessionStorage.setItem(key, value);
    const saved = sessionStorage.getItem(key);
    return saved && /^[a-f0-9-]{36}$/i.test(saved) ? saved : null;
  } catch {
    return null;
  }
}
