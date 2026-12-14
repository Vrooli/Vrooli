type WorkspaceResolution = {
  alias: Record<string, string>;
  dedupe: string[];
};

export function resolveWorkspaceProtos(overrides?: Partial<WorkspaceResolution>): WorkspaceResolution;
