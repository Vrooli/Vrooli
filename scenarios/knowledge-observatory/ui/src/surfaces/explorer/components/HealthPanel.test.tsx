import { describe, it, expect, vi, beforeEach } from "vitest";
import type { ReactElement } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../../test-utils";
import { autoFixDocs, fetchDocHealingJob, startDocHealing } from "../../../shared/services/documentationApi";
import { HealthPanel, type HealthPanelProps } from "./HealthPanel";

vi.mock("../../../shared/services/documentationApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../../shared/services/documentationApi")>();
  return {
    ...actual,
    autoFixDocs: vi.fn(),
    fetchDocHealingJob: vi.fn(),
    startDocHealing: vi.fn(),
  };
});

const renderWithQueryClient = (ui: ReactElement) => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return renderWithProviders(ui, {
    withoutQueryClient: true,
    extraProviders: (children) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
  });
};

const createProps = (overrides: Partial<HealthPanelProps> = {}): HealthPanelProps => ({
  scenarioName: "alpha",
  healthViewModel: {
    healthScoreLabel: "95%",
    healthTone: "good",
    totalDocsLabel: "10 docs",
    missingDocs: [],
    extraDocs: [],
    misplacedDocs: [],
    warningCount: 0,
    hasIssues: false,
    canAutoFix: false,
    fixCategory: "none",
  },
  isLoading: false,
  hasError: false,
  errorMessage: "",
  onRefresh: vi.fn(),
  ...overrides,
});

describe("HealthPanel", () => {
  beforeEach(() => vi.clearAllMocks());

  it("renders no-issues state", () => {
    renderWithQueryClient(<HealthPanel {...createProps()} />);

    expect(screen.getByText(/No documentation issues detected/i)).toBeDefined();
    expect(screen.getByText(/10 docs/i)).toBeDefined();
  });

  it("renders missing docs list", () => {
    renderWithQueryClient(
      <HealthPanel
        {...createProps({
          healthViewModel: {
            healthScoreLabel: "75%",
            healthTone: "medium",
            totalDocsLabel: "4 docs",
            missingDocs: ["readme"],
            extraDocs: [],
            misplacedDocs: [],
            warningCount: 1,
            hasIssues: true,
            canAutoFix: false,
            fixCategory: "none",
          },
        })}
      />
    );

    expect(screen.getByText(/Missing Docs/i)).toBeDefined();
    expect(screen.getByText("readme")).toBeDefined();
  });

  it("prompts for a scenario before showing health details", () => {
    renderWithQueryClient(<HealthPanel {...createProps({ scenarioName: null })} />);

    expect(screen.getByText("Select a scenario to view health details.")).toBeDefined();
    expect(screen.queryByText("95%")).toBeNull();
  });

  it("shows loading feedback before health data is ready", () => {
    renderWithQueryClient(<HealthPanel {...createProps({ isLoading: true })} />);

    expect(screen.getByText("Loading doc health...")).toBeDefined();
  });

  it("shows health errors and retries the request when asked", async () => {
    const user = userEvent.setup();
    const onRefresh = vi.fn();
    renderWithQueryClient(
      <HealthPanel {...createProps({ hasError: true, errorMessage: "Health service unavailable", onRefresh })} />
    );

    expect(screen.getByText("Failed to load health")).toBeDefined();
    expect(screen.getByText("Health service unavailable")).toBeDefined();
    await user.click(screen.getByRole("button", { name: "Retry" }));
    expect(onRefresh).toHaveBeenCalledOnce();
  });

  it("lists misplaced and extra documents as actionable health issues", () => {
    renderWithQueryClient(
      <HealthPanel
        {...createProps({
          healthViewModel: {
            ...createProps().healthViewModel,
            misplacedDocs: [{ actualPath: "docs/old.md", expectedPath: "docs/new.md", docType: "guide", severity: "warning" }],
            extraDocs: ["notes.md"],
            hasIssues: true,
            canAutoFix: true,
            fixCategory: "mixed",
          },
        })}
      />
    );

    expect(screen.getByText("Misplaced Docs")).toBeDefined();
    expect(screen.getAllByRole("listitem")[0]?.textContent).toContain("docs/old.md → docs/new.md");
    expect(screen.getByText("Extra Docs")).toBeDefined();
    expect(screen.getByText("notes.md")).toBeDefined();
    expect(screen.getByRole("button", { name: "Quick Fix (1 files)" })).toBeDefined();
    expect(screen.getByRole("button", { name: "Fix with Agent" })).toBeDefined();
  });

  it("submits the selected issues and healing options", async () => {
    const user = userEvent.setup();
    vi.mocked(startDocHealing).mockResolvedValue({
      job_id: "job-1",
      scenario_name: "alpha",
      status: "pending",
    });
    vi.mocked(fetchDocHealingJob).mockResolvedValue({
      job_id: "job-1",
      scenario_name: "alpha",
      status: "pending",
      progress: "Working on selected docs",
    });
    const props = createProps({
      healthViewModel: {
        ...createProps().healthViewModel,
        missingDocs: ["README.md", "CONTRIBUTING.md"],
        hasIssues: true,
        canAutoFix: true,
        fixCategory: "all_agent",
      },
    });
    renderWithQueryClient(<HealthPanel {...props} />);

    await user.click(screen.getByRole("button", { name: "Fix with Agent" }));
    const readme = screen.getByLabelText("Missing: README.md");
    await user.click(readme);
    await user.click(screen.getByLabelText("Auto-approve when health improves"));
    await user.click(screen.getByLabelText("Dry run (preview only)"));
    await user.click(screen.getByRole("button", { name: "Start Healing" }));

    await waitFor(() => expect(startDocHealing).toHaveBeenCalledWith({
      scenario_name: "alpha",
      issues: ["Missing: CONTRIBUTING.md"],
      auto_approve: true,
      dry_run: true,
    }));
    expect(await screen.findByText("Working on selected docs")).toBeDefined();
  });

  it("shows auto-fix outcomes and refreshes health after clearing the result", async () => {
    const user = userEvent.setup();
    vi.mocked(autoFixDocs).mockResolvedValue({
      scenario_name: "alpha",
      moved: [{ from_path: "docs/old.md", to_path: "docs/new.md", doc_type: "guide" }],
      skipped: [{ from_path: "docs/custom.md", to_path: "docs/custom.md", doc_type: "note", reason: "manual review required" }],
      health_before: 0.7,
      health_after: 0.9,
      dry_run: false,
    });
    const onRefresh = vi.fn();
    renderWithQueryClient(
      <HealthPanel
        {...createProps({
          onRefresh,
          healthViewModel: {
            ...createProps().healthViewModel,
            misplacedDocs: [{ actualPath: "docs/old.md", expectedPath: "docs/new.md", docType: "guide", severity: "warning" }],
            hasIssues: true,
            canAutoFix: true,
            fixCategory: "all_auto",
          },
        })}
      />
    );

    await user.click(screen.getByRole("button", { name: "Quick Fix (1 files)" }));
    expect(await screen.findByText("Health: 70% → 90%")).toBeDefined();
    expect(autoFixDocs).toHaveBeenCalledWith("alpha", undefined);
    expect(screen.getByText("Skipped docs/custom.md: manual review required")).toBeDefined();

    await user.click(screen.getByRole("button", { name: "Refresh Health" }));
    expect(onRefresh).toHaveBeenCalledOnce();
    await waitFor(() => expect(screen.queryByText("Health: 70% → 90%")).toBeNull());
  });
});
