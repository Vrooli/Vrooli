import { WorkspaceHeader, type WorkspaceHeaderProps } from "./WorkspaceHeader";

/** Actions are elements, which JSON args cannot carry: the header's end slot holds one primary and one secondary button. */
export function WithActions({
  args,
}: {
  args: Omit<WorkspaceHeaderProps, "primaryAction" | "actions">;
}) {
  return (
    <WorkspaceHeader
      {...args}
      primaryAction={<button type="button">Create asset</button>}
      actions={<button type="button">Share</button>}
    />
  );
}
