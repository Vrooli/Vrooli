import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import {
  QueryPartEvidenceSchema,
  QueryPartEvidence_Source,
  QueryPartEvidence_Status,
  QueryResponseSchema,
} from "@vrooli/proto-types/search-hub/v1/routing/routing_pb";

import { setLocale, i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import * as searchApi from "../../api/search";
import { ScenarioEvidencePanel } from "./ScenarioEvidencePanel";

vi.mock("../../api/search", () => ({ runQuery: vi.fn() }));

const copy = strings.scenarioEvidence;
beforeEach(() => setLocale("en"));

describe("ScenarioEvidencePanel", () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it.each(["ja", "ar"] as const)("localizes evidence without changing the routed query in %s", async (locale) => {
    await setLocale(locale);
    vi.mocked(searchApi.runQuery).mockResolvedValueOnce(create(QueryResponseSchema));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox", { name: i18n.t(copy.name) }), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
    expect(await screen.findAllByText(i18n.t(copy.missing))).toHaveLength(2);
    expect(searchApi.runQuery).toHaveBeenCalledWith(expect.objectContaining({
      query: "cached maturity score and requirement status for search-hub",
      scope: "scenario:search-hub",
    }), expect.any(AbortSignal));
  });

  it("joins scoped cached maturity and requirement evidence while keeping execution proof separate", async () => {
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [
        { providerId: "scenario-completeness-scoring.requirements", hits: [{ id: "score:search-hub", title: "search-hub cached maturity", snippet: "Cached maturity rung", metadata: { scenario: "search-hub", source: "ScoreService.GetScore", basis: "cached_artifacts", calculated_at: "2026-11-24T10:00:00Z", tree_digest: "abc123", freshness: { currentDigest: "td:new", phases: [{ phase: "unit", verdict: "stale", lastDigest: "td:old" }] } } }] },
        { providerId: "test-genie.requirements", hits: [{ id: "requirements:search-hub", title: "search-hub requirement status", snippet: "Recorded requirement summary", metadata: { scenario: "search-hub", status: "complete", live_status: "unknown", source: { owner: "Test Genie", generatedAt: "2026-11-24T09:00:00Z", path: "requirements/search-hub.json", currentRunVerified: false } } }] },
      ],
    }));

    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));

    await waitFor(() => expect(searchApi.runQuery).toHaveBeenCalledWith(expect.objectContaining({
      types: ["requirements"],
      scope: "scenario:search-hub",
      all: false,
    }), expect.any(AbortSignal)));
    expect(await screen.findByText(/^2026-11-24T10:00:00Z$/)).toBeInTheDocument();
    expect(screen.getByText(/^abc123$/)).toBeInTheDocument();
    expect(screen.getAllByText(i18n.t(copy.match, { actual: "search-hub" }))).toHaveLength(2);
    expect(screen.getByText(/unit: stale \(recorded digest td:old\)/)).toBeInTheDocument();
    expect(screen.getByText(/^2026-11-24T09:00:00Z$/)).toBeInTheDocument();
    expect(screen.getByText(/This requirement snapshot does not verify a current run/)).toBeInTheDocument();
  });

  it("keeps missing and degraded owners explicitly unknown", async () => {
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [{
        providerId: "test-genie.requirements",
        note: "owner timeout",
        degradations: [{ leg: "semantic", reason: "timeout", detail: "semantic leg timed out" }],
      }],
      degraded: true,
      degradations: [{ component: "provider", providerId: "test-genie.requirements", reason: "timeout", detail: "provider endpoint unavailable" }],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
    expect(await screen.findByText(/Provider degraded: owner timeout/)).toBeInTheDocument();
    expect(screen.getByText(/^semantic: semantic leg timed out$/)).toBeInTheDocument();
    expect(screen.getByText(/provider: test-genie.requirements: timeout: provider endpoint unavailable/)).toBeInTheDocument();
    expect(screen.getByText(/UNKNOWN: no response from this owner/)).toBeInTheDocument();
  });

  it("refuses to join mismatched or unidentified owner rows and keeps snapshot time separate from freshness", async () => {
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [
        { providerId: "scenario-completeness-scoring.requirements", hits: [{ id: "score:other", title: "other cached score", metadata: { scenario: "other-scenario", maturity: "R3", tree_digest: "old" } }] },
        { providerId: "test-genie.requirements", hits: [{ id: "requirements:unknown", title: "unidentified recorded requirements", metadata: { status: "complete", source: { owner: "Test Genie", generatedAt: "2026-11-24T08:00:00Z" } } }] },
      ],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
    expect(await screen.findByText(/MISMATCH: other-scenario cannot be joined with search-hub/)).toBeInTheDocument();
    expect(screen.getByText(/UNKNOWN. The owner supplied no comparable scenario identifier/)).toBeInTheDocument();
    expect(screen.getByText(/Only the owner can confirm whether it reflects the current scenario files/)).toBeInTheDocument();
  });

  it("uses one four-source budget across both owner cards", async () => {
    const hits = (providerId: string, prefix: string) => Array.from({ length: 3 }, (_, index) => ({
      providerId,
      id: `${prefix}-${index + 1}`,
      title: `${prefix} result ${index + 1}`,
      path: `scenarios/search-hub/${prefix}-${index + 1}.json`,
      metadata: { scenario: "search-hub" },
    }));
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [
        { providerId: "scenario-completeness-scoring.requirements", count: 3, hits: hits("scenario-completeness-scoring.requirements", "maturity") },
        { providerId: "test-genie.requirements", count: 3, hits: hits("test-genie.requirements", "requirements") },
      ],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));

    expect(await screen.findByText(/^maturity result 1$/)).toBeInTheDocument();
    expect(screen.getByText(/^maturity result 2$/)).toBeInTheDocument();
    expect(screen.getByText(/^maturity result 3$/)).toBeInTheDocument();
    expect(screen.getByText(/^requirements result 1$/)).toBeInTheDocument();
    expect(screen.queryByText(/^requirements result 2$/)).not.toBeInTheDocument();
    expect(screen.queryByText(/^requirements result 3$/)).not.toBeInTheDocument();
    expect(screen.getByText(/Additional sources omitted: 2/)).toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(1);
  });

  it("deduplicates the same source across owner cards and names the visible owner", async () => {
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [
        { providerId: "scenario-completeness-scoring.requirements", hits: [{ id: "maturity-hit", title: "Shared source record", path: "scenarios/search-hub/evidence.json#L1", metadata: { scenario: "search-hub" } }] },
        { providerId: "test-genie.requirements", hits: [{ id: "requirements-hit", title: "Shared source record from Test Genie", path: "scenarios/search-hub/evidence.json#L20", metadata: { scenario: "search-hub" } }] },
      ],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));

    expect(await screen.findByText(/^Shared source record$/)).toBeInTheDocument();
    expect(screen.queryByText(/^Shared source record from Test Genie$/)).not.toBeInTheDocument();
    expect(screen.getByText(i18n.t(copy.duplicate, { owner: i18n.t(copy.maturity) }))).toBeInTheDocument();
  });

  it("keeps missing and over-budget request parts visible with their hit disposition", async () => {
    const hits = Array.from({ length: 5 }, (_, index) => ({
      providerId: "scenario-completeness-scoring.requirements",
      id: `score-${index + 1}`,
      title: `Score evidence ${index + 1}`,
      path: `scenarios/search-hub/score-${index + 1}.json`,
    }));
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [{ providerId: "scenario-completeness-scoring.requirements", count: 5, hits }],
      queryParts: [
        create(QueryPartEvidenceSchema, {
          partId: "missing",
          label: "Find the current requirement owner",
          status: QueryPartEvidence_Status.NOT_ROUTED,
          reason: "ambiguous_provider_evidence",
        }),
        create(QueryPartEvidenceSchema, {
          partId: "score",
          label: "Read cached maturity basis",
          status: QueryPartEvidence_Status.CANDIDATES_RETURNED,
          searchedProviderIds: ["scenario-completeness-scoring.requirements"],
          evidence: [{ providerId: "scenario-completeness-scoring.requirements", groupIndex: 0, hitIndex: 4, hitId: "score-5" }],
        }),
      ],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));

    const parts = await screen.findAllByTestId("scenario-evidence-query-part");
    expect(parts[0]).toHaveTextContent(/Find the current requirement owner.*Not routed/);
    expect(parts[0]).toHaveTextContent(/owner is ambiguous/);
    expect(parts[1]).toHaveTextContent(/Read cached maturity basis.*Candidates returned/);
    expect(screen.getByText(/supporting hit\(s\) omitted by the shared display budget/)).toBeInTheDocument();
    expect(screen.queryByText(/^Score evidence 5$/)).not.toBeInTheDocument();
  });

  it("counts distinct task evidence and unresolved references in owner coverage", async () => {
    const hits = Array.from({ length: 5 }, (_, index) => ({
      providerId: "scenario-completeness-scoring.requirements",
      id: `score-${index + 1}`,
      title: `Score evidence ${index + 1}`,
      path: `scenarios/search-hub/score-${index + 1}.json`,
      metadata: { scenario: "search-hub" },
    }));
    const reference = (hitIndex: number, hitId: string) => ({
      providerId: "scenario-completeness-scoring.requirements", groupIndex: 0, hitIndex, hitId,
    });
    const duplicateShown = reference(0, "score-1");
    const duplicateOmitted = reference(4, "score-5");
    const duplicateUnresolved = reference(5, "stale-hit");
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [{ providerId: "scenario-completeness-scoring.requirements", count: 5, hits }],
      queryParts: [create(QueryPartEvidenceSchema, {
        partId: "score", label: "Read cached maturity basis", status: QueryPartEvidence_Status.CANDIDATES_RETURNED,
        evidence: [duplicateShown, duplicateShown, duplicateOmitted, duplicateOmitted, duplicateUnresolved, duplicateUnresolved],
      })],
    }));
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));

    const part = await screen.findByTestId("scenario-evidence-query-part");
    expect(part).toHaveTextContent(/Supporting results shown: 1/);
    expect(part).toHaveTextContent(/1 unique supporting hit\(s\) omitted by the shared display budget/);
    expect(part).toHaveTextContent(/Unresolved result references: 1/);
  });
});

describe("Scenario evidence gaps", () => {
  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  function loadEvidence() {
    renderWithProviders(<ScenarioEvidencePanel />);
    fireEvent.change(screen.getByRole("textbox"), { target: { value: "search-hub" } });
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
  }

  it("discards an earlier success during a refresh and after a failed retry", async () => {
    vi.mocked(searchApi.runQuery).mockResolvedValueOnce(create(QueryResponseSchema, {
      groups: [{ providerId: "test-genie.requirements", hits: [{ id: "old", title: "Withdrawn assertion", metadata: {scenario:"search-hub"} }] }],
    }));
    loadEvidence();
    expect(await screen.findByText(/^Withdrawn assertion$/)).toBeInTheDocument();
    vi.mocked(searchApi.runQuery).mockRejectedValueOnce(new Error("private failure"));
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
    expect(screen.queryByText(/^Withdrawn assertion$/)).not.toBeInTheDocument();
    expect(await screen.findByRole("alert")).not.toHaveTextContent("private failure");
    expect(screen.queryByText(/^Withdrawn assertion$/)).not.toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(2);
  });

  it("cancels scope reads as soon as the draft changes", () => {
    vi.mocked(searchApi.runQuery).mockImplementationOnce(() => new Promise(() => {}));
    loadEvidence();
    const signal = vi.mocked(searchApi.runQuery).mock.calls[0]?.[1];
    fireEvent.change(screen.getByRole("textbox"), {target: {value: "other"}});
    expect(signal?.aborted).toBe(true);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(1);
  });

  it("announces failure and retries the same scenario without changing the input", async () => {
    vi.mocked(searchApi.runQuery).mockRejectedValue(new Error("offline"));
    loadEvidence();
    expect(await screen.findByRole("alert")).toHaveTextContent(i18n.t(strings.search.error));
    expect(screen.queryByText(/No matching evidence/)).not.toBeInTheDocument();
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      groups: [{ providerId: "test-genie.requirements" }],
    }));
    fireEvent.click(screen.getByRole("button", { name: i18n.t(copy.load) }));
    expect(await screen.findByText(/No matching evidence/)).toBeInTheDocument();
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
    expect(searchApi.runQuery).toHaveBeenCalledTimes(2);
  });

  it("distinguishes pending, empty and degraded responses and explains unrouted parts", async () => {
    const providerId = "test-genie.requirements";
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      partial: true,
      pendingProviders: 1,
      groups: [{ providerId: "scenario-completeness-scoring.requirements" }, { providerId }],
      degradations: [{ providerId, leg: "index", reason: "timeout", fallbackActive: true }],
      queryParts: [
        { partId: "owner", source: QueryPartEvidence_Source.DERIVED_SEGMENT, degraded: true, partial: true,
          reason: "no_positive_provider_evidence", status: QueryPartEvidence_Status.NOT_ROUTED },
        { label: "split", reason: "ambiguous_lexical_boundary" },
        { label: "receipt", status: QueryPartEvidence_Status.CANDIDATES_RETURNED, reason: "receipt_pending" },
      ],
    }));
    loadEvidence();
    expect((await screen.findByText(/Coverage is partial; 1 provider/)).closest('[role="status"]')).toBeInTheDocument();
    expect(screen.getByText(/Fallback active/)).toBeInTheDocument();
    expect(screen.getByText(/No matching evidence returned/)).toBeInTheDocument();
    expect(screen.getByText(/Provider degraded: reason unavailable/)).toBeInTheDocument();
    expect(screen.getByText(/index: timeout/)).toBeInTheDocument();
    const parts = screen.getAllByTestId("scenario-evidence-query-part");
    expect(parts[0]).toHaveTextContent(/owner: Not routed.*derived.*Degraded part coverage.*Partial part coverage.*No provider/);
    expect(parts[1]).toHaveTextContent(/Status unavailable.*tied owner boundary/);
    expect(parts[2]).toHaveTextContent(/receipt_pending.*No result reference supplied/);
  });

  it("counts unresolved identities once and keeps a verified flag distinct from an actual receipt", async () => {
    const providerId = "test-genie.requirements";
    const hit = { providerId, id: "snapshot", metadata: { source: { currentRunVerified: true } } };
    vi.mocked(searchApi.runQuery).mockResolvedValue(create(QueryResponseSchema, {
      ranked: [hit],
      queryParts: [{
        label: "verification", status: QueryPartEvidence_Status.CANDIDATES_RETURNED,
        evidence: [
          { rankedIndex: 0, hitId: hit.id },
          { rankedIndex: 0, hitId: "stale" }, { rankedIndex: 0, hitId: "stale" },
          { groupIndex: 2, hitIndex: 0 }, { providerId: "other" },
        ],
      }],
    }));
    loadEvidence();
    expect(await screen.findByText(/owner reports verification.*did not include a saved execution record/)).toBeInTheDocument();
    expect(screen.getByTestId("scenario-evidence-query-part")).toHaveTextContent(/Supporting results shown: 1.*Unresolved result references: 3/);
  });
});
