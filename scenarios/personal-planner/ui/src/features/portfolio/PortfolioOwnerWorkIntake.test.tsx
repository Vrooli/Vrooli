import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { submitContentDeskIntent, type SourceIntentEntry } from "../../api/sourceIntake";
import type { PortfolioOwnerWork } from "../../api/portfolioRead";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import { PortfolioOwnerWork as OwnerWork } from "./PortfolioOwnerWork";

vi.mock("../../api/sourceIntake", () => ({ submitContentDeskIntent: vi.fn() }));

const submit = vi.mocked(submitContentDeskIntent);

function fixture(freshness = "fresh"): PortfolioOwnerWork {
  return {
    contract: "portfolio.owner-work", version: 1, availability: "available", completeness: "complete",
    revision: "owner-r7", observedAt: "2026-12-11T12:00:00Z",
    sourceStates: [{ sourceId: "content-desk", availability: "available", completeness: "complete", freshness: "fresh" }],
    items: [{
      id: "content-desk:intent-7", sourceId: "content-desk", sourceItemId: "intent-7", revision: 3,
      sourceRevisionId: "opaque-draft-revision-3", sourceRevision: "owner-envelope-r9", sourceObservedAt: "2026-12-11T11:55:00Z",
      sourceFreshness: freshness, sourceCompleteness: "complete", ownerLifecycle: "open",
      workIntent: { semanticType: "review", status: "open" },
      eventTime: { value: "2026-12-18", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
      ownerRoute: "http://127.0.0.1:22114/content?workIntentId=intent-7", ownerRouteState: "available",
      ownerMetadata: { completionMeaning: "Reviewed by the content owner", observedAt: "2026-12-11T11:55:00Z", privacyClass: "internal_project_metadata" },
      provider: { state: "not-represented-by-source" }, acceptedAllocation: { state: "not-represented-by-source" },
      outcome: { state: "not-represented-by-source" },
    }],
  };
}

describe("Portfolio owner-work intake action", () => {
  beforeEach(async () => {
    await setLocale("en");
    submit.mockReset();
    submit.mockResolvedValue({ id: "planner-intake-1" } as SourceIntentEntry);
  });

  it("registers only a fresh approved projection item in PP3 intake", async () => {
    const user = userEvent.setup();
    renderWithProviders(<OwnerWork projection={fixture()} intakeEnabled />);

    await user.click(screen.getByRole("button", { name: "Add to Planner intake" }));

    expect(submit).toHaveBeenCalledWith({
      id: "intent-7", revision: 3, source_revision_id: "opaque-draft-revision-3", semantic_type: "review", status: "open",
      wanted_by_date: "2026-12-18", time_zone: "America/New_York", observed_at: "2026-12-11T11:55:00Z",
      owner_route: "/content?workIntentId=intent-7", completion_meaning: "Reviewed by the content owner",
    }, expect.stringMatching(/^portfolio-owner-work:/));
    expect(submit).toHaveBeenCalledTimes(1);
  });

  it("does not offer intake for a stale owner item", async () => {
    renderWithProviders(<OwnerWork projection={fixture("stale")} intakeEnabled />);
    expect(screen.queryByRole("button", { name: "Add to Planner intake" })).not.toBeInTheDocument();
    expect(submit).not.toHaveBeenCalled();
  });
});
