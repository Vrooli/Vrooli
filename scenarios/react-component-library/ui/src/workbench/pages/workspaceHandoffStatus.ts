export type WorkspaceHandoffStatus = "aligned" | "workspace-ahead" | "receiver-ahead";

export function workspaceHandoffStatus(
  receiverRevision: number,
  workspaceRevision: number,
): WorkspaceHandoffStatus | null {
  if (!Number.isSafeInteger(receiverRevision) || receiverRevision < 1) return null;
  if (!Number.isSafeInteger(workspaceRevision) || workspaceRevision < 1) return null;
  if (receiverRevision === workspaceRevision) return "aligned";
  return workspaceRevision > receiverRevision ? "workspace-ahead" : "receiver-ahead";
}
