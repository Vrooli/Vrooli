import { create } from "@bufbuild/protobuf";
import { Code } from "@connectrpc/connect";
import { ShareDraftSchema, SharedField } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";
import { afterEach, expect, it, vi } from "vitest";

import { createShare, listShares, previewShare, revokeShare, viewShare, viewShareLive } from "./sharing";

const code = "a".repeat(64);
const recipientCode = "c".repeat(64);
const records = [{ commitmentId: "promise-1", publicResult: "Public result" }];
const draft = create(ShareDraftSchema, { recipientCode, records, expiresAtUnixSeconds: 2_123_456_789n, fields: [SharedField.RESULT] });
const grant = { grantId: "grant-1", ownerCode: code, draft: { recipientCode, records, expiresAtUnixSeconds: "2123456789" } };
const digest = "08e391f4-48e4-4325-9c25-82eedefcf3fb." + "b".repeat(64);

afterEach(() => vi.unstubAllGlobals());

it("keeps the generated sharing transport and validates successful command receipts", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ projection: { commitments: [{ result: "Public result" }] }, previewDigest: digest }))
    .mockResolvedValueOnce(Response.json({ grant }))
    .mockResolvedValueOnce(Response.json({ grants: [grant] }))
    .mockResolvedValueOnce(Response.json({ grant: { ...grant, revokedAtUnixSeconds: "30" } })));
  await expect(previewShare(draft)).resolves.toMatchObject({ previewDigest: digest });
  await expect(createShare(draft, digest)).resolves.toMatchObject({ grant: { grantId: grant.grantId } });
  await expect(listShares()).resolves.toMatchObject([{ grantId: grant.grantId }]);
  await expect(revokeShare(grant.grantId)).resolves.toMatchObject({ grant: { revokedAtUnixSeconds: 30n } });
});

it("rejects absent preview, grant and revoke evidence on HTTP success", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({ projection: {} }))
    .mockResolvedValueOnce(Response.json({ projection: { commitments: [{ result: "Public result" }] }, previewDigest: "b".repeat(64) }))
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ grant: { ...grant, draft: { ...grant.draft, recipientCode: "d".repeat(64) } } }))
    .mockResolvedValueOnce(Response.json({ grant })));
  await expect(previewShare(draft)).rejects.toMatchObject({ code: Code.DataLoss });
  await expect(previewShare(draft)).rejects.toMatchObject({ code: Code.DataLoss });
  await expect(createShare(draft, digest)).rejects.toMatchObject({ code: Code.DataLoss });
  await expect(createShare(draft, digest)).rejects.toMatchObject({ code: Code.DataLoss });
  await expect(revokeShare(grant.grantId)).rejects.toMatchObject({ code: Code.DataLoss });
});

it("distinguishes a deliberately empty viewer projection from a missing one", async () => {
  vi.stubGlobal("fetch", vi.fn()
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ projection: { commitments: [] } })));
  await expect(viewShare(code, grant.grantId)).rejects.toMatchObject({ code: Code.DataLoss });
  await expect(viewShare(code, grant.grantId)).resolves.toMatchObject({ commitments: [] });
});

it("sends the recipient cursor and reads its replacement alongside the projection", async () => {
  const fetch = vi.fn().mockResolvedValue(Response.json({
    projection: { commitments: [{ result: "Updated" }] }, cursor: "next",
  }));
  vi.stubGlobal("fetch", fetch);
  await expect(viewShareLive(code, grant.grantId, "previous")).resolves.toMatchObject({
    projection: { commitments: [{ result: "Updated" }] }, cursor: "next",
  });
  const [input, init] = fetch.mock.calls[0]!;
  expect(await new Request(input, init).json()).toMatchObject({ after: "previous", ownerCode: code, grantId: grant.grantId });
});
