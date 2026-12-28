import { act, cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { Checks } from "./Checks";

const profile = {
  id: "lpbs/linux",
  scenario: "landing-page-business-suite",
  name: "Website installer",
  version: 2,
  tiers: [2],
};
const identity = {
  scenario: profile.scenario,
  profileId: profile.id,
  candidateId: "linux-candidate",
  candidateCommit: "a".repeat(40),
  artifactDigest: "sha256:" + "b".repeat(64),
  destinationRevisionId: "website-current",
  targets: ["linux-x64"],
  channel: "stable",
  authorizationEpoch: "2",
  policyVersion: 4,
};
const now = "2026-07-01T00:00:00Z";
const review = {
  reviewKey: "review-6",
  status: "agent_review",
  updatedAt: now,
  identity,
  predecessorReleaseId: "release-5",
};
const delivery = {
  criterion_id: "platform-delivery-proven",
  status: "unknown",
  independent_review: "installer",
  applicability: "applicable",
  applicability_reason: "Signed installer",
  repair_topic: "linux-packaging",
  owner: "Desktop team",
};
const passed = {
  criterion_id: "signed",
  title: "Signature verified",
  status: "passed",
  reference: "signing-record",
};
const expiredContact = {
  criterion_id: "paying-customer-contact",
  title: "A paying customer has a contact path",
  status: "unknown",
  independent_review: "operations",
  applicability: "applicable",
  observed_at: "2000-01-15T12:00:00Z",
  reviewed_at: "2000-01-01T12:00:00Z",
  expires_at: "2000-01-08T12:00:00Z",
  human_reference: "contact-1",
  human_verdict: "passed",
};
const calls: { procedure: string; body: unknown }[] = [];
function serve(responses: Record<string, unknown[]>) {
  // Exercise the production Connect serializers, including timestamps and
  // Struct evidence. Only the final HTTP boundary is simulated.
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const procedure = url.split("/").pop() ?? "";
    calls.push({ procedure, body: await new Response(init.body).json() });
    const response = responses[procedure]?.shift();
    if (!response) throw new Error("Unexpected call " + procedure);
    return Response.json(response);
  });
}
function mount(detail = true) {
  const back = vi.fn();
  renderWithProviders(<Checks profile={profile} back={back} />, {
    route: "/?page=checks&profile=lpbs%2Flinux" + (detail ? "&review=review-6" : ""),
  });
  return back;
}
afterEach(() => {
  cleanup();
  calls.length = 0;
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});
const click = async (name: string | RegExp) => {
  const button = await screen.findByRole("button", { name });
  await act(async () => {
    fireEvent.click(button);
  });
};
const approve = () => screen.queryByRole("button", { name: "Hold to approve readiness" });

it("keeps prior pages during a stalled cursor and opens only the chosen review for this profile", async () => {
  const first = { ...review, status: "collecting" };
  const second = { ...review, reviewKey: "previous", status: "superseded" };
  serve({
    ListReviews: [
      { reviews: [first], nextPageToken: "cursor" },
      { reviews: [first], nextPageToken: "cursor" },
      { reviews: [second] },
      { reviews: [] },
      { reviews: [] },
    ],
    GetReview: [{ ...second, evidence: [passed] }],
  });
  const back = mount(false);
  await click("Older reviews");
  expect(await screen.findByText("The service repeated the same page.")).toBeVisible();
  expect(screen.getByText("Collecting evidence")).toBeVisible();
  await click("Try again");
  await click(/Replaced/);
  expect(await screen.findByRole("heading", { name: "Replaced" })).toBeVisible();
  expect(calls[0]?.body).toEqual({
    scenario: profile.scenario,
    profileId: profile.id,
    pageSize: 12,
    summaryOnly: true,
  });
  expect(calls.slice(1, 3).map((c) => c.body)).toEqual(
    Array(2).fill(expect.objectContaining({ pageToken: "cursor" })),
  );
  expect(calls[3]).toEqual({ procedure: "GetReview", body: { reviewKey: "previous" } });
  expect(approve()).toBeNull();
  await click("All reviews");
  expect(await screen.findByText("No build has been reviewed yet")).toBeVisible();
  expect(screen.getByRole("link", { name: "Open Desktop" })).toHaveAttribute(
    "href",
    "/?page=street&app=landing-page-business-suite&profile=lpbs%2Flinux&shop=website",
  );
  await click("Refresh");
  await waitFor(() => expect(calls).toHaveLength(6));
  await click("Deployments");
  expect(back).toHaveBeenCalledOnce();
});

it("keeps failed observations editable, requires a proof and synchronizes independent closure before approval", async () => {
  const pending = { ...review, goalRef: "goal-42" };
  const observation = (verdict: string, reference: string) => ({
    ...delivery,
    human_verdict: verdict,
    human_reference: reference,
    reviewed_at: now,
    reviewer: "Independent tester",
  });
  const success = { ...pending, evidence: [passed, observation("passed", "test-2")] };
  const closed = { ...success, approvalReady: true, goalClosedAt: now };
  serve({
    GetReview: [{ ...pending, status: "blocked", evidence: [delivery, passed] }],
    RecordHumanCheck: [
      { ...pending, evidence: [observation("failed", "test-1"), passed] },
      success,
    ],
    SynchronizeGoalClosure: [closed],
    ApproveReview: [
      { ...closed, status: "approved", approvedBy: "release manager", approvedAt: now },
    ],
  });
  mount();
  const title = "Install, update and remove this build";
  fireEvent.click(await screen.findByText(title));
  await click("Show all 2 checks");
  expect(screen.getByText("Signature verified")).toBeVisible();
  await click("Only unresolved checks");
  expect(screen.queryByText("Signature verified")).toBeNull();
  function record(verdict: string, ref: string) {
    fireEvent.click(screen.getByLabelText(verdict));
    const save = screen.getByRole("button", { name: "Save observation" });
    expect(save).toBeDisabled();
    fireEvent.change(screen.getByLabelText("Evidence reference"), {
      target: { value: "  " + ref + "  " },
    });
    fireEvent.click(save);
  }
  record("Failed", "test-1");
  expect(await screen.findByText("Observation saved for this build.")).toBeVisible();
  expect(screen.getByText("test-1")).toBeVisible();
  expect(approve()).toBeNull();
  await click("Update my observation");
  await click("Cancel");
  await click("Update my observation");
  record("Passed", "test-2");
  await screen.findByText("Recorded checks");
  expect(approve()).toBeNull();
  await click("Check completion");
  const button = await screen.findByRole("button", { name: "Hold to approve readiness" });
  expect(screen.getByText("Closure confirmed.")).toBeVisible();
  expect(calls.map((c) => c.procedure)).toEqual([
    "GetReview",
    "RecordHumanCheck",
    "RecordHumanCheck",
    "SynchronizeGoalClosure",
  ]);
  expect(calls[1]?.body).toMatchObject({
    reviewKey: "review-6",
    criterionId: delivery.criterion_id,
    evidenceReference: "test-1",
    verdict: "failed",
    actor: "workspace",
  });
  expect(calls[1]?.body).toHaveProperty(
    "reviewedAt",
    expect.stringMatching(/^\d{4}-\d\d-\d\dT.*Z$/),
  );
  expect(calls[2]?.body).toMatchObject({
    evidenceReference: "test-2",
    verdict: "passed",
  });
  fireEvent.keyDown(button, { key: "Enter" });
  await screen.findByRole("heading", { name: "Approved" }, { timeout: 3500 });
  expect(calls[4]).toEqual({
    procedure: "ApproveReview",
    body: { reviewKey: "review-6", identity, actor: "workspace" },
  });
  fireEvent.click(screen.getByText("Build and destination"));
  expect(screen.getByText("release manager")).toBeVisible();
  expect(approve()).toBeNull();
});

it("renews an expired human check on the same review with fresh proof", async () => {
  const renewed = {
    ...expiredContact,
    human_reference: "contact-2",
    reviewed_at: new Date().toISOString(),
    expires_at: new Date(Date.now() + 7 * 86400000).toISOString(),
  };
  serve({
    GetReview: [{ ...review, evidence: [expiredContact] }],
    RecordHumanCheck: [{ ...review, approvalReady: true, evidence: [renewed] }],
  });
  mount();
  fireEvent.click(await screen.findByText(expiredContact.title));
  expect(screen.getByText("stale")).toBeVisible();
  expect(approve()).toBeNull();
  await click("Update my observation");
  expect(screen.getByText("Prepared")).toBeVisible();
  expect(screen.getByText("Reviewed")).toBeVisible();
  expect(screen.getByLabelText("Evidence reference")).toHaveValue("");
  fireEvent.click(screen.getByLabelText("Passed"));
  expect(screen.getByRole("button", { name: "Save observation" })).toBeDisabled();
  fireEvent.change(screen.getByLabelText("Evidence reference"), {
    target: { value: "contact-2" },
  });
  await click("Save observation");
  expect(await screen.findByText("contact-2")).toBeVisible();
  expect(approve()).toBeVisible();
  expect(calls[1]).toMatchObject({
    procedure: "RecordHumanCheck",
    body: {
      reviewKey: review.reviewKey,
      criterionId: expiredContact.criterion_id,
      evidenceReference: "contact-2",
      verdict: "passed",
    },
  });
});

it.each(["approved", "promoted", "superseded"])(
  "keeps an expired observation read-only on a %s review",
  async (status) => {
    serve({ GetReview: [{ ...review, status, evidence: [expiredContact] }] });
    mount();
    fireEvent.click(await screen.findByText(expiredContact.title));
    expect(screen.getByText("stale")).toBeVisible();
    expect(screen.queryByText("Update my observation")).toBeNull();
    expect(screen.queryByText("Save observation")).toBeNull();
  },
);

it("stops when results belong to another profile or a decision returns a different review and retries only a read", async () => {
  const waiting = { ...review, goalRef: "goal-1", evidence: [passed] };
  serve({
    GetReview: [
      { ...waiting, identity: { ...identity, profileId: "other" } },
      { ...waiting, reviewKey: "review-7" },
      waiting,
      { ...waiting, goalClosedAt: now, approvalReady: false },
    ],
    SynchronizeGoalClosure: [{ ...waiting, reviewKey: "review-7" }],
  });
  mount();
  expect(
    await screen.findByText("These results don’t match the selected deployment."),
  ).toBeVisible();
  await click("Try again");
  expect(await screen.findByText("The review changed. Select it again.")).toBeVisible();
  await click("Try again");
  await click("Check completion");
  expect(await screen.findByText("Couldn’t confirm this review.")).toBeVisible();
  expect(screen.getByText("Check completion")).toBeDisabled();
  await click("Try again");
  await screen.findByText("Resolve the remaining checks before approving this build.");
  expect(approve()).toBeNull();
  expect(calls.filter((c) => c.procedure === "SynchronizeGoalClosure")).toHaveLength(1);
  expect(calls[calls.length - 1]?.procedure).toBe("GetReview");
});

it("exports only unresolved work and handles expired observations, unknown facts and an unavailable clipboard", async () => {
  const copy = vi
    .fn<(value: string) => Promise<void>>()
    .mockRejectedValueOnce(new Error("Clipboard unavailable"))
    .mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText: copy } });
  serve({
    GetReview: [
      {
        ...review,
        approvalReady: true,
        evidence: [
          passed,
          {
            ...delivery,
            expires_at: "2000-01-01T00:00:00Z",
            human_reference: "private-report",
            human_verdict: "passed",
          },
          { ...delivery, criterion_id: "audience", applicability: "unknown" },
          {
            criterion_id: "runtime",
            status: "waived",
            waiver_reason: "signed exception",
            waiver_until: "2099-01-01T00:00:00Z",
          },
          { criterion_id: "commerce", status: "not_applicable" },
          {
            criterion_id: "nightly",
            status: "failed",
            producer: "Test Genie",
            repair_skill: "readiness",
            expectation: "Repeat live checks",
          },
        ],
        findings: [
          { criterion_id: "nightly", message: "private owner context" },
          { criterion_id: "external", message: "Review exceptions" },
        ],
      },
    ],
  });
  mount();
  expect(await screen.findByText("3 to resolve")).toBeVisible();
  expect(screen.getByText("1 passed · 1 waived · 1 don’t apply")).toBeVisible();
  expect(screen.getByText("Review exceptions")).toBeVisible();
  expect(screen.getByText("needs declaration")).toBeInTheDocument();
  expect(screen.getByText("stale")).toBeInTheDocument();
  expect(screen.queryByText("Save observation")).toBeNull();
  expect(approve()).toBeNull();
  await click("Copy unresolved checks");
  const field = await screen.findByRole("textbox", { name: /Clipboard unavailable/ });
  fireEvent.focus(field);
  const task = copy.mock.calls[0]?.[0];
  expect(task).toContain("Desktop team");
  expect(task).toContain("Test Genie · nightly · failed");
  expect(task).toContain(identity.destinationRevisionId);
  expect(task).not.toMatch(/private|Signature verified|signing-record|commerce|runtime/);
  expect(field).toHaveValue(task);
  await click("Copy unresolved checks");
  expect(
    await screen.findByText("Copied the tasks, owners and build identifiers."),
  ).toBeVisible();
  expect(screen.queryByRole("textbox")).toBeNull();
});
