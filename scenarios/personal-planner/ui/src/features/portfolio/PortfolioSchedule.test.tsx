import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { refreshPortfolioSchedule, type PortfolioScheduleView } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { i18n, setLocale } from "../../i18n";
import { PortfolioSchedule } from "./PortfolioSchedule";

vi.mock("../../api/portfolioRead", () => ({ refreshPortfolioSchedule: vi.fn() }));

afterEach(() => { cleanup(); vi.clearAllMocks(); });

describe("PortfolioSchedule", () => {
  it("announces the initial loading state and marks the schedule surface busy", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockReturnValue(new Promise(() => {}));

    renderWithProviders(<PortfolioSchedule />);

    expect(screen.getByRole("status")).toHaveTextContent(i18n.t(strings.portfolioSchedule.loading));
    expect(screen.getByTestId("portfolio-schedule-surface")).toHaveAttribute("aria-busy", "true");
    expect(screen.getByTestId("portfolio-schedule-surface")).toHaveAttribute("data-experience-state", "loading");
  });

  it("keeps the saved schedule visible and labels it after a source outage", async () => {
    await setLocale("en");
    const view: PortfolioScheduleView = {
      observation: { state: "unavailable", checkedAt: "2026-12-10T12:05:00Z", freshness: "stale", availability: "unavailable", completeness: "unknown" },
      lastGood: {
        contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "sha256:schedule-1",
        observedAt: "2026-12-10T10:00:00Z", freshUntil: "2026-12-10T11:00:00Z", availability: "available", completeness: "complete",
        timezone: "America/New_York",
        events: [{ id: "synthetic-review", at: "2026-12-11T15:00:00-05:00", channel: "editorial", kind: "review", title: "Synthetic saved review", status: "planned", source: { id: "portfolio.operator-schedule" }, portfolioRef: { line: "O15", milestone: "M3" }, timeMeaning: "unspecified" }],
        roadmap: [], sources: [],
      },
    };
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(view);
    renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByRole("listitem")).toHaveTextContent("Synthetic saved review");
    expect(screen.getByRole("listitem")).toHaveTextContent("Portfolio line O15 · milestone M3");
    expect(screen.getByRole("listitem")).toHaveTextContent("portfolio.operator-schedule");
    await waitFor(() => expect(screen.getByText(i18n.t(strings.portfolioSchedule.states.unavailable))).toBeInTheDocument());
    expect(screen.getByText(/sha256:schedule-1/)).toBeInTheDocument();
  });

  it("shows current rejection diagnostics beside last-good schedule context without rendering unsafe values", async () => {
    await setLocale("en");
    const view: PortfolioScheduleView = {
      observation: { state: "partial", checkedAt: "2026-12-10T12:05:00Z", freshness: "fresh", availability: "available", completeness: "partial" },
      lastGood: {
        version: 2, revision: "saved-r1", timezone: "UTC", completeness: "complete",
        events: [{ id: "kept-event", at: "2026-12-11T15:00:00Z", channel: "review", kind: "review", title: "Last-good project context", status: "planned" }],
        roadmap: [],
      },
      current: {
        version: 2, revision: "partial-r2", timezone: "UTC", completeness: "partial", events: [], roadmap: [],
        rejections: [
          { id: "invalid-draft-7", sourceId: "portfolio.operator-schedule", field: "draft", status: "rejected", reason: "invalid-draft-path" },
          { id: "../private/path", sourceId: "portfolio.operator-schedule", field: "draft", status: "rejected", reason: "invalid-draft-path" },
          { id: null, sourceId: "secret-owner", field: "raw-path", status: "accepted", reason: "internal-error" },
        ],
      } as PortfolioScheduleView["current"],
    };
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(view);
    renderWithProviders(<PortfolioSchedule />);

    expect(await screen.findByText("Last-good project context")).toBeInTheDocument();
    const diagnostics = screen.getByRole("heading", { name: i18n.t(strings.portfolioSchedule.rejectionsTitle) });
    expect(diagnostics).toBeInTheDocument();
    const section = diagnostics.closest("section");
    expect(section).toHaveTextContent("portfolio.operator-schedule");
    expect(section).toHaveTextContent("draft details");
    expect(section).toHaveTextContent("draft details are invalid");
    expect(section).toHaveTextContent("invalid-draft-7");
    expect(section).not.toHaveTextContent("../private/path");
    expect(section).not.toHaveTextContent("secret-owner");
    expect(section).not.toHaveTextContent("internal-error");
    expect(screen.getByRole("alert")).toHaveTextContent(i18n.t(strings.portfolioSchedule.states.partial));
  });

  it("does not present an event with unspecified time meaning as a reserved time", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
      lastGood: {
        version: 2, timezone: "America/New_York",
        events: [{ id: "context-1", at: "2026-12-11T15:00:00-05:00", channel: "planning", kind: "review", title: "Unclassified project context", status: "open", timeMeaning: "unspecified" }],
        roadmap: [],
      },
    });

    renderWithProviders(<PortfolioSchedule />);
    const item = await screen.findByRole("listitem");
    expect(item).toHaveTextContent("Dec 11, 2026");
    expect(item).toHaveTextContent(i18n.t(strings.portfolioSchedule.unscheduledTimeNotice));
    expect(item).not.toHaveTextContent("3:00 PM");
  });

  it("retains an unknown event kind with a safe class and unresolved mapping note", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
      lastGood: {
        version: 2, timezone: "UTC",
        events: [{ id: "synthetic-deployment-kind-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "deployment", title: "Synthetic forward-compatibility fixture", status: "open", source: { id: "portfolio.operator-schedule" } }],
        roadmap: [],
      },
    });

    renderWithProviders(<PortfolioSchedule />);
    const item = await screen.findByRole("listitem");
    expect(item.querySelector(".portfolio-schedule-label")).toHaveClass("is-unclassified");
    expect(item).toHaveTextContent("Synthetic forward-compatibility fixture");
    expect(item).toHaveTextContent("planning");
    expect(item).toHaveTextContent("Source portfolio.operator-schedule");
    expect(item).toHaveTextContent(i18n.t(strings.portfolioSchedule.unclassifiedKind, { kind: "deployment" }));
  });

  it("renders all currently captured Portfolio event kinds as context, not reserved time", async () => {
    await setLocale("en");
    const kinds = ["seo", "publication", "production", "review", "commerce", "jobs"] as const;
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
      lastGood: {
        version: 2, timezone: "America/New_York",
        events: kinds.map((kind, index) => ({
          id: `captured-kind-${kind}`, at: `2026-12-${String(index + 11).padStart(2, "0")}T15:00:00Z`,
          channel: kind, kind, title: `Synthetic ${kind} context`, status: "open", timeMeaning: "unspecified" as const,
        })),
        roadmap: [],
      },
    });

    renderWithProviders(<PortfolioSchedule />);

    const items = await screen.findAllByRole("listitem");
    expect(items).toHaveLength(kinds.length);
    for (const kind of kinds) {
      const item = items.find((candidate) => candidate.textContent.includes(`Synthetic ${kind} context`));
      expect(item).toBeDefined();
      expect(item).toHaveTextContent(i18n.t(strings.portfolioSchedule.unscheduledTimeNotice));
      expect(item?.querySelector(".portfolio-schedule-label")).toHaveClass(`is-${kind}`);
    }
  });

  it("offers a read-only retry when the saved schedule is stale or unavailable", async () => {
    await setLocale("en");
    const view: PortfolioScheduleView = {
      observation: { state: "unavailable", checkedAt: "2026-12-10T12:05:00Z", freshness: "stale", availability: "unavailable", completeness: "unknown" },
      lastGood: {
        contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "sha256:schedule-1",
        observedAt: "2026-12-10T10:00:00Z", freshUntil: "2026-12-10T11:00:00Z", availability: "available", completeness: "complete",
        timezone: "America/New_York", events: [], roadmap: [], sources: [],
      },
    };
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue(view);
    const user = userEvent.setup();
    renderWithProviders(<PortfolioSchedule />);
    const retry = await screen.findByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) });
    await user.click(retry);
    expect(refreshPortfolioSchedule).toHaveBeenCalledTimes(2);
    expect(retry).toBeEnabled();
  });

  it("shows a request failure without a saved schedule and recovers on retry", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule)
      .mockRejectedValueOnce(new Error("synthetic transport outage"))
      .mockResolvedValueOnce({
        observation: { state: "fresh", freshness: "fresh", availability: "available", completeness: "complete" },
        lastGood: {
          contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "recovered-r1",
          availability: "available", completeness: "complete", timezone: "UTC",
          events: [{ id: "recovered-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Recovered synthetic schedule", status: "open" }], roadmap: [], sources: [],
        },
      });

    const user = userEvent.setup();
    renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.unavailable))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.portfolioSchedule.noLastGood))).toBeInTheDocument();
    const retry = screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) });
    await user.click(retry);
    expect(await screen.findByRole("listitem")).toHaveTextContent("Recovered synthetic schedule");
    expect(refreshPortfolioSchedule).toHaveBeenCalledTimes(2);
  });

  it("keeps and labels the last-good schedule after a background refetch fails", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule)
      .mockResolvedValueOnce({
        observation: { state: "fresh", checkedAt: "2026-12-10T12:00:00Z", freshness: "fresh", availability: "available", completeness: "complete" },
        lastGood: {
          contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "cached-r1",
          observedAt: "2026-12-10T11:00:00Z", availability: "available", completeness: "complete",
          timezone: "UTC", events: [{ id: "cached-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Last-good synthetic schedule", status: "open" }], roadmap: [], sources: [],
        },
      })
      .mockRejectedValueOnce(new Error("synthetic background transport outage"));

    const { queryClient } = renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByRole("listitem")).toHaveTextContent("Last-good synthetic schedule");
    expect(screen.getByText(i18n.t(strings.portfolioSchedule.states.fresh))).toBeInTheDocument();

    await act(async () => {
      await queryClient.refetchQueries({ queryKey: ["portfolio-schedule"] });
    });

    expect(refreshPortfolioSchedule).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("listitem")).toHaveTextContent("Last-good synthetic schedule");
    await waitFor(() => expect(screen.getByText(i18n.t(strings.portfolioSchedule.states.unavailable))).toBeInTheDocument());
    expect(screen.queryByText(i18n.t(strings.portfolioSchedule.states.fresh))).not.toBeInTheDocument();
    expect(screen.getByText(/cached-r1/)).toHaveTextContent(/stale/i);
    expect(screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) })).toBeEnabled();
    expect(refreshPortfolioSchedule).toHaveBeenCalledTimes(2);
  });

  it("labels legacy schedule freshness as unknown", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "legacy", freshness: "unknown", availability: "unknown", completeness: "unknown" },
      lastGood: { version: 1, timezone: "UTC", events: [], roadmap: [] },
    });
    renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.states.legacy))).toBeInTheDocument();
    await waitFor(() => expect(screen.getByText(i18n.t(strings.portfolioSchedule.emptySaved))).toBeInTheDocument());
  });

  it("shows partial schedule data when there is no complete saved baseline", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "partial", freshness: "fresh", availability: "available", completeness: "partial", sourceRevision: "partial-r1" },
      lastGood: null,
      current: { version: 2, revision: "partial-r1", observedAt: "2026-12-10T11:00:00Z", completeness: "partial", availability: "available", timezone: "UTC", events: [{ id: "partial-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Visible partial work", status: "open" }], roadmap: [], sources: [] },
    });
    renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByRole("listitem")).toHaveTextContent("Visible partial work");
    expect(screen.getAllByRole("note").some((note) => note.textContent === i18n.t(strings.portfolioSchedule.noCompleteSnapshot))).toBe(true);
  });

  it("does not treat an empty partial response as proof that no work exists", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "partial", freshness: "fresh", availability: "available", completeness: "partial", sourceRevision: "empty-partial-r1" },
      lastGood: null,
      current: { version: 2, revision: "empty-partial-r1", completeness: "partial", availability: "available", timezone: "UTC", events: [], roadmap: [], sources: [] },
    });

    renderWithProviders(<PortfolioSchedule />);

    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.emptyPartial))).toBeInTheDocument();
    expect(screen.getByTestId("portfolio-schedule-surface")).toHaveAttribute("data-experience-state", "partial");
    expect(screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) })).toBeEnabled();
  });

  it("labels an empty last-good snapshot as saved data during an outage", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "unavailable", freshness: "stale", availability: "unavailable", completeness: "unknown" },
      lastGood: { version: 2, revision: "empty-saved-r1", completeness: "complete", availability: "available", timezone: "UTC", events: [], roadmap: [], sources: [] },
    });

    renderWithProviders(<PortfolioSchedule />);

    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.emptySaved))).toBeInTheDocument();
    expect(screen.getByTestId("portfolio-schedule-surface")).toHaveAttribute("data-experience-state", "error");
    expect(screen.getByRole("button", { name: i18n.t(strings.portfolioSchedule.checkAgain) })).toBeEnabled();
  });

  it("keeps the saved schedule visible and labels an incompatible observation", async () => {
    await setLocale("en");
    vi.mocked(refreshPortfolioSchedule).mockResolvedValue({
      observation: { state: "incompatible", freshness: "stale", availability: "available", completeness: "unknown", error: "unsupported version" },
      lastGood: {
        contract: "portfolio.schedule", producer: "portfolio", version: 2, revision: "saved-r1",
        observedAt: "2026-12-10T10:00:00Z", availability: "available", completeness: "complete",
        timezone: "UTC", events: [{ id: "saved-1", at: "2026-12-11T15:00:00Z", channel: "planning", kind: "review", title: "Saved while source was compatible", status: "open" }], roadmap: [], sources: [],
      },
    });
    renderWithProviders(<PortfolioSchedule />);
    expect(await screen.findByText(i18n.t(strings.portfolioSchedule.states.incompatible))).toBeInTheDocument();
    expect(screen.getByRole("listitem")).toHaveTextContent("Saved while source was compatible");
    expect(screen.getByText(/saved-r1/)).toBeInTheDocument();
  });
});
