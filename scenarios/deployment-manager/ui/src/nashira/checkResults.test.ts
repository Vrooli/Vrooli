import { describe, expect, it } from "vitest";
import { outcome, readyForApproval, reviewHandoff } from "./checkResults";
import { create } from "@bufbuild/protobuf";
import { ReviewResponseSchema } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";

describe("current check results", () => {
  const now = Date.parse("2026-12-26T16:00:00Z");
  it("distinguishes independent results from a pending or missing report", () => {
    const item = { status: "unknown", independent_review: "customer_journey" };
    expect(outcome(item, now)).toBe("needs review");
    expect(outcome({ ...item, human_verdict: "passed" }, now)).toBe(
      "missing proof",
    );
    expect(
      outcome(
        { ...item, human_verdict: "passed", human_reference: "obs/1" },
        now,
      ),
    ).toBe("passed");
    expect(
      outcome(
        { ...item, human_verdict: "failed", human_reference: "obs/2" },
        now,
      ),
    ).toBe("failed");
  });
  it("closes expired waivers and rejects missing and stale observations", () => {
    const observed = {
      status: "passed",
      expires_at: "2026-12-26T16:00:00Z",
      reference: "test/7",
    };
    expect(outcome(observed, now - 1)).toBe("passed");
    expect(outcome(observed, now)).toBe("stale");
    expect(outcome({ status: "passed" }, now)).toBe("missing proof");
    expect(
      outcome({ status: "waived", waiver_until: observed.expires_at }, now),
    ).toBe("waiver expired");
    expect(outcome({ status: "waived" }, now)).toBe("waiver expired");
  });
  it("requires the full owner decision, synchronized goals, and evidence valid when approval is held", () => {
    const review = create(ReviewResponseSchema, {
      status: "agent_review",
      approvalReady: true,
      evidence: [{ status: "passed", reference: "check/1" }],
    });
    expect(readyForApproval(review, now)).toBe(true);
    expect(readyForApproval({ ...review, approvalReady: false }, now)).toBe(
      false,
    );
    expect(readyForApproval({ ...review, goalRef: "goal-open" }, now)).toBe(
      false,
    );
    expect(readyForApproval({ ...review, evidence: [] }, now)).toBe(false);
    expect(readyForApproval({ ...review, status: "approved" }, now)).toBe(true);
    expect(readyForApproval({ ...review, status: "superseded" }, now)).toBe(
      false,
    );
    const waived = {
      ...review,
      evidence: [
        { status: "waived", waiver_until: new Date(now).toISOString() },
      ],
    };
    expect(readyForApproval(waived, now - 1)).toBe(true);
    expect(readyForApproval(waived, now)).toBe(false);
    expect(
      outcome(
        {
          status: "unknown",
          applicability: "unknown",
          human_verdict: "passed",
          independent_review: "customer_journey",
          human_reference: "review/1",
        },
        now,
      ),
    ).toBe("needs declaration");
  });
});

it("copies only outstanding policy work and exact release identifiers", () => {
  const review = create(ReviewResponseSchema, {
    reviewKey: "review-2",
    identity: {
      profileId: "beta",
      scenario: "web-console",
      candidateCommit: "commit-1",
      targets: ["linux"],
      channel: "staging",
      destinationRevisionId: "revision-5",
    },
    evidence: [
      { status: "passed", criterion_id: "cleared", reference: "obs/2" },
      {
        status: "failed",
        criterion_id: "observability",
        owner: "deployment-manager",
        title: "Inspect logs",
        repair_topic: "logging",
        human_reference: "private",
        detail: "private",
      },
    ],
  });
  const text = reviewHandoff(review, Date.now());
  expect(text).toContain("Inspect logs");
  expect(text).toContain("revision-5");
  expect(text).toContain("Profile beta");
  expect(text).toContain("deployment-manager");
  expect(text).not.toMatch(/private|cleared/);
  review.evidence.pop();
  expect(reviewHandoff(review, Date.now())).toBe("");
});
