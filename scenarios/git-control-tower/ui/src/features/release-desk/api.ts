// Release Desk transport. Every call reads or drafts through GCT's
// ReleaseDeskService; only saveReleaseFile writes, and it creates one new,
// unstaged file behind a confirmed human intent. Nothing here fetches,
// merges, commits, pushes or publishes.
import { Code, ConnectError } from "@connectrpc/connect";
import type {
  DeskMovement,
  ListMovedCommitsResponse,
  ReadAreaEvidenceResponse,
  ReleaseArea,
  ReleaseDesk,
  ReleaseDeskSummary,
  ReleaseHandoff,
  ReleaseTheme,
  SaveReleaseFileResponse,
} from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { releaseDeskClient } from "../../lib/connect";
import { issueMutationIntentForOperation } from "../../lib/api-core";

export type {
  DeskMovement,
  ReleaseArea,
  ReleaseDesk,
  ReleaseDeskSummary,
  ReleaseHandoff,
  ReleaseTheme,
};

/** Intent operation the API binds to the release-file writer. */
export const RELEASE_SAVE_OPERATION = "repo.release.save";

export interface DeskRef {
  repositoryId: string;
  deskId: string;
}

export function requestKey(stage: string): string {
  const random = typeof crypto !== "undefined" && "randomUUID" in crypto ? crypto.randomUUID() : `${Date.now()}-${Math.random().toString(36).slice(2)}`;
  return `${stage}-${random}`;
}

/** True when the desk moved on since it was read; the caller reloads it. */
export function isConflict(error: unknown): boolean {
  return error instanceof ConnectError && error.code === Code.Aborted;
}

export function errorMessage(error: unknown): string {
  if (error instanceof ConnectError) return error.rawMessage || error.message;
  return error instanceof Error ? error.message : String(error);
}

export async function listDesks(repositoryId: string): Promise<ReleaseDeskSummary[]> {
  const response = await releaseDeskClient.listDesks({ repositoryId });
  return response.desks;
}

export function openDesk(repositoryId: string, baseRef: string, headRef: string): Promise<ReleaseDesk> {
  return releaseDeskClient.openDesk({ repositoryId, baseRef, headRef });
}

export function getDesk(ref: DeskRef): Promise<ReleaseDesk> {
  return releaseDeskClient.getDesk(ref);
}

export function checkDesk(ref: DeskRef): Promise<DeskMovement> {
  return releaseDeskClient.checkDesk(ref);
}

export function listMovedCommits(ref: DeskRef): Promise<ListMovedCommitsResponse> {
  return releaseDeskClient.listMovedCommits(ref);
}

export function refreshDesk(ref: DeskRef, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.refreshDesk({ ...ref, expectedRevision });
}

export function getArea(ref: DeskRef, areaKey: string): Promise<ReleaseArea> {
  return releaseDeskClient.getArea({ ...ref, areaKey });
}

export function readAreaEvidence(ref: DeskRef, areaKey: string, kind: "files" | "commits", pageToken = "", pageSize = 100, pins?: EvidencePins): Promise<ReadAreaEvidenceResponse> {
  return releaseDeskClient.readAreaEvidence({ ...ref, ...pins, areaKey, kind, pageToken, pageSize });
}

export interface EvidencePins {
  expectedMergeBase: string;
  expectedHead: string;
}

export async function readAreaPatch(ref: DeskRef, areaKey: string, path: string, pins: EvidencePins): Promise<string> {
  const result = await releaseDeskClient.readAreaEvidence({ ...ref, ...pins, areaKey, kind: "patch", filePath: path });
  return result.patch;
}

export interface AreaMarkChange {
  highlighted?: boolean;
  excluded?: boolean;
  manualSummary?: string;
  clearManualSummary?: boolean;
}

export function markArea(ref: DeskRef, areaKey: string, change: AreaMarkChange, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.markArea({ ...ref, areaKey, ...change, expectedRevision });
}

export function updateThemes(ref: DeskRef, themes: Array<Pick<ReleaseTheme, "id" | "name" | "tagline" | "areaKeys">>, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.updateThemes({ ...ref, themes, expectedRevision });
}

export function editSection(ref: DeskRef, sectionId: string, heading: string, markdown: string, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.editSection({ ...ref, sectionId, heading, markdown, expectedRevision });
}

export function editTitle(ref: DeskRef, title: string, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.editSection({ ...ref, titleOnly: true, title, expectedRevision });
}

export function resolveSectionProposal(ref: DeskRef, sectionId: string, accept: boolean, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.resolveSectionProposal({ ...ref, sectionId, accept, expectedRevision });
}

export function resolvePrivacyFinding(ref: DeskRef, findingId: string, action: "remove" | "keep", expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.resolvePrivacyFinding({ ...ref, findingId, action, expectedRevision });
}

export function setReleaseVersion(ref: DeskRef, version: string, expectedRevision: bigint): Promise<ReleaseDesk> {
  return releaseDeskClient.setReleaseVersion({ ...ref, version, expectedRevision });
}

export function startAreaSummaries(ref: DeskRef, tier: "fast" | "strong" = "fast", areaKeys: string[] = []): Promise<ReleaseDesk> {
  return releaseDeskClient.startAreaSummaries({ ...ref, requestKey: requestKey("areas"), tier, areaKeys });
}

export function cancelAreaSummaries(ref: DeskRef): Promise<ReleaseDesk> {
  return releaseDeskClient.cancelAreaSummaries(ref);
}

export function proposeThemes(ref: DeskRef, note = ""): Promise<ReleaseDesk> {
  return releaseDeskClient.proposeThemes({ ...ref, requestKey: requestKey("themes"), note });
}

export function writeDraft(ref: DeskRef, note = ""): Promise<ReleaseDesk> {
  return releaseDeskClient.writeDraft({ ...ref, requestKey: requestKey("draft"), note });
}

export function regenerateSection(ref: DeskRef, sectionId: string, note = ""): Promise<ReleaseDesk> {
  return releaseDeskClient.regenerateSection({ ...ref, sectionId, requestKey: requestKey("section"), note });
}

export function getHandoff(ref: DeskRef): Promise<ReleaseHandoff> {
  return releaseDeskClient.getHandoff(ref);
}

/**
 * Saves docs/releases/<version>.md. The operator has already confirmed in the
 * UI; this issues the human intent for exactly this writer and sends the body
 * digest they reviewed, so a changed draft is refused instead of saved.
 */
export async function saveReleaseFile(ref: DeskRef, version: string, expectedBodyDigest: string): Promise<SaveReleaseFileResponse> {
  const intent = await issueMutationIntentForOperation(RELEASE_SAVE_OPERATION, ref.repositoryId);
  return releaseDeskClient.saveReleaseFile({ ...ref, repositoryId: intent.repositoryId, intentId: intent.intentId, version, expectedBodyDigest });
}
