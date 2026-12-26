import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import userEvent from "@testing-library/user-event";
import { ExplorerPage } from "./ExplorerPage";
import { renderWithProviders } from "../../test-utils";

const mockUseMediaQuery = vi.hoisted(() => vi.fn());
const mockFetchScenarioSummaries = vi.hoisted(() => vi.fn());
const mockFetchScenarioDocTree = vi.hoisted(() => vi.fn());
const mockFetchScenarioDocHealth = vi.hoisted(() => vi.fn());
const mockFetchDocContent = vi.hoisted(() => vi.fn());

vi.mock("@vrooli/react-component-library/useMediaQuery/1", () => ({
  useMediaQuery: mockUseMediaQuery,
}));

vi.mock("../../shared/services/documentationApi", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../shared/services/documentationApi")>();
  return {
    ...actual,
    fetchScenarioSummaries: mockFetchScenarioSummaries,
    fetchScenarioDocTree: mockFetchScenarioDocTree,
    fetchScenarioDocHealth: mockFetchScenarioDocHealth,
    fetchDocContent: mockFetchDocContent,
  };
});

const scenario = {
  name: "alpha",
  path: "scenarios/alpha",
  doc_count: 1,
  health_score: 92,
  has_manifest: true,
  has_readme: true,
  last_modified: "2026-12-01T00:00:00Z",
};

const tree = {
  name: "alpha",
  path: "scenarios/alpha",
  type: "directory" as const,
  children: [
    {
      name: "README.md",
      path: "scenarios/alpha/README.md",
      type: "file" as const,
      doc_type: "readme",
    },
  ],
};

const health = {
  scenario_name: "alpha",
  health_score: 92,
  total_docs: 1,
  misplaced_docs: [],
  missing_docs: [],
  extra_docs: [],
  warnings: [],
  can_auto_fix: false,
  fix_category: "none",
};

const content = {
  path: "scenarios/alpha/README.md",
  content: "# Alpha guide\n\nExplorer content loaded.",
  format: "raw",
  size: 43,
  modified_at: "2026-12-01T00:00:00Z",
};

const renderExplorer = () => {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  return renderWithProviders(<ExplorerPage onNavigate={vi.fn()} />, {
    withoutQueryClient: true,
    extraProviders: (children) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
  });
};

describe("ExplorerPage", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    mockUseMediaQuery.mockReturnValue(false);
    mockFetchScenarioSummaries.mockResolvedValue([scenario]);
    mockFetchScenarioDocTree.mockResolvedValue(tree);
    mockFetchScenarioDocHealth.mockResolvedValue(health);
    mockFetchDocContent.mockResolvedValue(content);
  });

  it("loads selected document content and returns to its documentation tree on desktop", async () => {
    const user = userEvent.setup();
    renderExplorer();

    await user.click(await screen.findByRole("button", { name: /README\.md/i }));

    expect(await screen.findByText("Explorer content loaded.")).toBeInTheDocument();
    expect(mockFetchDocContent).toHaveBeenCalledWith("scenarios/alpha/README.md", "raw");
    expect(screen.getByText("README.md", { selector: ".ko-inline-viewer-title-text" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: "Back to tree" }));
    expect(screen.getByText("Documentation Tree")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /README\.md/i })).toBeInTheDocument();
  });

  it("moves through scenario, tree, and viewer views on mobile and backs out in order", async () => {
    mockUseMediaQuery.mockReturnValue(true);
    const user = userEvent.setup();
    renderExplorer();

    expect(await screen.findByText("Scenarios")).toBeInTheDocument();
    await user.click(await screen.findByRole("button", { name: /alpha/i }));
    expect(await screen.findByText("alpha", { selector: ".ko-mobile-header-title" })).toBeInTheDocument();

    await user.click(screen.getByRole("button", { name: /README\.md/i }));
    expect(await screen.findByText("Explorer content loaded.")).toBeInTheDocument();
    expect(mockFetchDocContent).toHaveBeenCalledWith("scenarios/alpha/README.md", "raw");

    await user.click(screen.getByRole("button", { name: "Back to tree" }));
    expect(screen.getByRole("button", { name: /README\.md/i })).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Go back" }));
    expect(screen.getByText("Scenarios")).toBeInTheDocument();
  });

  it("does not fetch document content until a document is selected", async () => {
    renderExplorer();

    await screen.findByRole("button", { name: /README\.md/i });
    await waitFor(() => expect(mockFetchScenarioDocTree).toHaveBeenCalledWith("alpha"));
    expect(mockFetchDocContent).not.toHaveBeenCalled();
  });
});
