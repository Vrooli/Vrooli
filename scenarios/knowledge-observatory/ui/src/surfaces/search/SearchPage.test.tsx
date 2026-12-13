import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import * as api from "../../shared/services/api";
import { SearchPage } from "./SearchPage";

vi.mock("../../shared/services/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../shared/services/api")>();
  return { ...actual, searchKnowledge: vi.fn() };
});

function renderSearchPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  return renderWithProviders(<SearchPage onNavigate={vi.fn()} />, {
    // The app's React Query package and api-base's test helper resolve to
    // separate installed versions in this workspace, so provide the app's
    // context inside the shared providers as well.
    extraProviders: (children) => (
      <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>
    ),
  });
}

describe("SearchPage semantic search route", () => {
  beforeEach(() => {
    vi.mocked(api.searchKnowledge).mockReset();
    window.sessionStorage.clear();
    window.localStorage.clear();
  });

  it("submits a trimmed query, renders API results, and clears the query and results", async () => {
    const user = userEvent.setup();
    vi.mocked(api.searchKnowledge).mockResolvedValue({
      query: "deployment recovery",
      took_ms: 18,
      results: [
        {
          id: "doc-42",
          score: 0.91,
          content: "Recovery steps for a failed deployment.",
          metadata: { source: "operations.md" },
        },
      ],
    });

    renderSearchPage();

    const input = screen.getByTestId(selectors.search.input);
    const submit = screen.getByTestId(selectors.search.submit);
    expect(submit).toBeDisabled();

    await user.type(input, "  deployment recovery  ");
    expect(submit).toBeEnabled();
    await user.click(submit);

    await waitFor(() => {
      expect(api.searchKnowledge).toHaveBeenCalledWith({ query: "deployment recovery", limit: 10 });
    });
    expect(await screen.findByText("Recovery steps for a failed deployment.")).toBeInTheDocument();
    expect(screen.getByTestId(selectors.search.resultsSummary)).toHaveTextContent("Found 1 results");
    expect(screen.getByTestId(selectors.search.resultsSummary)).toHaveTextContent("Took 18ms");

    await user.click(screen.getByTestId(selectors.search.clear));
    expect(input).toHaveValue("");
    expect(screen.queryByTestId(selectors.search.resultsSummary)).not.toBeInTheDocument();
    expect(screen.queryByText("Recovery steps for a failed deployment.")).not.toBeInTheDocument();
    expect(submit).toBeDisabled();
  });

  it("shows a search failure and lets the user clear the failed query", async () => {
    const user = userEvent.setup();
    vi.mocked(api.searchKnowledge).mockRejectedValue(new Error("Search service is unavailable"));

    renderSearchPage();

    const input = screen.getByTestId(selectors.search.input);
    await user.type(input, "missing service");
    await user.click(screen.getByTestId(selectors.search.submit));

    expect(await screen.findByTestId(selectors.search.error)).toHaveTextContent(
      "Search service is unavailable"
    );
    expect(api.searchKnowledge).toHaveBeenCalledWith({ query: "missing service", limit: 10 });

    await user.click(screen.getByTestId(selectors.search.clear));
    expect(input).toHaveValue("");
    expect(screen.queryByTestId(selectors.search.error)).not.toBeInTheDocument();
  });
});
