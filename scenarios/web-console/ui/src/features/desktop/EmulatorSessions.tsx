import type { ReactNode } from "react";
import { Settings2 } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import type { WorkspaceTargetSummary } from "./WorkspaceTargetPicker";

// Device Control currently serves Android only and omits the platform.
export function emulatorPlatform(target: WorkspaceTargetSummary) {
  return target.platform?.trim().toLowerCase() || "android";
}

export function emulatorRepresentatives(targets: WorkspaceTargetSummary[], current: (item: WorkspaceTargetSummary) => boolean) {
  const groups = new Map<string, WorkspaceTargetSummary>();
  for (const target of targets) {
    if (target.kind !== "emulator") continue;
    const platform = emulatorPlatform(target);
    const previous = groups.get(platform);
    if (!previous || current(target) ||
      (!current(previous) && previous.availability === "offline" && target.availability === "ready")) {
      groups.set(platform, target);
    }
  }
  return groups;
}

export function EmulatorSettings({ disabled, label, open }: { disabled: boolean; label: string; open: () => void }) {
  return <IconButton type="button" size="sm" surface="ghost" disabled={disabled} aria-label={label} title={label} onClick={open}>
    <Settings2 aria-hidden="true" />
  </IconButton>;
}

export function EmulatorSessions({ sessions, renderSession }: {
  sessions: WorkspaceTargetSummary[];
  renderSession: (session: WorkspaceTargetSummary, label: string) => ReactNode;
}) {
  if (!sessions.length) return null;
  return <ul className="mb-4 grid gap-2">
    {sessions.map(session => {
      const repeated = sessions.some(other => other.id !== session.id && other.name === session.name);
      return renderSession(session, repeated ? `${session.name} · ${session.id}` : session.name);
    })}
  </ul>;
}
