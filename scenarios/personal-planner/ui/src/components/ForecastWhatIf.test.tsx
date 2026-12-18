import { renderWithProviders } from "../test-utils";
import { create } from "@bufbuild/protobuf";
import { CommitmentOutlookSchema, ForecastSchema, ForecastWorkImpactSchema, InitiativeOutlookSchema } from "@vrooli/proto-types/personal-planner/v1/forecasts/forecasts_pb";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { previewForecastWhatIf, type ForecastWhatIfComparison } from "../api/forecasts";
import { ForecastWhatIf } from "./ForecastWhatIf";
import { strings } from "../consts/strings";
import { i18n, setLocale } from "../i18n";

vi.mock("../api/forecasts", () => ({ previewForecastWhatIf: vi.fn() }));

const copy = strings.forecastWhatIf;
const t = i18n.getFixedT("en");

const preview = vi.mocked(previewForecastWhatIf);
const scope = { localDate: "2026-12-02", timezone: "America/New_York", horizonDays: 28 };
const baseline = create(ForecastSchema, {
  horizonStart: "2026-12-02",
  horizonEnd: "2026-12-29",
  inputFingerprint: "accepted-1",
  centralFinish: "2026-12-08",
  availableMinutes: 600n,
  unresolvedWorkCount: 1n,
  freshness: "stale_inputs",
  commitmentOutlooks: [{ id: "promise-1", result: "Handoff report", promisedBoundary: "2026-12-09", forecastFinish: "2026-12-08", riskState: "on_track" }],
});
const comparison: ForecastWhatIfComparison = {
  baseline,
  scenario: create(ForecastSchema, {
    ...baseline,
    inputFingerprint: "draft",
    centralFinish: "2026-12-10",
    availableMinutes: 480n,
    unassignedWorkMinutes: 120n,
    blockedWorkCount: 1n,
    commitmentOutlooks: [create(CommitmentOutlookSchema, { id: "promise-1", result: "Handoff report", promisedBoundary: "2026-12-09", scenarioBoundary: "2026-12-12", forecastFinish: "2026-12-10", riskState: "unknown" })],
  }),
  workImpacts: [create(ForecastWorkImpactSchema, {
    workItemId: "task-1", title: "Draft the report",
    baselineEffortKnown: false, scenarioEffortKnown: true, scenarioRemainingMinutes: 40n,
    scenarioFinish: "2026-12-10", scenarioUnplacedMinutes: 15n,
  })],
};

const workTitle = "Draft the report";
const commitmentTitle = "Handoff report";
const fulfilledTitle = "Already finished";
const options = {
  workItems: [{ id: "task-1", title: workTitle }],
  commitments: [
    { id: "promise-1", result: commitmentTitle, state: "active" },
    { id: "closed", result: fulfilledTitle, state: "fulfilled" },
  ],
};

function select(control: string, option: string) {
  fireEvent.click(screen.getByRole("button", { name: control }));
  fireEvent.click(screen.getByRole("option", { name: option }));
}

function choose(mode: keyof typeof copy.changes) {
  select(t(copy.change), t(copy.changes[mode]));
}

function fill(name: string, value: string) {
  fireEvent.change(screen.getByLabelText(new RegExp(`^${name}`)), { target: { value } });
}

function compare() {
  fireEvent.click(screen.getByRole("button", { name: t(copy.preview) }));
}

describe("ForecastWhatIf", () => {
  beforeEach(async () => {
    await setLocale("en");
    preview.mockReset();
    preview.mockResolvedValue(comparison);
  });

  it("submits temporary work with the displayed scope using the keyboard", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ForecastWhatIf {...scope} />);
    expect(screen.getByText(t(copy.scope, { start: "Dec 2, 2026", end: "Dec 29, 2026", timezone: scope.timezone }))).toBeVisible();

    await user.tab();
    expect(screen.getByRole("button", { name: t(copy.change) })).toHaveFocus();
    await user.tab();
    expect(screen.getByRole("spinbutton", { name: t(copy.workMinutes) })).toHaveFocus();
    await user.keyboard("45{Enter}");

    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "addWork", value: { effortMinutes: 45 } } },
      expect.any(AbortSignal),
    );
    expect(await screen.findByText(t(copy.ready))).toBeVisible();
    expect(screen.getAllByRole("button").map((button) => button.getAttribute("type"))).toEqual(["button", "submit"]);
  });

  it("compares a remaining-effort revision, including zero", async () => {
    renderWithProviders(<ForecastWhatIf {...scope} {...options} />);
    choose("remainingEffort");
    select(t(copy.workItem), workTitle);
    fill(t(copy.remainingMinutes), "0");
    compare();

    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "remainingEffort", value: { workItemId: "task-1", remainingMinutes: 0 } } },
      expect.any(AbortSignal),
    );
    expect(await screen.findByText(t(copy.effortChange, { before: t(copy.unknown), after: "40 min" }))).toBeVisible();
  });

  it("compares initiative priorities and shows where the same four hours go", async () => {
    const initiativeCopy = strings.forecastInitiatives;
    const older = create(InitiativeOutlookSchema, { id: "older", title: "Older effort", throughDate: "2026-12-09", knownMinutes: 240n, coveredMinutes: 240n });
    const newer = create(InitiativeOutlookSchema, { id: "newer", title: "Newer effort", throughDate: "2026-12-09", knownMinutes: 240n, shortfallMinutes: 240n });
    const accepted = create(ForecastSchema, { ...baseline, unplacedWorkMinutes: 240n, initiativeOutlooks: [older, newer] });
    preview.mockResolvedValue({
      baseline: accepted,
      scenario: create(ForecastSchema, {
        ...accepted,
        initiativeOutlooks: [
          create(InitiativeOutlookSchema, { ...older, coveredMinutes: 0n, shortfallMinutes: 240n }),
          create(InitiativeOutlookSchema, { ...newer, coveredMinutes: 240n, shortfallMinutes: 0n }),
        ],
      }),
      workImpacts: [],
    });
    renderWithProviders(<ForecastWhatIf {...scope} currentForecast={accepted} />);
    choose("prioritizeInitiative");
    expect(screen.getByRole("button", { name: t(copy.preview) })).toBeDisabled();
    select(t(copy.initiative), newer.title);
    compare();
    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "prioritizeInitiative", value: { initiativeId: "newer" } } },
      expect.any(AbortSignal),
    );
    const result = within(await screen.findByRole("region", { name: t(copy.comparison) }));
    expect(result.getByRole("heading", { name: t(initiativeCopy.affected) })).toBeVisible();
    const displacedItem = result.getByText(older.title).closest("li");
    const beneficiaryItem = result.getByText(newer.title).closest("li");
    if (!displacedItem || !beneficiaryItem) throw new Error("Both impacted initiatives should be list items");
    const displaced = within(displacedItem);
    const beneficiary = within(beneficiaryItem);
    expect(displaced.getByText(t(initiativeCopy.coveredChange, { before: "240 min", after: "0 min" }))).toBeVisible();
    expect(displaced.getByText(t(initiativeCopy.shortfallChange, { before: "0 min", after: "240 min" }))).toBeVisible();
    expect(beneficiary.getByText(t(initiativeCopy.coveredChange, { before: "0 min", after: "240 min" }))).toBeVisible();
    expect(beneficiary.getByText(t(initiativeCopy.shortfallChange, { before: "240 min", after: "0 min" }))).toBeVisible();
    expect(beneficiary.getByText(t(initiativeCopy.through, { date: "Dec 9, 2026" }))).toBeVisible();
    expect(result.getAllByText(t(copy.sharedShortfall))).toHaveLength(2);
    expect(result.getAllByText("240 min")).toHaveLength(2);
    expect(result.queryByRole("button")).not.toBeInTheDocument();
  });

  it("explains why the priority comparison needs linked work", () => {
    renderWithProviders(<ForecastWhatIf {...scope} currentForecast={baseline} />);
    choose("prioritizeInitiative");
    expect(screen.getByText(t(copy.initiativesUnavailable))).toBeVisible();
    expect(screen.getByRole("button", { name: t(copy.initiative) })).toBeDisabled();
    expect(screen.getByRole("button", { name: t(copy.preview) })).toBeDisabled();
    expect(preview).not.toHaveBeenCalled();
  });

  it("shows changed work, the original promise, the draft target, and unknown and stale limits", async () => {
    renderWithProviders(<ForecastWhatIf {...scope} {...options} />);
    choose("moveTarget");
    fireEvent.click(screen.getByRole("button", { name: t(copy.commitment) }));
    expect(screen.queryByRole("option", { name: fulfilledTitle })).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("option", { name: commitmentTitle }));
    fill(t(copy.targetDate), "2026-12-12");
    compare();
    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "moveTarget", value: { commitmentId: "promise-1", boundary: "2026-12-12" } } },
      expect.any(AbortSignal),
    );

    const result = within(await screen.findByRole("region", { name: t(copy.comparison) }));
    expect(result.getByRole("heading", { name: t(copy.baseline) })).toBeVisible();
    expect(result.getByRole("heading", { name: t(copy.scenario) })).toBeVisible();
    expect(result.getByText(t(copy.promise, { date: "Dec 9, 2026" }))).toBeVisible();
    expect(result.getByText(t(copy.draftTarget, { date: "Dec 12, 2026" }))).toBeVisible();
    expect(result.getByText(t(copy.riskChange, { before: t(copy.risk.onTrack), after: t(copy.unknown) }))).toBeVisible();
    expect(result.getByText(t(copy.unplacedChange, { before: "0 min", after: "15 min" }))).toBeVisible();
    expect(result.getByText(t(copy.staleCalendar))).toBeVisible();
    expect(result.getByText(t(strings.workPrerequisites.blockedCount, { count: 1 }))).toBeVisible();
    expect(result.getAllByText(t(copy.unknownCoverage))).toHaveLength(2);
  });

  it("protects a civil day within the forecast horizon", async () => {
    renderWithProviders(<ForecastWhatIf {...scope} />);
    choose("protectDay");
    expect(screen.getByLabelText(new RegExp(`^${t(copy.day)}`))).toHaveAttribute("min", "2026-12-02");
    expect(screen.getByLabelText(new RegExp(`^${t(copy.day)}`))).toHaveAttribute("max", "2026-12-29");
    fill(t(copy.day), "2026-12-05");
    compare();
    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "protectDay", value: { localDate: "2026-12-05" } } },
      expect.any(AbortSignal),
    );
    expect(await screen.findByText(t(copy.ready))).toBeVisible();
  });

  it("validates a time window and lets the user end it at midnight", async () => {
    const user = userEvent.setup();
    renderWithProviders(<ForecastWhatIf {...scope} />);
    choose("availableHours");
    fill(t(copy.start), "18:30");
    compare();
    expect(screen.getByRole("alert")).toHaveTextContent(t(copy.invalidHours));
    expect(preview).not.toHaveBeenCalled();

    await user.click(screen.getByRole("checkbox", { name: t(copy.midnight) }));
    compare();
    expect(preview).toHaveBeenCalledExactlyOnceWith(
      { ...scope, change: { case: "availableHours", value: { localDate: "2026-12-02", startMinute: 1110, endMinute: 1440 } } },
      expect.any(AbortSignal),
    );
    expect(await screen.findByText(t(copy.ready))).toBeVisible();
  });

  it("drops a pending comparison on draft edits and labels a result after accepted inputs change", async () => {
    let finishFirst: (result: ForecastWhatIfComparison) => void = () => {};
    preview.mockImplementationOnce(() => new Promise((resolve) => { finishFirst = resolve; }));
    const { rerender } = renderWithProviders(<ForecastWhatIf {...scope} currentForecast={baseline} />);
    fill(t(copy.workMinutes), "45");
    compare();
    const firstSignal = preview.mock.calls[0]?.[1];
    expect(screen.getByRole("status")).toHaveTextContent(t(copy.loading));

    choose("protectDay");
    expect(firstSignal?.aborted).toBe(true);
    compare();
    expect(await screen.findByText(t(copy.ready))).toBeVisible();

    finishFirst({ ...comparison, scenario: create(ForecastSchema, { centralFinish: "2027-01-05" }) });
    await waitFor(() => expect(screen.queryByText(/Jan 5, 2027/)).not.toBeInTheDocument());
    rerender(<ForecastWhatIf {...scope} currentForecast={create(ForecastSchema, { ...baseline, inputFingerprint: "accepted-2" })} />);
    expect(screen.getByText(t(copy.inputsChanged))).toHaveAttribute("role", "status");
  });

  it("offers a retry after failure and disables comparison when no eligible subject exists", async () => {
    preview.mockRejectedValueOnce(new Error("unavailable"));
    renderWithProviders(<ForecastWhatIf {...scope} />);
    choose("moveTarget");
    expect(screen.getByText(t(copy.commitmentsUnavailable))).toHaveAttribute("role", "status");
    expect(screen.getByRole("button", { name: t(copy.preview) })).toBeDisabled();

    choose("addWork");
    fill(t(copy.workMinutes), "25");
    compare();
    expect(await screen.findByRole("alert")).toHaveTextContent(t(copy.failed));
    compare();
    expect(await screen.findByText(t(copy.ready))).toBeVisible();
  });
});
