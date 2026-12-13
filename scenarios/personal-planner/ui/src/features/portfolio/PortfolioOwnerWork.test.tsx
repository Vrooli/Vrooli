import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { PortfolioOwnerWork } from "./PortfolioOwnerWork";

describe("PortfolioOwnerWork", () => {
  it("keeps a last-good owner item visible and stale when its source is unavailable", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "available", completeness: "partial",
      sourceStates: [{
        sourceId: "content-desk", sourceRevision: "17", availability: "unavailable",
        completeness: "complete", freshness: "stale", readiness: "unavailable: transport-down",
      }],
      items: [{
        id: "content-desk:intent-review-7", sourceId: "content-desk", sourceItemId: "intent-review-7",
        revision: 2, sourceRevision: "17", sourceFreshness: "stale", sourceCompleteness: "complete",
        ownerLifecycle: "open", workIntent: { semanticType: "review", status: "open" },
        eventTime: { value: "2026-12-15", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
        ownerRoute: "/content?workIntentId=intent-review-7",
        ownerMetadata: { draftId: "draft-7", completionMeaning: "reviewed", observedAt: "2026-12-10T09:00:00Z", privacyClass: "internal_project_metadata" },
        portfolioRef: { line: "O15", milestone: "M3" },
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" },
        outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    const listItems = screen.getAllByRole("listitem");
    const source = listItems[0];
    expect(source).toHaveTextContent("availability unavailable");
    expect(source).toHaveTextContent("freshness stale");
    expect(source).toHaveTextContent("unavailable: transport-down");

    const item = listItems[1];
    expect(item).toHaveTextContent("content-desk item intent-review-7 · item revision 2");
    expect(item).toHaveTextContent("Owner source freshness: stale · completeness: complete");
    expect(item).toHaveTextContent("Category identity: content-desk / review");
    expect(item).toHaveTextContent("Owner link unavailable here");
    expect(item).toHaveTextContent("Effort: unknown");
    expect(item).toHaveTextContent("Dependencies: unknown");
    expect(item).toHaveTextContent("2026-12-15");
    expect(item).toHaveTextContent("Owner context: reviewed");
    expect(item).not.toHaveTextContent("Portfolio line O15");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("shows owner state, temporal meaning, and separate allocation/provider/outcome facts read-only", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, producer: "portfolio", availability: "available",
      revision: "sha256:owner-work-1", observedAt: "2026-12-10T09:00:00Z",
      sourceStates: [
        { sourceId: "content-desk", contract: "marketing.work-intent", version: 1, sourceRevision: "17", observedAt: "2026-12-10T09:00:00Z", availability: "available", completeness: "complete", freshness: "fresh" },
        { sourceId: "seo-optimizer", availability: "unavailable", completeness: "unknown", freshness: "unknown", readiness: "trusted-reader-not-configured" },
      ],
      items: [{
        id: "content-desk:intent-review-7", sourceId: "content-desk", sourceItemId: "intent-review-7", revision: 2,
        sourceRevisionId: "revision-99", sourceRevision: "17", sourceObservedAt: "2026-12-10T09:00:00Z",
        sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
        workIntent: { semanticType: "review", status: "open" },
        eventTime: { value: "2026-12-15", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
        ownerRoute: "/content?workIntentId=intent-review-7",
        ownerMetadata: { draftId: "draft-7", completionMeaning: "reviewed", observedAt: "2026-12-10T09:00:00Z", privacyClass: "internal_project_metadata" },
        portfolioRef: { line: "O15", milestone: "M3" },
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" },
        outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    expect(screen.getByRole("heading", { level: 3, name: i18n.t(strings.portfolioOwnerWork.title) })).toBeInTheDocument();
    const listItems = screen.getAllByRole("listitem");
    expect(listItems[1]).toHaveTextContent("seo-optimizer");
    expect(listItems[1]).toHaveTextContent("availability unavailable");
    expect(listItems[1]).toHaveTextContent("trusted-reader-not-configured");
    const item = listItems[2];
    if (!item) throw new Error("owner work item was not rendered");
    expect(item).toHaveTextContent("content-desk item intent-review-7 · item revision 2");
    expect(Array.from(item.querySelectorAll("dt")).map((term) => term.textContent)).toEqual([
      i18n.t(strings.portfolioOwnerWork.provider),
      i18n.t(strings.portfolioOwnerWork.acceptedAllocation),
      i18n.t(strings.portfolioOwnerWork.outcome),
    ]);
    expect(item).toHaveTextContent("wanted-by");
    expect(item).toHaveTextContent("2026-12-15");
    expect(item).toHaveTextContent("source item revision ID revision-99");
    expect(item).toHaveTextContent("Owner item updated");
    expect(item).toHaveTextContent("Owner lifecycle: open");
    expect(item).toHaveTextContent("Owner source freshness: fresh · completeness: complete");
    expect(item).toHaveTextContent("America/New_York");
    expect(item).not.toHaveTextContent("Portfolio line O15");
    expect(item).toHaveTextContent("Owner context: reviewed");
    expect(item).toHaveTextContent("Effort: unknown");
    expect(item).toHaveTextContent("Dependencies: unknown");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("renders one calendar-ready Content Desk fact with its approved stable-ID detail route", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "available", completeness: "complete",
      sourceStates: [{ sourceId: "content-desk", sourceRevision: "17", availability: "available", completeness: "complete", freshness: "fresh" }],
      items: [{
        id: "content-desk:intent-review-7", sourceId: "content-desk", sourceItemId: "intent-review-7", revision: 2,
        sourceRevisionId: "revision-99", sourceRevision: "17", sourceFreshness: "fresh", sourceCompleteness: "complete",
        ownerLifecycle: "open", workIntent: { semanticType: "review", status: "open" },
        eventTime: { value: "2026-12-15", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
        ownerRoute: "http://127.0.0.1:21700/content?workIntentId=intent-review-7", ownerRouteState: "available",
        ownerMetadata: { draftId: "draft-7", completionMeaning: "reviewed", observedAt: "2026-12-10T09:00:00Z", privacyClass: "internal_project_metadata" },
        effort: { state: "unknown" }, dependencies: { state: "unknown" },
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" }, outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    const item = screen.getAllByRole("listitem")[1];
    expect(item).toHaveTextContent("content-desk item intent-review-7 · item revision 2");
    expect(item).toHaveTextContent("Category identity: content-desk / review");
    expect(item).toHaveTextContent("2026-12-15");
    expect(item).toHaveTextContent("wanted-by");
    expect(item).toHaveTextContent("America/New_York");
    expect(item).toHaveTextContent("Owner context: reviewed");
    expect(item).toHaveTextContent("Owner source freshness: fresh · completeness: complete");
    expect(item).toHaveTextContent("Effort: unknown");
    expect(item).toHaveTextContent("Dependencies: unknown");
    expect(screen.getByRole("link", { name: "Open owner item" })).toHaveAttribute(
      "href", "http://127.0.0.1:21700/content?workIntentId=intent-review-7",
    );
  });

  it("renders explicitly supplied effort and dependencies as read-only source facts", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "available", sourceStates: [],
      items: [{
        id: "synthetic:task-1", sourceId: "synthetic-owner", sourceItemId: "task-1", revision: 1,
        sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
        workIntent: { semanticType: "research", status: "open" },
        eventTime: { value: "2026-12-15", meaning: "wanted-by", precision: "date" },
        ownerRoute: "/items/task-1", effort: { state: "known", minutes: 45 },
        dependencies: { state: "known", items: ["task-0"] },
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" },
        outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    const item = screen.getAllByRole("listitem")[0];
    expect(item).toHaveTextContent("Effort: 45 minutes");
    expect(item).toHaveTextContent("Dependencies: task-0");
    expect(item).toHaveTextContent("Owner link unavailable here");
  });

  it("renders approved SEO context and only its producer-resolved local detail route", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "available", sourceStates: [],
      items: [{
        id: "seo-optimizer:seo-verify-4", sourceId: "seo-optimizer", sourceItemId: "seo-verify-4", revision: 1,
        sourceFreshness: "stale", sourceCompleteness: "partial", ownerLifecycle: "proposed",
        workIntent: { semanticType: "verification", status: "proposed" },
        eventTime: { value: "2026-12-08", meaning: "wanted-by", precision: "date", timeZone: "America/New_York" },
        ownerRoute: "http://127.0.0.1:21478/work/seo-verify-4?snapshot_revision=6", ownerRouteState: "available",
        ownerContext: "Verify canonical metadata", ownerUpdatedAt: "2026-12-08T12:00:00Z", privacyClass: "internal_project_metadata",
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" },
        outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    const item = screen.getAllByRole("listitem")[0];
    expect(item).toHaveTextContent("Owner source freshness: stale · completeness: partial");
    expect(item).toHaveTextContent("Owner context: Verify canonical metadata");
    const link = screen.getByRole("link", { name: "Open owner item" });
    expect(link).toHaveAttribute("href", "http://127.0.0.1:21478/work/seo-verify-4?snapshot_revision=6");
    expect(link).toHaveAttribute("rel", "noopener noreferrer");
    expect(item).toHaveTextContent("Accepted Planner allocation state");
    expect(item).toHaveTextContent("not-represented-by-source");
  });

  it("does not expose an unapproved context or unsafe owner route", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "available", sourceStates: [],
      items: [{
        id: "seo-optimizer:seo-verify-4", sourceId: "seo-optimizer", sourceItemId: "seo-verify-4", revision: 1,
        sourceFreshness: "fresh", sourceCompleteness: "complete", ownerLifecycle: "open",
        workIntent: { semanticType: "verification", status: "open" },
        eventTime: { value: null, meaning: "unspecified", precision: "unspecified" },
        ownerRoute: "javascript:alert(1)", ownerContext: "unapproved evidence", privacyClass: "private_evidence",
        provider: { state: "not-represented-by-source" },
        acceptedAllocation: { state: "not-represented-by-source" },
        outcome: { state: "not-represented-by-source" },
      }],
    }} />);

    const item = screen.getAllByRole("listitem")[0];
    expect(item).toHaveTextContent("Owner link unavailable here");
    expect(item).not.toHaveTextContent("unapproved evidence");
    expect(screen.queryByRole("link")).not.toBeInTheDocument();
  });

  it("does not treat missing source states as successful empty coverage", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork projection={{
      contract: "portfolio.owner-work", version: 1, availability: "unknown", sourceStates: [], items: [],
    }} />);
    const notes = screen.getAllByRole("note");
    expect(notes).toHaveLength(2);
    expect(notes[0]).toHaveTextContent(i18n.t(strings.portfolioOwnerWork.noSourceStates));
    expect(notes[1]).toHaveTextContent(i18n.t(strings.portfolioOwnerWork.noItems));
  });

  it("labels an omitted optional projection as unknown coverage", async () => {
    await setLocale("en");
    renderWithProviders(<PortfolioOwnerWork />);
    expect(screen.getByRole("note")).toHaveTextContent(i18n.t(strings.portfolioOwnerWork.notProvided));
  });
});
