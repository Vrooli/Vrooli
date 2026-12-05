import { create } from "@bufbuild/protobuf";
import { Code, ConnectError } from "@connectrpc/connect";
import { LearningDecisionSchema, LearningEvidenceSchema, LearningReserveOfferSchema, LearningReviewSchema } from "@vrooli/proto-types/personal-planner/v1/review/review_pb";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { decideLearningAdjustment, fetchLearningReview, recordLearningEvidence } from "../api/review";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { ReviewLearning } from "./ReviewLearning";

vi.mock("../api/review", () => ({ decideLearningAdjustment: vi.fn(), fetchLearningReview: vi.fn(), recordLearningEvidence: vi.fn() }));

const copy = strings.reviewLearning;
const t = i18n.getFixedT("en");
const getReview = vi.mocked(fetchLearningReview);
const decide = vi.mocked(decideLearningAdjustment);
const confirm = vi.mocked(recordLearningEvidence);
const groupName = "Workshop prep";
const evidenceTitle = "Prepare the soldering station";
const candidateTitle = "Inventory materials";
const coverageDate = "2026-11-28";
const review = create(LearningReviewSchema, {
  startDate: "2026-11-03", endDate: "2026-12-02", windowDays: 30,
  completed: 9n, missingCoverage: 5n, changedScope: 2n, noEstimate: 1n, unfinished: 3n,
  groups: [{ name: groupName, distinctDays: 1, medianRatio: 1.25, evidence: [
    { workItemId: "work-1", title: evidenceTitle, localDate: coverageDate, originalMinutes: 60n, actualMinutes: 75n },
  ] }],
  candidates: [{
    workItemId: "candidate-1", title: candidateTitle, evidenceRevision: 2n, actuals: [
      { id: "partial", revision: 3n, reportedMinutes: 5n, localDate: coverageDate },
      { id: "full", revision: 6n, reportedMinutes: 50n, localDate: "2026-11-29" },
    ],
  }],
});
const offer = create(LearningReserveOfferSchema, {
  id: "offer-1", cohort: groupName, previousReserve: 60, offeredReserve: 75, profileRevision: 8n, sampleCount: 8,
  coveredDates: [coverageDate, "2026-11-29", "2026-11-30"],
});

function renderCard() {
  renderWithProviders(<ReviewLearning />);
  return userEvent.setup();
}

describe("ReviewLearning", () => {
  beforeEach(async () => {
    await setLocale("en");
    getReview.mockReset();
    decide.mockReset();
    confirm.mockReset();
    getReview.mockResolvedValue(review);
  });

  it("loads only when opened, shows the exact comparison denominator, and lets the user inspect an item", async () => {
    const user = renderCard();
    expect(getReview).not.toHaveBeenCalled();
    await user.click(screen.getByText(t(copy.title)));
    expect(await screen.findByText(t(copy.denominator, { confirmed: "1", total: "9" }))).toBeVisible();
    expect(screen.getByText(t(copy.missing)).nextElementSibling).toHaveTextContent("5");
    expect(screen.getByText(t(copy.unfinished)).nextElementSibling).toHaveTextContent("3");
    expect(screen.queryByRole("button", { name: t(copy.accept) })).not.toBeInTheDocument();
    await user.click(screen.getByText(groupName));
    expect(screen.getByText(evidenceTitle)).toBeVisible();
    expect(screen.getByText(t(copy.limited, { ratio: "125%" }))).toBeVisible();
    expect(screen.getByText(t(copy.comparison, { date: "Nov 28, 2026", estimate: "60 min", actual: "75 min" }))).toBeVisible();

    await user.click(screen.getByRole("button", { name: t(copy.window) }));
    await user.click(screen.getByRole("option", { name: t(copy.days, { count: 90 }) }));
    expect(getReview).toHaveBeenLastCalledWith(90, expect.any(AbortSignal));
  });

  it("shows the proposed reserve effect and retries an uncertain explicit accept with the original input", async () => {
    getReview.mockResolvedValueOnce(create(LearningReviewSchema, { ...review, offer }));
    const applied = create(LearningDecisionSchema, {
      offerId: offer.id, cohort: offer.cohort, previousReserve: 60, offeredReserve: 75, choice: "accept", profileRevision: 9n,
    });
    getReview.mockResolvedValue(create(LearningReviewSchema, { ...review, lastDecision: applied }));
    decide.mockRejectedValueOnce(new ConnectError("temporarily unavailable", Code.Unavailable));
    decide.mockResolvedValueOnce(applied);
    const user = renderCard();
    await user.click(screen.getByText(t(copy.title)));
    expect(await screen.findByText(t(copy.futureOnly))).toBeVisible();
    expect(decide).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: t(copy.accept) }));
    expect(await screen.findByText(t(copy.uncertain))).toBeVisible();
    await user.click(screen.getByRole("button", { name: t(copy.retry) }));
    expect(await screen.findByText(t(copy.accepted, { reserve: "75 min" }))).toBeVisible();
    expect(decide.mock.calls[0]?.[0]).toEqual({
      offerId: offer.id, choice: "accept", windowDays: 30, expectedProfileRevision: 8n, idempotencyKey: expect.any(String),
    });
    expect(decide.mock.calls[1]).toEqual(decide.mock.calls[0]);
  });

  it("prompts for a reload if a dismiss decision loses the planning profile revision", async () => {
    getReview.mockResolvedValueOnce(create(LearningReviewSchema, { ...review, offer }));
    decide.mockRejectedValueOnce(new ConnectError("profile changed", Code.Aborted));
    const user = renderCard();
    await user.click(screen.getByText(t(copy.title)));
    await user.click(await screen.findByRole("button", { name: t(copy.dismiss) }));
    expect(await screen.findByText(t(copy.stale))).toBeVisible();
    expect(screen.getByRole("button", { name: t(copy.accept) })).toBeDisabled();
    await user.click(screen.getByRole("button", { name: t(copy.reload) }));
    expect(await screen.findByText(t(copy.noOffer))).toBeVisible();
    expect(decide).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ choice: "dismiss" }));
  });

  it("confirms the owner-selected effective actual and current evidence revision", async () => {
    confirm.mockResolvedValueOnce(create(LearningEvidenceSchema, { revision: 3n }));
    const user = renderCard();
    await user.click(screen.getByText(t(copy.title)));
    await user.click(await screen.findByText(t(copy.candidates)));
    const form = screen.getByRole("form", { name: candidateTitle });
    await user.type(within(form).getByRole("textbox", { name: t(copy.cohort) }), groupName);
    expect(within(form).getByRole("button", { name: t(copy.confirm) })).toBeDisabled();
    await user.click(within(form).getByRole("button", { name: t(copy.actual) }));
    await user.click(screen.getByRole("option", { name: t(copy.actualOption, { date: "Nov 29, 2026", minutes: 50 }) }));
    await user.click(within(form).getByRole("button", { name: t(copy.confirm) }));
    expect(await within(form).findByText(t(copy.confirmed))).toBeVisible();
    expect(confirm).toHaveBeenCalledExactlyOnceWith({
      workItemId: "candidate-1", actualId: "full", expectedActualRevision: 6n, expectedEvidenceRevision: 2n, cohort: groupName,
    });
  });
});
