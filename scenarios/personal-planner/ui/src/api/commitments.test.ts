import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import { CommitmentSchema, CommitmentsService, ListCommitmentsResponseSchema } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";
import { afterEach, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listCommitments: vi.fn<Client<typeof CommitmentsService>["listCommitments"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { fetchCommitments } from "./commitments";
afterEach(() => vi.clearAllMocks());

it("lists commitments through Connect", async () => {
  const commitment = create(CommitmentSchema, { id: "c-1", revision: 1n });
  client.listCommitments.mockResolvedValue(create(ListCommitmentsResponseSchema, { commitments: [commitment] }));
  expect(await fetchCommitments()).toEqual([commitment]);
  expect(client.listCommitments).toHaveBeenCalledWith({});
});
