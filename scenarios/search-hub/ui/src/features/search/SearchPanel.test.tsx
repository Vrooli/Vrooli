/**
 * SearchPanel tests — the federated-search surface in isolation.
 *
 * Renders <SearchPanel /> directly with the ./api/search boundary mocked, so
 * failures point at search-feature behaviour rather than transport. Copy is
 * asserted through the strings registry / test ids (cimode), never translated
 * literals.
 */
import { afterEach, describe, expect, it, vi } from "vitest";
import { Code, ConnectError } from "@connectrpc/connect";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { create } from "@bufbuild/protobuf";
import {
  QueryPartEvidence_Status,
  QueryResponseSchema,
  StatusResponseSchema,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";
import {
  ProviderDescriptorSchema,
  ProviderState,
} from "@vrooli/proto-types/search-hub/v1/registry/registry_pb";

import { renderWithProviders } from "../../test-utils";

// Provider-supplied result data (NOT user-facing copy) — a const so the
// copy-driven-query lint rule (which forbids string *literals* in TL queries)
// is satisfied while still asserting the hit title threads through to the DOM.
const HIT_TITLE = "scenario restart";
const RETIRED_CLASSIFIER_LABEL = "Classifier";

vi.mock("../../api/search", () => ({
  runQuery: vi.fn(),
  fetchFederationStatus: vi.fn(),
  listActiveProviders: vi.fn(),
}));

import { SearchPanel } from "./SearchPanel";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import * as searchApi from "../../api/search";

const provider = (providerId: string, type: string) =>
  create(ProviderDescriptorSchema, {
    providerId,
    providerGroup: providerId.split(".")[0],
    type,
    state: ProviderState.ACTIVE,
  });

const status = () =>
  create(StatusResponseSchema, {
    providers: [{ providerId: "cli-health.commands", reachable: true, reachability: "endpoint resolved", indexAge: "not_reported: provider has no status_endpoint" }],
    activeStrategy: "lexical-cross-encoder",
    rerankerAvailable: true,
  });

const rerankedResponse = () =>
  create(QueryResponseSchema, {
    ranked: [
      {
        providerId: "cli-health.commands",
        providerGroup: "cli-health",
        type: "command",
        id: "scenario-restart",
        title: HIT_TITLE,
        snippet: "Restart a scenario",
        path: "scenario restart",
        rerankScore: 0.91,
      },
    ],
    groups: [{ providerId: "cli-health.commands", count: 1 }],
    reranked: true,
    latencyMs: 1200n,
  });

function wireDefaults() {
  vi.mocked(searchApi.listActiveProviders).mockResolvedValue([
    provider("cli-health.commands", "command"),
    provider("knowledge-observatory.docs", "doc"),
  ]);
  vi.mocked(searchApi.fetchFederationStatus).mockResolvedValue(status());
  vi.mocked(searchApi.runQuery).mockResolvedValue(rerankedResponse());
}

describe("SearchPanel", () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it("renders the query box, submit, and expand toggle", () => {
    wireDefaults();
    renderWithProviders(<SearchPanel />);
    expect(screen.getByTestId(selectors.search.input)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.search.submit)).toBeInTheDocument();
    expect(screen.getByTestId(selectors.search.expandToggle)).toBeInTheDocument();
  });

  it("shows the empty state before any search", () => {
    wireDefaults();
    renderWithProviders(<SearchPanel />);
    expect(screen.getByTestId(selectors.search.empty)).toBeInTheDocument();
  });

  it("shows the active strategy instead of the retired classifier status", async () => {
    wireDefaults();
    renderWithProviders(<SearchPanel />);

    expect(searchApi.fetchFederationStatus).not.toHaveBeenCalled();
    await userEvent.click(screen.getByText(strings.search.statusHeading));
    await waitFor(() => {
      const statusBar = screen.getByTestId(selectors.search.statusBar);
      expect(statusBar).toHaveTextContent(`${strings.search.routingStrategy}: lexical-cross-encoder`);
      expect(statusBar).not.toHaveTextContent(RETIRED_CLASSIFIER_LABEL);
    });
  });

  it("builds type facets from the active registry providers", async () => {
    wireDefaults();
    renderWithProviders(<SearchPanel />);
    await waitFor(() => {
      expect(screen.getByTestId(selectors.search.typeFacet({ type: "command" }))).toBeInTheDocument();
      expect(screen.getByTestId(selectors.search.typeFacet({ type: "doc" }))).toBeInTheDocument();
    });
  });

  it("runs a query on submit and renders the unified ranked results + provenance", async () => {
    wireDefaults();
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);

    await user.type(screen.getByTestId(selectors.search.input), "restart a scenario");
    await user.click(screen.getByTestId(selectors.search.submit));

    await waitFor(() => {
      expect(searchApi.runQuery).toHaveBeenCalledWith(
        expect.objectContaining({ query: "restart a scenario", all: false }), expect.any(AbortSignal),
      );
    });
    const results = await screen.findByTestId(selectors.search.results);
    expect(within(results).getByText(HIT_TITLE)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.search.noResults)).not.toBeInTheDocument();
  });

  it("retains ranked results when provider summaries are absent", async () => {
    const rankedTitle = "Ranked-only result";
    wireDefaults();
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      reranked: true,
      ranked: [{ providerId: "docs", id: "ranked-only", title: rankedTitle, snippet: "Returned hit" }],
    }));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    await user.type(screen.getByTestId(selectors.search.input), "find the ranked result");
    await user.click(screen.getByTestId(selectors.search.submit));

    expect(await screen.findByText(rankedTitle)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.search.noResults)).not.toBeInTheDocument();
  });

  it("shows typed missing-part coverage even when the response has no hits", async () => {
    const partLabel = "Find the owning capability";
    wireDefaults();
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [],
      queryParts: [{
        partId: "owner", label: partLabel,
        status: QueryPartEvidence_Status.NOT_ROUTED,
        reason: "ambiguous_provider_evidence",
        evidence: [],
      }],
    }));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    await user.type(screen.getByTestId(selectors.search.input), "find the owning capability and its docs");
    await user.click(screen.getByTestId(selectors.search.submit));

    expect(await screen.findByText(partLabel)).toBeInTheDocument();
    expect(screen.queryByTestId(selectors.search.noResults)).not.toBeInTheDocument();
  });

  it("expand toggle sends all=true and ignores type facets", async () => {
    wireDefaults();
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);

    await user.type(screen.getByTestId(selectors.search.input), "anything");
    await user.click(screen.getByTestId(selectors.search.expandToggle));
    await user.click(screen.getByTestId(selectors.search.submit));

    await waitFor(() => {
      expect(searchApi.runQuery).toHaveBeenCalledWith(
        expect.objectContaining({ all: true, types: [] }), expect.any(AbortSignal),
      );
    });
  });

  it("retries an unchanged query on submit without probing the fleet", async () => {
    wireDefaults();
    vi.mocked(searchApi.runQuery).mockRejectedValueOnce(new Error("offline"));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    await user.type(screen.getByTestId(selectors.search.input), "current state");
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByRole("alert")).toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByTestId(selectors.search.results)).toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(2);
    expect(searchApi.fetchFederationStatus).not.toHaveBeenCalled();
  });

  it("cancels obsolete searches when a different query is submitted", async () => {
    wireDefaults();
    vi.mocked(searchApi.runQuery).mockImplementationOnce(() => new Promise(() => {}));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    const input = screen.getByTestId(selectors.search.input);
    await user.type(input, "first{Enter}");
    await screen.findByTestId(selectors.search.loading);
    const signal = vi.mocked(searchApi.runQuery).mock.calls[0]?.[1];
    await user.clear(input);
    await user.type(input, "second{Enter}");
    await screen.findByTestId(selectors.search.results);
    expect(signal?.aborted).toBe(true);
  });

  it("does not restore an obsolete reply after edits, duplicate submits or page history", async () => {
    wireDefaults();
    let finish = () => {};
    vi.mocked(searchApi.runQuery).mockImplementationOnce(() => new Promise((resolve) => {
      finish = () => resolve(rerankedResponse());
    })).mockResolvedValueOnce(create(QueryResponseSchema));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    const input = screen.getByTestId(selectors.search.input);
    const progress = screen.getByRole("status");
    await user.type(input, "one{Enter}{Enter}");
    expect(progress).toHaveTextContent(strings.search.searching);
    expect(searchApi.runQuery).toHaveBeenCalledTimes(1);
    await user.type(input, " more{Enter}");
    expect(await screen.findByTestId(selectors.search.noResults)).toBeInTheDocument();
    expect(progress).toHaveTextContent(strings.search.noResults);
    await act(async () => { finish(); await Promise.resolve(); });
    expect(screen.queryByText(HIT_TITLE)).not.toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByText(HIT_TITLE)).toBeInTheDocument();
    expect(progress).toHaveTextContent(strings.search.summary);
    expect(progress).not.toHaveTextContent(HIT_TITLE);
    fireEvent(window, new Event("pagehide"));
    fireEvent(window, new Event("pageshow"));
    expect(screen.queryByText(HIT_TITLE)).not.toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(3);
  });

  it("separates a denied refresh from offline failure without disclosing transport details", async () => {
    wireDefaults();
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    const input = screen.getByTestId(selectors.search.input);
    await user.type(input, "private{Enter}");
    expect(await screen.findByText(HIT_TITLE)).toBeInTheDocument();
    vi.mocked(searchApi.runQuery).mockRejectedValueOnce(new ConnectError("sensitive", Code.PermissionDenied));
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByRole("alert")).toHaveTextContent(strings.errors.permission_denied);
    expect(screen.queryByText(HIT_TITLE)).not.toBeInTheDocument();
    expect(input).toHaveValue("private");
    const online = vi.spyOn(navigator, "onLine", "get").mockReturnValue(false);
    try {
      vi.mocked(searchApi.runQuery).mockRejectedValueOnce(new Error("sensitive"));
      await user.click(screen.getByTestId(selectors.search.submit));
      expect(await screen.findByRole("alert")).toHaveTextContent(strings.search.offline);
      expect(screen.getByRole("alert")).not.toHaveTextContent("sensitive");
    } finally {
      online.mockRestore();
    }
    fireEvent(window, new Event("online"));
    expect(searchApi.runQuery).toHaveBeenCalledTimes(3);
  });

  it("clears evidence when a facet changes and describes the submitted scope on an empty reply", async () => {
    wireDefaults();
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    await user.type(screen.getByTestId(selectors.search.input), "check{Enter}");
    expect(await screen.findByText(HIT_TITLE)).toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.search.typeFacet({ type: "doc" })));
    expect(screen.queryByText(HIT_TITLE)).not.toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(1);
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema));
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByTestId(selectors.search.noResults)).toHaveTextContent(strings.search.noResultsTypes);
    await user.click(screen.getByTestId(selectors.search.expandToggle));
    expect(screen.queryByTestId(selectors.search.noResults)).not.toBeInTheDocument();
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(await screen.findByTestId(selectors.search.noResults)).toHaveTextContent(strings.search.noResultsAll);
  });

  it("does not search on an empty query", async () => {
    wireDefaults();
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);
    await user.click(screen.getByTestId(selectors.search.submit));
    expect(searchApi.runQuery).not.toHaveBeenCalled();
  });

  it("surfaces an error state when the query fails", async () => {
    wireDefaults();
    vi.mocked(searchApi.runQuery).mockRejectedValueOnce(new Error("boom"));
    const user = userEvent.setup();
    renderWithProviders(<SearchPanel />);

    await user.type(screen.getByTestId(selectors.search.input), "restart");
    await user.click(screen.getByTestId(selectors.search.submit));

    expect(await screen.findByTestId(selectors.search.error)).toBeInTheDocument();
  });
});

it("preserves a group-only failure instead of suggesting a wider search", async () => {
  const ownerNote = "Owner unavailable";
  wireDefaults();
  vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
    groups: [{ providerId: "offline", degraded: true, note: ownerNote }],
  }));
  const user = userEvent.setup();
  renderWithProviders(<SearchPanel />);
  await user.type(screen.getByTestId(selectors.search.input), "look up a command");
  await user.click(screen.getByTestId(selectors.search.submit));
  expect(await screen.findByText(ownerNote)).toBeInTheDocument();
  expect(screen.queryByTestId(selectors.search.noResults)).not.toBeInTheDocument();
});
