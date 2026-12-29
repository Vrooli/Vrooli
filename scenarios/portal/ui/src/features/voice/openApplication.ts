import { ApplicationNeedsGetError, listApplications, needsGet, openApplicationTarget } from "../../api/applications";
import type { ChatAccess } from "../../api/chat";

function spokenName(name: string) {
  return name.normalize("NFKC").toLowerCase().replace(/[\s_-]+/gu, "");
}

export function applicationRequest(text: string) {
  const match = /^(?:open|launch)\s+([\p{L}\p{N}][\p{L}\p{N} _-]{0,95})[.!?]?$/iu.exec(text.trim());
  return match?.[1] ? spokenName(match[1]) : "";
}

export function desktopLaunchRequest(text: string) {
  const explicit = /^(?:open|launch)\s+installed\s+(.+)$/iu.exec(text.trim());
  const name = applicationRequest(explicit ? `open ${explicit[1]}` : text);
  return name ? { name, installed: !!explicit } : null;
}

async function launchInstalled(name: string, signal: AbortSignal) {
  signal.throwIfAborted();
  const launch = window.desktopPresentation?.launchApplication;
  if (!launch || document.hidden) return "unavailable" as const;
  try {
    return await launch(name);
  } catch {
    return "uncertain" as const;
  }
}

// Never turn a transcript into a URL or scenario identifier. The catalogue
// provides the identity. An app that has to be got is handed back for the
// person's yes; speaking never adds one.
export async function openApplication(name: string, signal: AbortSignal, access?: ChatAccess, installed = false) {
  if (installed) return launchInstalled(name, signal);
  const { applications } = await listApplications(signal);
  signal.throwIfAborted();
  // The name on screen wins; the identity only when no app is called that.
  const named = applications.filter(app => spokenName(app.label) === name);
  const matches = named.length ? named : applications.filter(app => spokenName(app.scenario) === name);
  const app = matches[0];
  if (!app) return launchInstalled(name, signal);
  if (matches.length !== 1 || app.scenario === "portal") return "ambiguous" as const;
  if (needsGet(app)) return { get: app.scenario };
  try {
    return await openApplicationTarget(app.scenario, { signal, access, variant: "auto" });
  } catch (cause) {
    if (cause instanceof ApplicationNeedsGetError) return { get: cause.scenario };
    throw cause;
  }
}
