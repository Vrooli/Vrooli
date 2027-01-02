import { Code, ConnectError, createClient } from "@connectrpc/connect";
import {
  SharingService, SharedViewerService, type ShareDraft, type ShareGrant, type ViewerProjection,
} from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";

import { transport } from "./client";
import { isDigest } from "./privateResponse";

const owner = createClient(SharingService, transport);
const viewer = createClient(SharedViewerService, transport);
const previewReceipt = /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}\.[0-9a-f]{64}$/;

function invalidShareResponse() {
  return new ConnectError("Planner returned an incomplete sharing response", Code.DataLoss);
}

function validGrant(grant: ShareGrant | undefined): grant is ShareGrant & { draft: ShareDraft } {
  return Boolean(grant?.draft && isDigest(grant.ownerCode) && /^[A-Za-z0-9_-]+$/.test(grant.grantId) &&
    isDigest(grant.draft.recipientCode) && grant.draft.expiresAtUnixSeconds > 0n &&
    grant.draft.records.length > 0 && grant.draft.records.every(({ commitmentId }) => commitmentId !== ""));
}

export async function previewShare(draft: ShareDraft) {
  const result = await owner.previewProjection({ draft });
  if (!result.projection || !previewReceipt.test(result.previewDigest) || result.projection.commitments.length !== draft.records.length) {
    throw invalidShareResponse();
  }
  return result;
}

export async function createShare(draft: ShareDraft, previewDigest: string) {
  const result = await owner.createGrant({ draft, previewDigest });
  if (!validGrant(result.grant) || result.grant.draft.recipientCode !== draft.recipientCode.trim().toLowerCase() ||
    result.grant.draft.expiresAtUnixSeconds !== draft.expiresAtUnixSeconds) throw invalidShareResponse();
  return result;
}

export async function listShares(): Promise<ShareGrant[]> {
  const { grants } = await owner.listOwnerGrants({});
  if (!grants.every(validGrant)) throw invalidShareResponse();
  return grants;
}

export async function revokeShare(grantId: string) {
  const result = await owner.revokeGrant({ grantId });
  if (!validGrant(result.grant) || result.grant.grantId !== grantId || result.grant.revokedAtUnixSeconds === undefined) {
    throw invalidShareResponse();
  }
  return result;
}

export type SharedView = {
  projection: ViewerProjection;
  cursor?: string;
};

/**
 * One viewer request on the grant's live cursor protocol. Omitting `after`
 * asks for the current projection immediately; older controllers return no
 * cursor and stay on the caller's slow fallback.
 */
export async function viewShareLive(
  ownerCode: string,
  grantId: string,
  after: string | null,
  signal?: AbortSignal,
): Promise<SharedView> {
  const { projection, cursor } = await viewer.viewGrantedRecords(
    { ownerCode, grantId, after: after ?? "" }, { signal },
  );
  if (!projection) throw invalidShareResponse();
  return { projection, cursor: cursor || undefined };
}

export async function viewShare(ownerCode: string, grantId: string, signal?: AbortSignal) {
  const { projection } = await viewShareLive(ownerCode, grantId, null, signal);
  return projection;
}
