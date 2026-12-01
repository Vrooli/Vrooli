import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { i18n, setLocale } from "../../i18n";
import { strings } from "../../consts/strings.generated";
import { renderWithProviders } from "../../test-utils";
import type { ComponentBundle } from "../data";

const api = vi.hoisted(() => ({ runComponentTest: vi.fn(), getComponentTestReport: vi.fn() }));

vi.mock("../../api/componentTests", () => ({
  runComponentTest: api.runComponentTest,
  getComponentTestReport: api.getComponentTestReport,
}));

import { AssetDataDrawer } from "./AssetDataDrawer";

function bundle(reports: ComponentBundle["testReports"]): ComponentBundle {
  return {
    asset: {
      id: "asset-1",
      libraryId: "react-component-library:Button/2",
      catalogId: "controls.button",
      slug: "button",
      displayName: "Button",
      latestVersion: "2.1.0",
      version: "2.1.0",
      draftVersion: "",
      sourcePath: "components/Button/versions/2.1.0/Button.tsx",
      manifestPath: "components/Button/component.json",
      dependencies: [],
      tags: [],
      designStyles: [],
    },
    versions: [],
    stories: [],
    testReports: reports,
    partial: [],
  } as unknown as ComponentBundle;
}

beforeEach(async () => {
  await setLocale("en");
  api.runComponentTest.mockResolvedValue({
    report: { id: "report-new", verdict: "passed", results: [] },
    reused: false,
  });
  api.getComponentTestReport.mockResolvedValue(undefined);
});

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe("AssetDataDrawer test evidence", () => {
  it("renders the stored report history with stage results", () => {
    const reports = [
      {
        id: "report-failed-2026",
        verdict: "failed",
        createdAt: "2026-11-20T12:00:00Z",
        results: [{ stage: "contract", subject: "Button@2.1.0", verdict: "failed" }],
      },
      {
        id: "report-passed-2026",
        verdict: "passed",
        createdAt: "2026-11-19T12:00:00Z",
        results: [{ stage: "preview", subject: "Button@2.1.0", verdict: "passed" }],
      },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    expect(screen.getByText(/report-faile/)).toBeInTheDocument();
    expect(screen.getByText(/report-faile/).nextSibling).toHaveTextContent("Fail");
    expect(screen.getByText(/report-passe/)).toBeInTheDocument();
    expect(screen.getByText(/^contract$/)).toBeInTheDocument();
    expect(screen.getByText(/^preview$/)).toBeInTheDocument();
  });

  const ALIAS = { prop: "tone", option: "primary", sameAs: "default" };
  const env = { theme: "light", dir: "ltr", motion: "reduce", textScale: 1 };

  /** A stored fixture row the way the backend persists it: its checks and the verdict it decided over them. */
  const fixtureRow = (
    subject: string,
    checks: Record<string, string>,
    verdict: string | null,
    environment?: Record<string, unknown>,
    reading = "natural",
  ) => ({
    stage: "fixture_checks",
    subject,
    verdict: verdict === "fail" ? "failed" : "passed",
    evidence: [
      {
        kind: "fixture-checks",
        json: JSON.stringify({
          fixtureChecks: {
            schema: "rcl-fixture-checks/v2",
            reading,
            subject: { width: 10, height: 10 },
            typography: null,
            checks: Object.entries(checks).map(([id, value]) => ({ id, verdict: value })),
            ...(verdict ? { verdict } : {}),
            ...(environment ? { environment } : {}),
          },
        }),
      },
    ],
  });

  it("lists each stage once with its verdict counts, however many fixtures it covers", () => {
    const results = [
      fixtureRow("a", { clip: "pass" }, "pass"),
      fixtureRow("b", { clip: "pass" }, "pass"),
      fixtureRow("c", { clip: "fail" }, "fail"),
    ];
    const reports = [
      { id: "report-fixtures", verdict: "failed", createdAt: "2026-11-20T12:00:00Z", results },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    expect(screen.getAllByText(/^fixture_checks$/)).toHaveLength(1);
    expect(screen.getByText(/^1 fail · 2 pass$/)).toBeInTheDocument();
  });

  it("never files a warning or a missing measurement under pass, and says when a report is out of date", () => {
    const results = [
      fixtureRow("warned", { touch: "warn", size: "pass" }, "warn"),
      fixtureRow("partial", { size: "pass", contrast: "unmeasured" }, "unmeasured"),
      fixtureRow("old", { size: "pass" }, null),
      fixtureRow("clean", { size: "pass" }, "pass"),
    ];
    const reports = [
      {
        id: "report-stale",
        verdict: "passed",
        createdAt: "2026-11-20T12:00:00Z",
        current: false,
        staleReason: "REPORT_STALE_REASON_SOURCE_CHANGED",
        results,
      },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    expect(screen.getByText(/^fixture_checks$/).parentElement).toHaveTextContent(
      "1 warn · 2 N/M · 1 pass",
    );
    expect(screen.getByTestId("report-currency")).toHaveTextContent(
      "out of date: the component changed since this run",
    );
  });

  it("counts a fixture's width readings apart from its natural-size reading", () => {
    const row = (subject: string, verdict: string, width?: number) =>
      fixtureRow(
        subject,
        { clip: verdict === "passed" ? "pass" : "fail" },
        verdict === "passed" ? "pass" : "fail",
        width ? { theme: "light", dir: "ltr", motion: "reduce", textScale: 1, width } : undefined,
        width ? "width" : "natural",
      );
    const results = [
      row("a", "passed"),
      row("a", "passed", 320),
      row("a", "failed", 390),
      row("b", "passed"),
      row("b", "passed", 320),
      row("b", "passed", 390),
    ];
    const reports = [
      { id: "report-widths", verdict: "failed", createdAt: "2026-11-20T12:00:00Z", results },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    expect(screen.getByText(/^fixture_checks$/).parentElement).toHaveTextContent("2 pass");
    expect(screen.getByText(/^fixture_checks · 320px$/).parentElement).toHaveTextContent("2 pass");
    expect(screen.getByText(/^fixture_checks · 390px$/).parentElement).toHaveTextContent(
      "1 fail · 1 pass",
    );
  });

  it("counts a stress, squeezed or alias reading apart from the fixture's natural reading", () => {
    const results = [
      fixtureRow("a", { clip: "pass" }, "pass"),
      fixtureRow("a", { clip: "fail" }, "fail", env, "stress"),
      fixtureRow("a", { words: "fail" }, "fail", env, "squeeze"),
      fixtureRow("a", { alias: "fail" }, "fail", { ...env, alias: ALIAS }, "alias"),
    ];
    const reports = [
      { id: "report-kinds", verdict: "failed", createdAt: "2026-11-20T12:00:00Z", results },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    expect(screen.getByText(/^fixture_checks$/).parentElement).toHaveTextContent("1 pass");
    expect(screen.getByText(/^fixture_checks · stress$/).parentElement).toHaveTextContent("1 fail");
    expect(screen.getByText(/^fixture_checks · squeeze$/).parentElement).toHaveTextContent(
      "1 fail",
    );
    expect(screen.getByText(/^fixture_checks · alias$/).parentElement).toHaveTextContent("1 fail");
  });

  it("runs a focused test for the selected asset version", async () => {
    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle([])}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Run tests" }));

    await waitFor(() =>
      expect(api.runComponentTest).toHaveBeenCalledWith({
        componentId: "asset-1",
        version: "2.1.0",
        includeClosure: false,
      }),
    );
  });

  it("shows a useful error when a focused test cannot run", async () => {
    api.runComponentTest.mockRejectedValueOnce(new Error("test service unavailable"));

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle([])}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "Run tests" }));

    expect(await screen.findByText(/test service unavailable/)).toBeInTheDocument();
  });

  it("preserves an unavailable deep-linked report and shows its error state", async () => {
    api.getComponentTestReport.mockRejectedValueOnce(new Error("report missing"));

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle([])}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
        selectedTestReportID="report-unavailable"
      />,
    );

    expect(
      await screen.findByText(i18n.t(strings.workbench.component.reportUnavailable)),
    ).toBeInTheDocument();
    expect(api.getComponentTestReport).toHaveBeenCalledWith("report-unavailable");
  });

  it("loads a deep-linked report, shows its remediation, and reruns the pinned request", async () => {
    const expectedRemediation = "Add an accessible label to the button.";
    const report = {
      id: "report-deep-linked",
      rootLibraryId: "react-component-library:Button/2",
      rootVersion: "2.0.4",
      includeClosure: true,
      verdict: "failed",
      createdAt: "2026-11-20T12:00:00Z",
      results: [
        {
          stage: "contract",
          subject: "Button@2.0.4",
          verdict: "failed",
          message: "The accessible name is missing.",
          remediation: expectedRemediation,
        },
      ],
    } as unknown as ComponentBundle["testReports"][number];
    api.getComponentTestReport.mockResolvedValue(report);
    api.runComponentTest.mockResolvedValue({
      report: { id: "report-rerun", verdict: "failed", results: [] },
      reused: false,
    });
    const onSelectTestReport = vi.fn();

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle([])}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
        selectedTestReportID="report-deep-linked"
        onSelectTestReport={onSelectTestReport}
      />,
    );

    expect(await screen.findByText(expectedRemediation)).toBeInTheDocument();
    expect(api.getComponentTestReport).toHaveBeenCalledWith("report-deep-linked");
    fireEvent.click(screen.getByRole("button", { name: /report-deep-linked/ }));
    await waitFor(() =>
      expect(api.runComponentTest).toHaveBeenCalledWith({
        componentId: "react-component-library:Button/2",
        version: "2.0.4",
        includeClosure: true,
      }),
    );
    await waitFor(() => expect(onSelectTestReport).toHaveBeenCalledWith("report-rerun"));
  });

  it("lets a user select a report from the history for URL deep-linking", () => {
    const onSelectTestReport = vi.fn();
    const reports = [
      { id: "report-history", verdict: "passed", createdAt: "2026-11-20T12:00:00Z", results: [] },
    ] as unknown as ComponentBundle["testReports"];

    renderWithProviders(
      <AssetDataDrawer
        bundle={bundle(reports)}
        tab="tests"
        onTab={vi.fn()}
        version="2.1.0"
        onVersion={vi.fn()}
        onSelectTestReport={onSelectTestReport}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: /^View report/ }));
    expect(onSelectTestReport).toHaveBeenCalledWith("report-history");
  });
});
