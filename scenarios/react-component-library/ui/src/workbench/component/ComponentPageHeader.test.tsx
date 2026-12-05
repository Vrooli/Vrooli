import { create } from "@bufbuild/protobuf";
import { ComponentSchema } from "@vrooli/proto-types/react-component-library/v1/components/components_pb";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import type { WorkbenchStory } from "../data";
import { ComponentPageHeader } from "./ComponentPageHeader";

const asset = create(ComponentSchema, {
  id: "asset-1",
  libraryId: "react-component-library:Button",
  displayName: "Button",
  slug: "button",
  description: "A clear action",
  version: "1.2.0",
  latestVersion: "1.2.0",
  catalogId: "controls.button",
  slot: "action",
  metrics: { directAdoptionCount: 2, effectiveAdoptionCount: 5 },
});
const stories: WorkbenchStory[] = [
  {
    key: "button@1.2.0:default",
    id: "default",
    name: "Default",
    role: "primary",
    args: {},
    fieldsJson: "{}",
    version: "1.2.0",
    sourcePath: "Button.tsx",
    contractId: "button@1.2.0",
  },
  {
    key: "button@1.2.0:disabled",
    id: "disabled",
    name: "Disabled",
    role: "state",
    args: { disabled: true },
    fieldsJson: "{}",
    version: "1.2.0",
    sourcePath: "Button.tsx",
    contractId: "button@1.2.0",
  },
];

function renderHeader(overrides: Partial<Parameters<typeof ComponentPageHeader>[0]> = {}) {
  const props = {
    asset,
    version: "1.2.0",
    latestVersion: "1.2.0",
    mode: "fixtures" as const,
    stories,
    selectedStory: stories[0],
    copied: false,
    openingWorkspace: false,
    canOpenWorkspace: true,
    runningTests: false,
    evidenceStatus: "covered" as const,
    fitSummary: { pass: 2, warn: 0, fail: 0, unmeasured: 0 },
    pageIssues: 1,
    onShare: vi.fn(),
    onOpenWorkspace: vi.fn(),
    onRunTests: vi.fn(),
    onOpenDrawer: vi.fn(),
    onChooseMode: vi.fn(),
    onChooseStory: vi.fn(),
    onRerunStory: vi.fn(),
    onToggleDrawer: vi.fn(),
    ...overrides,
  };
  renderWithProviders(<ComponentPageHeader {...props} />);
  return props;
}

describe("ComponentPageHeader", () => {
  it("names the version the page describes, and marks it only when it is not the latest", () => {
    renderHeader({ version: "1.1.0", latestVersion: "1.2.0" });
    expect(screen.getByText(/v1\.1\.0/)).toBeInTheDocument();
    expect(screen.getByText(/notLatest/)).toBeInTheDocument();
  });

  it("leaves the latest version unmarked", () => {
    renderHeader();
    expect(screen.getByText(/v1\.2\.0/)).toBeInTheDocument();
    expect(screen.queryByText(/notLatest/)).not.toBeInTheDocument();
  });

  it("qualifies the fit line with the environment it was measured under, only when there is one", () => {
    renderHeader();
    expect(screen.queryByTestId("fit-measured-under")).not.toBeInTheDocument();
    cleanup();
    renderHeader({ measuredUnderNote: "measured under dark theme, RTL, text 100%, animation on" });
    expect(screen.getByTestId("fit-measured-under")).toHaveTextContent(
      "measured under dark theme, RTL",
    );
  });

  it("routes story, mode, test, share, and drawer actions to their callbacks", () => {
    const props = renderHeader();

    fireEvent.change(screen.getByRole("combobox", { name: strings.workbench.component.story }), {
      target: { value: "disabled" },
    });
    expect(props.onChooseStory).toHaveBeenCalledWith(stories[1]);

    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.inContext }));
    expect(props.onChooseMode).toHaveBeenCalledWith("context");

    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.share }));
    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.runTests }));
    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.reloadPreview }));
    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.assetData }));
    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.tests }));

    expect(props.onShare).toHaveBeenCalledOnce();
    expect(props.onRunTests).toHaveBeenCalledOnce();
    expect(props.onRerunStory).toHaveBeenCalledOnce();
    expect(props.onToggleDrawer).toHaveBeenCalledOnce();
    expect(props.onOpenDrawer).toHaveBeenCalledWith("tests");
    expect(screen.getByTestId("fit-summary")).toHaveTextContent(
      strings.workbench.verdict.countPass,
    );
  });

  it("reflects copied and busy states and prevents unusable workspace actions", () => {
    const props = renderHeader({
      copied: true,
      openingWorkspace: true,
      canOpenWorkspace: false,
      runningTests: true,
    });

    expect(
      screen.getByRole("button", { name: strings.workbench.component.copied }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: strings.workbench.component.useInDesign }),
    ).toBeDisabled();
    expect(
      screen.getByRole("button", { name: strings.workbench.component.running }),
    ).toBeDisabled();
    expect(screen.getByRole("heading", { name: asset.displayName })).toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: strings.workbench.component.useInDesign }));
    expect(props.onOpenWorkspace).not.toHaveBeenCalled();
  });

  it("names the action for what it does and keeps the fit line to results", () => {
    renderHeader({ fitSummary: { pass: 3, warn: 1, fail: 0, unmeasured: 1 } });

    expect(screen.queryByRole("button", { name: /evidence/i })).not.toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: strings.workbench.component.runTests }),
    ).toBeInTheDocument();
    const fit = screen.getByTestId("fit-summary");
    expect(fit).toHaveTextContent(strings.workbench.verdict.countWarn);
    expect(fit).toHaveTextContent(strings.workbench.verdict.countUnmeasured);
    expect(fit).not.toHaveTextContent(strings.workbench.verdict.countPass);
  });

  it("states an empty fit line as no checks, not as a pass", () => {
    renderHeader({ fitSummary: { pass: 0, warn: 0, fail: 0, unmeasured: 0 } });
    const fit = screen.getByTestId("fit-summary");
    expect(fit).toHaveTextContent(strings.workbench.component.noChecks);
    expect(fit).not.toHaveTextContent(strings.workbench.verdict.countPass);
    // The dot is neutral: no result is not a green one.
    expect(fit.querySelector(".wb-summary-dot")).toHaveClass("is-nm");
    expect(fit.querySelector(".wb-summary-dot")).not.toHaveClass("is-pass");
  });

  it("shows a page-issue count only when page health was checked and found something", () => {
    renderHeader({ pageIssues: 0 });
    expect(screen.queryByText(strings.workbench.component.pageIssueCount)).not.toBeInTheDocument();
  });

  it("shows the page-issue count the disclosure also uses", () => {
    renderHeader({ pageIssues: 2 });
    expect(screen.getByText(strings.workbench.component.pageIssueCount)).toBeInTheDocument();
  });
});
