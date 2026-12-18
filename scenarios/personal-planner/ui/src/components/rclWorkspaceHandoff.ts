export interface RclRegionSourceIdentity {
  workspaceId: string;
  pageId: string;
  displayId: string;
  stateId: string;
  revision: number;
  regionId: string;
}

/** Build the durable RCL workspace address and its receiver return route. */
export function rclWorkspaceHandoffPath(source: RclRegionSourceIdentity): string {
  const query = new URLSearchParams({
    workspace: source.workspaceId,
    page: source.pageId,
    display: source.displayId,
    state: source.stateId,
    sourceRevision: String(source.revision),
    sourceRegion: source.regionId,
    returnScenario: "personal-planner",
    returnPath: "/plan",
  });
  return `/design?${query.toString()}`;
}
