import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { selectors } from "../../consts/selectors";
import { renderWithProviders } from "../../test-utils";
import * as api from "../../shared/services/api";
import type { GraphResponse } from "../../shared/services/api";
import { GraphPage } from "./GraphPage";

const graphResponse: GraphResponse = {
  center: "semantic drift",
  took_ms: 18,
  nodes: [
    { id: "center", label: "semantic drift", score: 1, metadata: { kind: "center" } },
    { id: "n1", label: "Embedding quality", score: 0.91, metadata: {} },
    { id: "n2", label: "Search relevance", score: 0.82, metadata: {} },
  ],
  edges: [
    { source: "center", target: "n1", weight: 0.84, relationship: "semantic_similarity" },
    { source: "center", target: "n2", weight: 0.42, relationship: "semantic_similarity" },
  ],
};

function renderGraphPage() {
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const onNavigate = vi.fn();

  return {
    onNavigate,
    ...renderWithProviders(<GraphPage onNavigate={onNavigate} />, {
      withoutQueryClient: true,
      extraProviders: (children: ReactNode) => <QueryClientProvider client={queryClient}>{children}</QueryClientProvider>,
    }),
  };
}

describe("GraphPage", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("submits graph filters, exposes loading, and renders the returned graph", async () => {
    let resolveGraph!: (value: GraphResponse) => void;
    const fetchGraph = vi.spyOn(api, "fetchKnowledgeGraph").mockImplementation(
      () => new Promise((resolve) => { resolveGraph = resolve; })
    );
    const user = userEvent.setup();
    renderGraphPage();

    await user.type(screen.getByTestId(selectors.graph.centerInput), "  semantic drift  ");
    await user.type(screen.getByTestId(selectors.graph.collectionInput), " chunks ");
    await user.clear(screen.getByTestId(selectors.graph.visibilityInput));
    await user.type(screen.getByTestId(selectors.graph.visibilityInput), "team, global");
    await user.type(screen.getByTestId(selectors.graph.namespacesInput), "docs, search");
    await user.type(screen.getByTestId(selectors.graph.tagsInput), "incident, retrieval");
    await user.clear(screen.getByTestId(selectors.graph.depthInput));
    await user.type(screen.getByTestId(selectors.graph.depthInput), "2");
    await user.clear(screen.getByTestId(selectors.graph.limitInput));
    await user.type(screen.getByTestId(selectors.graph.limitInput), "25");
    await user.clear(screen.getByTestId(selectors.graph.thresholdInput));
    await user.type(screen.getByTestId(selectors.graph.thresholdInput), "0.6");
    await user.click(screen.getByTestId(selectors.graph.submit));

    await waitFor(() => expect(fetchGraph).toHaveBeenCalledTimes(1));
    expect(fetchGraph).toHaveBeenCalledWith({
      center_concept: "semantic drift",
      collection: "chunks",
      visibility: ["team", "global"],
      namespaces: ["docs", "search"],
      tags: ["incident", "retrieval"],
      depth: 2,
      limit: 25,
      threshold: 0.6,
    });
    expect(screen.getByTestId(selectors.graph.submit)).toBeDisabled();

    resolveGraph(graphResponse);
    expect(await screen.findByTestId(selectors.graph.results)).toBeInTheDocument();
    const nodeList = within(screen.getByTestId(selectors.graph.nodes));
    expect(nodeList.getByText("Embedding quality")).toBeInTheDocument();
    expect(nodeList.getByText("Search relevance")).toBeInTheDocument();
    expect(screen.getByText("3", { selector: "p" })).toBeInTheDocument();
    expect(screen.getByText("2", { selector: "p" })).toBeInTheDocument();
    expect(screen.getByTestId(selectors.graph.details)).toHaveTextContent("Selected: semantic drift");
  });

  it("updates the selected node and applies the minimum edge weight filter", async () => {
    vi.spyOn(api, "fetchKnowledgeGraph").mockResolvedValue(graphResponse);
    const user = userEvent.setup();
    renderGraphPage();

    await user.type(screen.getByTestId(selectors.graph.centerInput), "semantic drift");
    await user.click(screen.getByTestId(selectors.graph.submit));
    await screen.findByTestId(selectors.graph.canvas);

    await user.click(screen.getByRole("button", { name: /Search relevance/ }));
    expect(screen.getByTestId(selectors.graph.details)).toHaveTextContent("Selected: Search relevance");

    expect(screen.getByTestId(selectors.graph.canvasViewport).querySelectorAll("line")).toHaveLength(2);
    fireEvent.change(screen.getByTestId(selectors.graph.minWeightInput), { target: { value: "0.7" } });
    await waitFor(() => {
      expect(screen.getByTestId(selectors.graph.canvasViewport).querySelectorAll("line")).toHaveLength(1);
    });
  });

  it("shows request errors and clear returns to the initial empty state", async () => {
    vi.spyOn(api, "fetchKnowledgeGraph").mockRejectedValue(new Error("Graph service unavailable"));
    const user = userEvent.setup();
    renderGraphPage();

    await user.type(screen.getByTestId(selectors.graph.centerInput), "semantic drift");
    await user.click(screen.getByTestId(selectors.graph.submit));

    expect(await screen.findByTestId(selectors.graph.error)).toHaveTextContent("Graph service unavailable");
    expect(screen.queryByTestId(selectors.graph.results)).not.toBeInTheDocument();

    await user.click(screen.getByTestId(selectors.graph.clear));
    expect(screen.getByTestId(selectors.graph.centerInput)).toHaveValue("");
    expect(screen.queryByTestId(selectors.graph.error)).not.toBeInTheDocument();
    expect(screen.getByTestId(selectors.graph.emptyState)).toHaveTextContent("Generate a graph");
  });
});
