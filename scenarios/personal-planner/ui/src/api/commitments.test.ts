import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  CommitmentSchema,
  CommitmentsService,
  CreateCommitmentResponseSchema,
  ListCommitmentsResponseSchema,
  UpdateCommitmentStateResponseSchema,
  CommitmentWorkLinksSchema,
  GetCommitmentWorkLinksResponseSchema,
  ReplaceCommitmentWorkLinksResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listCommitments: vi.fn<Client<typeof CommitmentsService>["listCommitments"]>(),
  createCommitment: vi.fn<Client<typeof CommitmentsService>["createCommitment"]>(),
  updateCommitmentState: vi.fn<Client<typeof CommitmentsService>["updateCommitmentState"]>(),
  getCommitmentWorkLinks: vi.fn<Client<typeof CommitmentsService>["getCommitmentWorkLinks"]>(),
  replaceCommitmentWorkLinks: vi.fn<Client<typeof CommitmentsService>["replaceCommitmentWorkLinks"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { createCommitment, fetchCommitments, fetchCommitmentWorkLinks, replaceCommitmentWorkLinks, updateCommitmentState } from "./commitments";
afterEach(() => vi.clearAllMocks());

describe("commitments API transport", () => {
  it("maps list, create, and revision-checked state changes", async () => {
    const commitment = create(CommitmentSchema, { id: "c-1", revision: 1n });
    client.listCommitments.mockResolvedValue(create(ListCommitmentsResponseSchema, { commitments: [commitment] })); client.createCommitment.mockResolvedValue(create(CreateCommitmentResponseSchema, { commitment })); client.updateCommitmentState.mockResolvedValue(create(UpdateCommitmentStateResponseSchema, { commitment }));
    expect(await fetchCommitments()).toEqual([commitment]);
    expect(await createCommitment({ result: "Send the brief", promisedBoundary: "2026-10-01" })).toBe(commitment);
    expect(client.createCommitment).toHaveBeenCalledWith(expect.objectContaining({ result: "Send the brief", promisedBoundary: "2026-10-01", state: "proposed" }));
    expect(await updateCommitmentState(commitment, "active")).toBe(commitment);
    expect(client.updateCommitmentState).toHaveBeenCalledWith({ id: "c-1", state: "active", expectedRevision: 1n });
  });

  it("gets and replaces linked Work identities with the link revision", async () => {
    const links = create(CommitmentWorkLinksSchema, { commitmentId: "c-1", workItemIds: ["w-1"], revision: 3n });
    client.getCommitmentWorkLinks.mockResolvedValue(create(GetCommitmentWorkLinksResponseSchema, { links }));
    client.replaceCommitmentWorkLinks.mockResolvedValue(create(ReplaceCommitmentWorkLinksResponseSchema, { links }));
    const controller = new AbortController();
    expect(await fetchCommitmentWorkLinks("c-1", controller.signal)).toEqual(links);
    expect(client.getCommitmentWorkLinks).toHaveBeenCalledWith({ commitmentId: "c-1" }, { signal: controller.signal });
    expect(await replaceCommitmentWorkLinks({ commitmentId: "c-1", workItemIds: ["w-1"], expectedRevision: 3n })).toEqual(links);
    expect(client.replaceCommitmentWorkLinks).toHaveBeenCalledWith({ commitmentId: "c-1", workItemIds: ["w-1"], expectedRevision: 3n });
  });
});
