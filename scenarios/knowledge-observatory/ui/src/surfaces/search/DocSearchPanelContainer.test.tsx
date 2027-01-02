import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { searchDocFiles, searchDocText, searchDocUnified } from "../../shared/services/documentationApi";
import { DocSearchPanelContainer } from "./DocSearchPanelContainer";

vi.mock("../../shared/services/documentationApi", () => ({
  searchDocFiles: vi.fn(),
  searchDocText: vi.fn(),
  searchDocUnified: vi.fn(),
}));

describe("DocSearchPanelContainer", () => {
  beforeEach(() => {
    vi.clearAllMocks();
  });

  it("submits text search with the selected scope and filters, then renders results", async () => {
    const user = userEvent.setup();
    vi.mocked(searchDocText).mockResolvedValue([
      {
        path: "/repo/docs/cache.md",
        relative_path: "docs/cache.md",
        scenario: "knowledge-observatory",
        line_number: 8,
        content: "The cache miss path retries once.",
      },
    ]);

    renderWithProviders(<DocSearchPanelContainer mode="text" />);
    await user.type(screen.getByTestId(selectors.search.docSearchQuery), "cache miss");
    await user.selectOptions(screen.getByTestId(selectors.search.docSearchScope), "path");
    await user.type(screen.getByTestId(selectors.search.docSearchBasePath), "scenarios/ko/docs");
    await user.clear(screen.getByTestId(selectors.search.docSearchFileTypes));
    await user.type(screen.getByTestId(selectors.search.docSearchFileTypes), "md, txt, yaml");
    await user.click(screen.getByTestId(selectors.search.docSearchCaseSensitive));
    await user.clear(screen.getByTestId(selectors.search.docSearchContextLines));
    await user.type(screen.getByTestId(selectors.search.docSearchContextLines), "3");
    await user.click(screen.getByRole("button", { name: "Search" }));

    await waitFor(() => expect(searchDocText).toHaveBeenCalledWith({
      query: "cache miss",
      scope: "path",
      scenario: undefined,
      base_path: "scenarios/ko/docs",
      file_types: ["md", "txt", "yaml"],
      case_sensitive: true,
      limit: 50,
      context_lines: 3,
    }));
    expect(screen.getByTestId(selectors.search.docSearchSummary).textContent).toContain("Found 1 results");
    expect(screen.getByText("docs/cache.md")).toBeTruthy();
    expect(screen.getByText("The cache miss path retries once.")).toBeTruthy();
  });

  it("reports a service error and restores the idle state after the request fails", async () => {
    const user = userEvent.setup();
    vi.mocked(searchDocFiles).mockRejectedValue(new Error("Documentation service unavailable"));

    renderWithProviders(<DocSearchPanelContainer mode="files" />);
    await user.type(screen.getByTestId(selectors.search.docSearchPattern), "**/README.md");
    await user.click(screen.getByTestId(selectors.search.docSearchIncludeContent));
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect((await screen.findByTestId(selectors.search.docSearchError)).textContent).toContain(
      "Documentation service unavailable",
    );
    expect(searchDocFiles).toHaveBeenCalledWith({
      pattern: "**/README.md",
      scope: "global",
      scenario: undefined,
      base_path: undefined,
      limit: 50,
      include_content: true,
    });
    expect(screen.getByRole("button", { name: "Clear" })).toBeDisabled();
  });

  it("shows a successful empty result set and lets the user clear it", async () => {
    const user = userEvent.setup();
    vi.mocked(searchDocUnified).mockResolvedValue({ results: [], query: "retry budget", took_ms: 7 });

    renderWithProviders(<DocSearchPanelContainer mode="unified" />);
    await user.type(screen.getByTestId(selectors.search.docSearchQuery), "retry budget");
    await user.type(screen.getByTestId(selectors.search.docSearchPattern), "**/runtime*.md");
    await user.click(screen.getByTestId(selectors.search.docSearchUseSemantic));
    await user.click(screen.getByRole("button", { name: "Search" }));

    expect((await screen.findByTestId(selectors.search.docSearchSummary)).textContent).toContain("Found 0 results");
    expect(screen.getByTestId(selectors.search.docSearchEmpty).textContent).toContain(
      'No results found for "retry budget"',
    );
    expect(searchDocUnified).toHaveBeenCalledWith(expect.objectContaining({
      query: "retry budget",
      pattern: "**/runtime*.md",
      use_semantic: false,
      scope: "global",
      include_content: false,
    }));

    await user.click(screen.getByRole("button", { name: "Clear" }));
    expect(screen.getByTestId(selectors.search.docSearchEmpty).textContent).toContain(
      "Enter a query to search documentation",
    );
  });

  it("auto-runs a prefilled file pattern and does not resubmit the same prefill", async () => {
    vi.mocked(searchDocFiles).mockResolvedValue([]);

    const { rerender } = renderWithProviders(
      <DocSearchPanelContainer mode="files" prefillValue="**/guide.md" autoRun />,
    );
    await waitFor(() => expect(searchDocFiles).toHaveBeenCalledTimes(1));
    expect(searchDocFiles).toHaveBeenCalledWith(expect.objectContaining({ pattern: "**/guide.md" }));
    expect(screen.getByTestId(selectors.search.docSearchPattern)).toHaveProperty("value", "**/guide.md");

    rerender(<DocSearchPanelContainer mode="files" prefillValue="**/guide.md" autoRun />);
    expect(searchDocFiles).toHaveBeenCalledTimes(1);
  });
});
