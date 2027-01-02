import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  SharedField, ShareDraftSchema, ShareSelectionSchema, type ShareGrant, type ViewerProjection,
} from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { fetchCommitments } from "../../api/commitments";
import { createShare, listShares, previewShare, revokeShare } from "../../api/sharing";

/** Read-only shares of chosen promise fields (Settings → Sharing). */

/** Fields a share can reveal, in the order the form lists them. */
export const SHARE_FIELDS = ["result", "promisedBoundary", "status", "updatedAt", "forecast", "criteria", "reason", "note", "history"] as const;
export type ShareField = (typeof SHARE_FIELDS)[number];
export const DEFAULT_SHARE_FIELDS: readonly ShareField[] = ["result", "promisedBoundary", "status", "updatedAt"];
const FIELD_WIRE: Record<ShareField, SharedField> = {
  result: SharedField.RESULT, promisedBoundary: SharedField.PROMISED_BOUNDARY, status: SharedField.STATUS,
  updatedAt: SharedField.UPDATED_AT, forecast: SharedField.FORECAST, criteria: SharedField.COMPLETION_CRITERIA,
  reason: SharedField.REASON, note: SharedField.NOTE, history: SharedField.HISTORY,
};
/** Fields whose shared wording is written for the recipient, per record. */
export const PUBLIC_TEXT_FIELDS = ["result", "criteria", "reason", "note"] as const satisfies readonly ShareField[];
export type PublicTextField = (typeof PUBLIC_TEXT_FIELDS)[number];
const PUBLIC_WIRE = { result: "publicResult", criteria: "publicCompletionCriteria", reason: "publicReason", note: "publicNote" } as const;

export type Shareable = { id: string; title: string };
export type ShareInput = {
  recipientCode: string;
  expiresAt: Date;
  fields: readonly ShareField[];
  records: ReadonlyArray<{ commitmentId: string; text: Partial<Record<PublicTextField, string>> }>;
};
export type SharePreview = { projection: ViewerProjection; digest: string };
export type IssuedShare = { id: string; link: string; titles: string[]; state: "active" | "revoked" | "expired"; expiresAt: Date };

function draftOf(input: ShareInput) {
  return create(ShareDraftSchema, {
    recipientCode: input.recipientCode,
    expiresAtUnixSeconds: BigInt(Math.floor(input.expiresAt.getTime() / 1000)),
    fields: input.fields.map((f) => FIELD_WIRE[f]),
    records: input.records.map(({ commitmentId, text }) => create(ShareSelectionSchema, {
      commitmentId,
      ...Object.fromEntries(PUBLIC_TEXT_FIELDS.flatMap((f) => (text[f] === undefined ? [] : [[PUBLIC_WIRE[f], text[f]]]))),
    })),
  });
}

function issuedOf(g: ShareGrant): IssuedShare | null {
  if (!g.draft) return null;
  const expiresAt = new Date(Number(g.draft.expiresAtUnixSeconds) * 1000);
  const state = g.revokedAtUnixSeconds !== undefined ? "revoked" : expiresAt.getTime() <= Date.now() ? "expired" : "active";
  return { id: g.grantId, link: `${g.ownerCode}.${g.grantId}`, titles: g.draft.records.map((r) => r.publicResult), state, expiresAt };
}

const shareKeys = { shareable: ["sharing", "shareable"], issued: ["sharing", "issued"] } as const;

export function useShareables(enabled = true) {
  return useQuery({ queryKey: shareKeys.shareable, enabled, queryFn: async (): Promise<Shareable[]> => (await fetchCommitments()).map((c) => ({ id: c.id, title: c.result })) });
}

export function useIssuedShares() {
  return useQuery({ queryKey: shareKeys.issued, queryFn: async () => (await listShares()).flatMap((g) => issuedOf(g) ?? []) });
}

export function usePreviewShare() {
  return useMutation({ mutationFn: async (input: ShareInput): Promise<SharePreview> => {
    const result = await previewShare(draftOf(input));
    if (!result.projection) throw new Error("The server returned no preview");
    return { projection: result.projection, digest: result.previewDigest };
  } });
}

export function useCreateShare() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: async ({ input, digest }: { input: ShareInput; digest: string }) => (await createShare(draftOf(input), digest)).grant?.grantId ?? "",
    onSuccess: () => client.invalidateQueries({ queryKey: shareKeys.issued }),
  });
}

export function useRevokeShare() {
  const client = useQueryClient();
  return useMutation({ mutationFn: (id: string) => revokeShare(id), onSuccess: () => client.invalidateQueries({ queryKey: shareKeys.issued }) });
}

/** The preview changed between preview and create; preview again. */
export const isStalePreview = (error: unknown) => ConnectError.from(error).code === Code.FailedPrecondition;
