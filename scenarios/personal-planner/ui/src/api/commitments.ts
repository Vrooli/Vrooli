import { createClient } from "@connectrpc/connect";
import { CommitmentsService, type Commitment } from "@vrooli/proto-types/personal-planner/v1/commitments/commitments_pb";

import { transport } from "./client";

const commitmentsClient = createClient(CommitmentsService, transport);

export async function fetchCommitments(): Promise<Commitment[]> {
  const response = await commitmentsClient.listCommitments({});
  return response.commitments;
}
