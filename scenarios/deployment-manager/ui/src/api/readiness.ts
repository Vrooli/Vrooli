import { createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import {
  ReadinessService,
  PrepareReviewRequestSchema,
  GetReviewRequestSchema,
  ApproveReviewRequestSchema,
} from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { scenarioTransport } from "./transport";

const client = createClient(ReadinessService, scenarioTransport);

export const readinessApi = {
  prepareReview: (input: Parameters<typeof create<typeof PrepareReviewRequestSchema>>[1]) => client.prepareReview(create(PrepareReviewRequestSchema, input)),
  getReview: (reviewKey: string) => client.getReview(create(GetReviewRequestSchema, { reviewKey })),
  approveReview: (input: Parameters<typeof create<typeof ApproveReviewRequestSchema>>[1]) => client.approveReview(create(ApproveReviewRequestSchema, input)),
};
