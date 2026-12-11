import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  CommitmentSchema,
  CommitmentsService,
  CreateCommitmentResponseSchema,
  ListCommitmentsResponseSchema,
  UpdateCommitmentStateResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listCommitments: vi.fn<Client<typeof CommitmentsService>["listCommitments"]>(),
  createCommitment: vi.fn<Client<typeof CommitmentsService>["createCommitment"]>(),
  updateCommitmentState: vi.fn<Client<typeof CommitmentsService>["updateCommitmentState"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { createCommitment, fetchCommitments, updateCommitmentState } from "./commitments";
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
});
