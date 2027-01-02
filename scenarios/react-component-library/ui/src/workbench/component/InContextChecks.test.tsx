import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { setLocale } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { summarizeExperience } from "../experienceSummary";
import type { ContextCheckRow } from "./contextChecks";
import { UNCHECKED_ROLLUP, type FixtureRollup } from "./fixtureEvidence";
import { InContextChecksPanel, type ChecksPanelProps } from "./InContextChecks";

function row(
  id: string,
  verdict: ContextCheckRow["verdict"],
  group: ContextCheckRow["group"] = "fit",
): ContextCheckRow {
  return {
    id,
    label: `${id} measurement`,
    detail: `${id} detail`,
    verdict,
    scored: group !== "info" && group !== "human",
    group,
  };
}

const checkedRollup: FixtureRollup = {
  checked: true,
  currency: "current",
  reportId: "report-1",
  testedAt: new Date("2026-11-26T10:00:00Z"),
  stories: { default: "pass", compact: "fail", loading: "warn" },
  counts: { pass: 1, warn: 1, fail: 1, na: 0, unmeasured: 0 },
  total: 3,
  notInRun: [],
  responsive: {},
  stress: {},
  squeeze: {},
  alias: {},
};

function renderPanel(overrides: Partial<ChecksPanelProps> = {}) {
  const props: ChecksPanelProps = {
    rows: [],
    rollup: UNCHECKED_ROLLUP,
    fixtureNames: { default: "Default", compact: "Compact", loading: "Loading" },
    contract: summarizeExperience(undefined),
    runningTests: false,
    ...overrides,
  };
  renderWithProviders(<InContextChecksPanel {...props} />, { withoutRouter: true });
  return props;
}

describe("InContextChecksPanel", () => {
  beforeEach(async () => {
    await setLocale("en");
  });

  it("lists what the last test read at narrower widths in its own group, apart from the live fit rows", () => {
    renderPanel({
      rows: [row("size", "pass"), row("width-320-clip", "fail", "responsive")],
    });
    const group = screen.getByRole("region", { name: /At narrower widths/ });
    expect(group).toHaveTextContent("width-320-clip measurement");
    const live = screen.getByRole("region", { name: "This fixture" });
    expect(live).not.toHaveTextContent("width-320-clip");
  });

  it("explains that measurements are pending when this fixture has no rows", () => {
    renderPanel();

    expect(screen.getByTestId("checks-empty")).toBeInTheDocument();
    // The component scope still answers, even before the live frame reports.
    expect(screen.getByTestId("fixture-rollup")).toBeInTheDocument();
  });

  it("keeps the component lead visible and puts page health and the contract behind one disclosure", () => {
    renderPanel({
      rows: [
        row("size", "pass", "fit"),
        row("slot", "warn", "placement"),
        row("overflow", "fail", "page"),
        row("squint", "unmeasured", "human"),
      ],
    });

    expect(screen.getByRole("heading", { name: "This fixture" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "All fixtures" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Placement" })).toBeInTheDocument();
    const disclosure = document.querySelector(".ic-secondary");
    expect(disclosure).not.toHaveAttribute("open");
    // One count, the page rows that need attention.
    expect(screen.getByText(/Page & evidence · 1 issue/)).toBeInTheDocument();

    fireEvent.click(screen.getByText(/Page & evidence/));
    expect(disclosure).toHaveAttribute("open");
    expect(screen.getByRole("heading", { name: "Page" })).toBeInTheDocument();
    expect(screen.getByRole("heading", { name: "Human" })).toBeInTheDocument();
    expect(screen.queryByRole("heading", { name: "Evidence" })).not.toBeInTheDocument();
  });

  it("badges each verdict from the one vocabulary, with n/a apart from N/M", () => {
    renderPanel({
      rows: [
        row("layout", "pass"),
        row("compatibility", "fail"),
        row("contrast", "warn"),
        row("touch", "unmeasured"),
        row("clip", "na"),
      ],
    });

    const checks = [...document.querySelectorAll<HTMLElement>(".ic-check")];
    expect(checks.map((check) => check.className)).toEqual([
      "ic-check is-pass",
      "ic-check is-fail",
      "ic-check is-warn",
      "ic-check is-unmeasured",
      "ic-check is-na",
    ]);
    expect([...document.querySelectorAll(".ic-check-verdict")].map((el) => el.textContent)).toEqual(
      ["Pass", "Fail", "Warn", "N/M", "n/a"],
    );
    expect(screen.getByTestId("checks-note")).toHaveTextContent("N/M means a check did not run");
  });

  it("only explains N/M when something did not run", () => {
    renderPanel({ rows: [row("size", "pass"), row("clip", "na")] });
    expect(screen.queryByTestId("checks-note")).not.toBeInTheDocument();
  });

  it("renders type as a footnote, not a scored row", () => {
    renderPanel({ rows: [row("size", "pass"), row("type", "unmeasured", "info")] });

    expect(document.querySelectorAll(".ic-check")).toHaveLength(1);
    expect(document.querySelector(".ic-type-note")).toHaveTextContent("type detail");
  });

  it("separates the all-fixtures rollup from this fixture and names what did not pass", () => {
    const onSelectFixture = vi.fn();
    renderPanel({ rows: [row("size", "pass")], rollup: checkedRollup, onSelectFixture });

    expect(screen.getByTestId("fixture-rollup")).toHaveTextContent("1/3 pass · 1 warn · 1 fail");
    const list = screen.getByTestId("fixture-rollup-list");
    expect(list).toHaveTextContent("Compact");
    expect(list).toHaveTextContent("Loading");
    expect(list).not.toHaveTextContent("Default");
    // The verdict is part of the name, so colour is never the only signal.
    expect(list).toHaveTextContent("Compact Fail");
    expect(list).toHaveTextContent("Loading Warn");
    fireEvent.click(screen.getByRole("button", { name: "Compact Fail" }));
    expect(onSelectFixture).toHaveBeenCalledWith("compact");
  });

  it("says how many fixtures the last run did not cover, singular and plural", () => {
    const missing = (count: number) => ({
      ...checkedRollup,
      notInRun: Array.from({ length: count }, (_, index) => `added-${index}`),
    });
    renderPanel({ rows: [row("size", "pass")], rollup: missing(1) });
    expect(screen.getByTestId("fixture-rollup")).toHaveTextContent("1 fixture not in last run");
    cleanup();
    renderPanel({ rows: [row("size", "pass")], rollup: missing(2) });
    expect(screen.getByTestId("fixture-rollup")).toHaveTextContent("2 fixtures not in last run");
  });

  it("offers Run tests only when no report has checked the fixtures yet", () => {
    const onRunTests = vi.fn();
    renderPanel({ rows: [row("size", "pass")], onRunTests });

    expect(screen.getByTestId("fixture-rollup")).toHaveTextContent("Not checked yet.");
    fireEvent.click(screen.getByRole("button", { name: "Run tests →" }));
    expect(onRunTests).toHaveBeenCalledOnce();
  });

  it("reports the long-unbroken-text reading in its own group and names the fixtures that break", () => {
    const onSelectFixture = vi.fn();
    renderPanel({
      rows: [row("size", "pass"), row("stress-clip", "fail", "stress")],
      rollup: {
        ...checkedRollup,
        stress: {
          compact: { verdict: "fail", checks: [] },
          default: { verdict: "pass", checks: [] },
        },
      },
      onSelectFixture,
    });
    expect(screen.getByRole("region", { name: /With long unbroken text/ })).toBeInTheDocument();
    expect(screen.getByTestId("fixture-stress")).toHaveTextContent("Long unbroken text: 1/2 pass");
    const list = screen.getByTestId("fixture-stress-list");
    fireEvent.click(within(list).getByRole("button", { name: /Compact/ }));
    expect(onSelectFixture).toHaveBeenCalledWith("compact");
  });

  it("reports the half-width-row reading in its own group and names the fixtures that split words", () => {
    const onSelectFixture = vi.fn();
    renderPanel({
      rows: [row("size", "pass"), row("squeeze-words", "fail", "squeeze")],
      rollup: {
        ...checkedRollup,
        squeeze: {
          compact: { verdict: "fail", checks: [] },
          default: { verdict: "pass", checks: [] },
        },
      },
      onSelectFixture,
    });
    expect(screen.getByRole("region", { name: /In a half-width row/ })).toBeInTheDocument();
    expect(screen.getByTestId("fixture-squeeze")).toHaveTextContent(
      "In a row that gives it half its width: 1/2 pass",
    );
    const list = screen.getByTestId("fixture-squeeze-list");
    fireEvent.click(within(list).getByRole("button", { name: /Compact/ }));
    expect(onSelectFixture).toHaveBeenCalledWith("compact");
  });

  it("reports the claimed-same options in their own group and names the story whose claim failed", () => {
    const onSelectFixture = vi.fn();
    const claim = { prop: "tone", option: "primary", sameAs: "default" };
    renderPanel({
      rows: [row("size", "pass"), row("alias-tone-primary", "fail", "alias")],
      rollup: {
        ...checkedRollup,
        alias: {
          compact: [
            { ...claim, verdict: "fail", reason: "draws-differently" },
            { ...claim, option: "quiet", verdict: "pass", reason: "" },
          ],
        },
      },
      onSelectFixture,
    });
    expect(
      screen.getByRole("region", { name: /Options claimed to be the same/ }),
    ).toBeInTheDocument();
    expect(screen.getByTestId("fixture-alias")).toHaveTextContent(
      "Claimed-same options: 1 held · 1 contradicted",
    );
    fireEvent.click(
      within(screen.getByTestId("fixture-alias-list")).getByRole("button", { name: /Compact/ }),
    );
    expect(onSelectFixture).toHaveBeenCalledWith("compact");
  });

  it("offers Run tests again when the checked report is out of date", () => {
    const onRunTests = vi.fn();
    renderPanel({
      rows: [row("size", "pass")],
      rollup: { ...checkedRollup, currency: "stale" },
      onRunTests,
    });
    expect(screen.getByTestId("fixture-rollup")).toHaveTextContent(
      "out of date, run the tests again",
    );
    fireEvent.click(screen.getByRole("button", { name: "Run tests →" }));
    expect(onRunTests).toHaveBeenCalledOnce();
  });

  it("does not offer Run tests once the rollup exists, and has no fake Retry or Run evidence", () => {
    renderPanel({
      rows: [row("size", "pass")],
      rollup: checkedRollup,
      onRunTests: vi.fn(),
    });
    expect(screen.queryByRole("button", { name: /Run tests/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Retry/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: /Run evidence/ })).not.toBeInTheDocument();
  });

  it("says where page health lives in Fixtures instead of implying it was checked", () => {
    const onOpenContext = vi.fn();
    renderPanel({ rows: [row("size", "pass")], variant: "fixture", onOpenContext });

    const link = screen.getByRole("button", { name: "Page health is checked in In context →" });
    fireEvent.click(link);
    expect(onOpenContext).toHaveBeenCalledOnce();
    expect(screen.queryByRole("heading", { name: "Page" })).not.toBeInTheDocument();
  });

  it("states the contract as one secondary line with a View captures link", () => {
    const onViewCaptures = vi.fn();
    renderPanel({
      rows: [row("size", "pass")],
      contract: summarizeExperience({
        componentId: "c",
        libraryId: "lib:Card",
        version: "1.3.0",
        contractId: "card",
        title: "Card",
        purpose: "",
        states: [{ id: "default", exampleName: "default", description: "" }],
        claims: [],
        evidence: [
          {
            claimId: "present",
            verdict: "passed",
            stateId: "default",
            exampleName: "default",
            captureRef: "",
            checkedAt: "2026-11-25T10:00:00Z",
            message: "",
            viewport: "phone",
            viewportWidth: 390,
            viewportHeight: 844,
            capturedVersion: "1.3.0",
          },
        ],
        evidenceStatus: "covered",
        evidenceMessage: "",
      }),
      onViewCaptures,
    });

    expect(screen.getByTestId("contract-line")).toHaveTextContent(
      "Contract: all states covered · captured on v1.3.0",
    );
    fireEvent.click(screen.getByRole("button", { name: "View captures →" }));
    expect(onViewCaptures).toHaveBeenCalledOnce();
  });

  it("offers no captures link when there is no contract", () => {
    renderPanel({ rows: [row("size", "pass")], onViewCaptures: vi.fn() });
    expect(screen.getByTestId("contract-line")).toHaveTextContent("No experience contract");
    expect(screen.queryByRole("button", { name: "View captures →" })).not.toBeInTheDocument();
  });
});
