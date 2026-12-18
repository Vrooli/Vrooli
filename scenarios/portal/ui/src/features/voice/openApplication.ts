import { isApplicationStopped, listApplications, resolveApplication, startApplication } from "../../api/applications";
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
// provides the identity and the owner resolves it again after any start.
export async function openApplication(name: string, signal: AbortSignal, access?: ChatAccess, installed = false) {
  if (installed) return launchInstalled(name, signal);
  const { applications } = await listApplications(signal);
  signal.throwIfAborted();
  const matches = applications.filter(app =>
    spokenName(app.scenario) === name || spokenName(app.label) === name);
  const app = matches[0];
  if (!matches.length) return launchInstalled(name, signal);
  if (!app || matches.length !== 1 || app.scenario === "portal") return "ambiguous" as const;
  if (isApplicationStopped(app.runtimeState)) {
    await startApplication(app.scenario, access && { ...access, signal });
    signal.throwIfAborted();
  }
  return resolveApplication(app.scenario, signal, "direct", "auto");
}
