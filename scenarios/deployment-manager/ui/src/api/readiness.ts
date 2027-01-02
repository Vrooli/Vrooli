import { createClient } from "@connectrpc/connect";
import { timestampNow } from "@bufbuild/protobuf/wkt";
import { create } from "@bufbuild/protobuf";
import {
  ReadinessService,
  PrepareReviewRequestSchema,
  GetReviewRequestSchema,
  ApproveReviewRequestSchema,
  type ReviewIdentity,
} from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { scenarioTransport } from "./transport";

const client = createClient(ReadinessService, scenarioTransport);

export const readinessApi = {
  getReviewScope: (identity: ReviewIdentity, signal?: AbortSignal) =>
    client.getReviewScope({ identity }, { signal, timeoutMs: 15000 }),
  listReviews: (
    scenario: string,
    profileId: string,
    pageToken: string,
    signal?: AbortSignal,
  ) =>
    client.listReviews(
      { scenario, profileId, pageToken, pageSize: 12, summaryOnly: true },
      { signal, timeoutMs: 15000 },
    ),
  recordCheck: (
    reviewKey: string,
    criterionId: string,
    verdict: "passed" | "failed",
    evidenceReference: string,
  ) =>
    client.recordHumanCheck(
      {
        reviewKey,
        criterionId,
        verdict,
        evidenceReference,
        reviewedAt: timestampNow(),
        actor: "workspace",
      },
      { timeoutMs: 20000 },
    ),
  syncGoal: (reviewKey: string) =>
    client.synchronizeGoalClosure({ reviewKey }, { timeoutMs: 30000 }),
  prepareReview: (
    input: Parameters<typeof create<typeof PrepareReviewRequestSchema>>[1],
  ) =>
    client.prepareReview(create(PrepareReviewRequestSchema, input), {
      timeoutMs: 120000,
    }),
  getReview: (reviewKey: string) =>
    client.getReview(create(GetReviewRequestSchema, { reviewKey }), {
      timeoutMs: 15000,
    }),
  approveReview: (
    input: Parameters<typeof create<typeof ApproveReviewRequestSchema>>[1],
  ) =>
    client.approveReview(create(ApproveReviewRequestSchema, input), {
      timeoutMs: 30000,
    }),
};
