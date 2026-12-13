import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expectNoA11yViolations, renderWithProviders } from "../../test-utils";
import { refreshPortfolioSchedule, type PortfolioScheduleView } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { PortfolioSchedule } from "./PortfolioSchedule";

vi.mock("../../api/portfolioRead", () => ({ refreshPortfolioSchedule: vi.fn() }));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

function scheduleView(state: "stale" | "partial", revision: string): PortfolioScheduleView {
  const schedule = {
    contract: "portfolio.schedule", producer: "portfolio", version: 2, revision,
    observedAt: "2026-12-10T10:00:00Z", freshUntil: "2026-12-10T11:00:00Z",
    availability: "available", completeness: state === "partial" ? "partial" : "complete",
    timezone: "UTC",
    events: [{ id: `synthetic-${revision}`, at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Synthetic schedule item", status: "open", timeMeaning: "unspecified" as const }],
    roadmap: [],
  };
  if (state === "partial") {
    return {
      observation: { state, freshness: "fresh", availability: "available", completeness: "partial", sourceRevision: revision },
      lastGood: null,
      current: schedule,
    };
  }
  return {
    observation: { state, checkedAt: "2026-12-10T12:00:00Z", freshness: "stale", availability: "unavailable", completeness: "unknown" },
    lastGood: schedule,
  };
}

describe("PortfolioSchedule accessibility", () => {
  it("keeps stale last-good schedule semantics accessible", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(scheduleView("stale", "stale-r1"));
    const { container } = renderWithProviders(<PortfolioSchedule />);

    expect(await screen.findByRole("listitem")).toHaveTextContent("Synthetic schedule item");
    expect(screen.getByRole("alert")).toHaveTextContent(i18n.t(strings.portfolioSchedule.states.stale));
    expect(screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) })).toBeEnabled();
    await expectNoA11yViolations(container);
  });

  it("keeps partial schedule data and its completeness note accessible", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(scheduleView("partial", "partial-r1"));
    const { container } = renderWithProviders(<PortfolioSchedule />);

    expect(await screen.findByRole("listitem")).toHaveTextContent("Synthetic schedule item");
    expect(screen.getByText(i18n.t(strings.portfolioSchedule.noCompleteSnapshot))).toHaveAttribute("role", "note");
    await expectNoA11yViolations(container);
  });

  it("announces unavailable data and supports keyboard retry into recovery", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule)
      .mockRejectedValueOnce(new Error("synthetic transport outage"))
      .mockResolvedValueOnce({
        observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
        lastGood: {
          contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "recovered-r1",
          availability: "available", completeness: "complete", timezone: "UTC",
          events: [{ id: "recovered-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Recovered synthetic schedule", status: "open", timeMeaning: "unspecified" }],
          roadmap: [],
        },
      });

    const user = userEvent.setup();
    const { container } = renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.unavailable))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioSchedule.noLastGood))).toHaveAttribute("role", "status");
    await expectNoA11yViolations(container);

    const retry = screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) });
    await user.tab();
    expect(retry).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(await screen.findByRole("listitem")).toHaveTextContent("Recovered synthetic schedule");
    await waitFor(() => expect(screen.getByText(i18n.t(strings.portfolioSchedule.states.fresh))).toBeInTheDocument());
    await expectNoA11yViolations(container);
  });
});
