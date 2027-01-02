import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import {
  approveDocHealing,
  autoFixDocs,
  fetchDeepSearchJob,
  fetchDocContent,
  fetchDocHealingJob,
  fetchScenarioDocHealth,
  fetchScenarioDocTree,
  fetchScenarioSummaries,
  rejectDocHealing,
  searchDocFiles,
  searchDocText,
  searchDocUnified,
  startDeepSearch,
  startDocHealing,
} from "./documentationApi";

vi.mock("@vrooli/api-base", () => ({
  resolveApiBase: () => "http://test-base",
  buildApiUrl: (path: string, { baseUrl }: { baseUrl: string }) => `${baseUrl}${path}`,
}));

const response = (body: unknown, options?: { ok?: boolean; status?: number }) =>
  ({
    ok: options?.ok ?? true,
    status: options?.status ?? 200,
    json: vi.fn().mockResolvedValue(body),
  }) as unknown as Response;

const requestBody = (call: unknown[]): unknown => JSON.parse((call[1] as RequestInit).body as string) as unknown;

describe("documentationApi HTTP contracts", () => {
  const fetchMock = vi.fn();

  beforeEach(() => {
    fetchMock.mockReset();
    vi.stubGlobal("fetch", fetchMock);
  });

  afterEach(() => vi.unstubAllGlobals());

  it("fetches and sanitizes scenario summaries, while surfacing API and invalid-list errors", async () => {
    fetchMock.mockResolvedValueOnce(response([
      { name: "alpha", path: "/alpha", doc_count: 4, health_score: 0.9, has_manifest: true, has_readme: false, last_modified: "today" },
      null,
      { name: " ", path: 2, doc_count: Infinity, health_score: "bad", has_manifest: "yes", has_readme: true },
    ]));

    await expect(fetchScenarioSummaries()).resolves.toEqual([
      { name: "alpha", path: "/alpha", doc_count: 4, health_score: 0.9, has_manifest: true, has_readme: false, last_modified: "today" },
      { name: "scenario-3", path: "", doc_count: 0, health_score: 0, has_manifest: false, has_readme: true, last_modified: undefined },
    ]);
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/scenarios");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ cache: "no-store", headers: { "Content-Type": "application/json" } });

    fetchMock.mockResolvedValueOnce(response({ error: "denied" }, { ok: false, status: 403 }));
    await expect(fetchScenarioSummaries()).rejects.toThrow("denied");
    fetchMock.mockResolvedValueOnce(response("not a list"));
    await expect(fetchScenarioSummaries()).rejects.toThrow("Invalid scenario list response");
  });

  it("loads a recursive scenario doc tree and validates the scenario name", async () => {
    fetchMock.mockResolvedValueOnce(response({
      name: "root", path: "/docs", type: "directory", doc_type: "guide", size: 3,
      warning: { type: "missing", message: "Read me", severity: "warning", expected_path: "README.md" },
      children: [{ name: "intro.md", path: "/docs/intro.md", type: "file" }],
    }));
    await expect(fetchScenarioDocTree(" alpha/beta ")).resolves.toEqual({
      name: "root", path: "/docs", type: "directory", doc_type: "guide", size: 3,
      warning: { type: "missing", message: "Read me", severity: "warning", expected_path: "README.md" },
      children: [{ name: "intro.md", path: "/docs/intro.md", type: "file" }],
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/scenarios/alpha%2Fbeta/docs");
    await expect(fetchScenarioDocTree("  ")).rejects.toThrow("Scenario name is required");
    fetchMock.mockResolvedValueOnce(response({ name: "root", children: [null] }));
    await expect(fetchScenarioDocTree("alpha")).rejects.toThrow("Invalid doc tree response");
    fetchMock.mockResolvedValueOnce(response(null));
    await expect(fetchScenarioDocTree("alpha")).rejects.toThrow("Invalid doc tree response");
  });

  it("uses the Connect DocHealth contract and normalizes proto findings and fix categories", async () => {
    fetchMock.mockResolvedValueOnce(response({
      scenarioName: "alpha", healthScore: 0.7, totalDocs: 8,
      misplacedDocs: [null, { actualPath: "docs/guide.md", expectedPath: "README.md", docType: "guide", severity: "DOC_HEALTH_SEVERITY_FAILURE" }],
      missingDocs: [null, { docType: "manifest" }, { docType: " " }], extraDocs: ["extra.md"], temporaryDocs: ["tmp.md"],
      contractFindings: [{ code: "bad_path", message: "Wrong location", path: "docs/x", severity: "DOC_HEALTH_SEVERITY_WARNING" }],
      contentFindings: [{ message: "Body issue", docType: "guide", severity: "DOC_HEALTH_SEVERITY_INFO" }],
      referenceFindings: [{ code: "broken_ref", message: "Missing target", severity: "UNKNOWN" }],
      manifestFindings: "ignored",
    }));

    await expect(fetchScenarioDocHealth(" alpha ")).resolves.toEqual({
      scenario_name: "alpha", health_score: 0.7, total_docs: 8,
      misplaced_docs: [{ actual_path: "docs/guide.md", expected_path: "README.md", doc_type: "guide", severity: "error" }],
      missing_docs: ["manifest"], extra_docs: ["extra.md"], can_auto_fix: true, fix_category: "mixed",
      warnings: [
        { type: "bad_path", message: "Wrong location (docs/x)", severity: "warning" },
        { type: "finding", message: "Body issue [guide]", severity: "info" },
        { type: "broken_ref", message: "Missing target", severity: "warning" },
      ],
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/knowledge_observatory.v1.KnowledgeObservatoryService/DocHealth");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", cache: "no-store", body: JSON.stringify({ scenarioName: "alpha" }) });

    fetchMock.mockResolvedValueOnce(response({}));
    await expect(fetchScenarioDocHealth("alpha")).resolves.toMatchObject({ can_auto_fix: false, fix_category: "none", warnings: [] });
    await expect(fetchScenarioDocHealth(" ")).rejects.toThrow("Scenario name is required");
    fetchMock.mockResolvedValueOnce(response(null));
    await expect(fetchScenarioDocHealth("alpha")).rejects.toThrow("Invalid doc health response");
  });

  it("posts file and text searches and filters malformed result rows", async () => {
    fetchMock.mockResolvedValueOnce(response([
      { path: "/a.md", relative_path: "a.md", size: 12, line_number: 3, content_preview: "preview" },
      { path: "", relative_path: "b.md" }, null,
    ]));
    const filesRequest = { pattern: "*.md", scope: "repo", include_content: true };
    await expect(searchDocFiles(filesRequest)).resolves.toEqual([
      { path: "/a.md", relative_path: "a.md", size: 12, modified_at: undefined, doc_type: undefined, content_preview: "preview", scenario: undefined },
    ]);
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/docs/search/files");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify(filesRequest) });

    fetchMock.mockResolvedValueOnce(response([
      { path: "/a.md", relative_path: "a.md", content: "match", line_number: 7, context_before: "before", context_after: "after" },
      { path: "/bad.md", relative_path: "bad.md", content: " " },
    ]));
    const textRequest = { query: "match", context_lines: 2 };
    await expect(searchDocText(textRequest)).resolves.toEqual([
      { path: "/a.md", relative_path: "a.md", content: "match", line_number: 7, context_before: "before", context_after: "after", scenario: undefined },
    ]);
    expect(fetchMock.mock.calls[1]?.[0]).toBe("http://test-base/api/v1/docs/search/text");
    expect(fetchMock.mock.calls[1]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify(textRequest) });
  });

  it("normalizes unified search results and rejects invalid response envelopes", async () => {
    const request = { query: "needle", use_semantic: true, semantic_namespaces: ["docs"] };
    fetchMock.mockResolvedValueOnce(response({
      results: [null, { source: "semantic", score: 0.8, path: "/x", metadata: { origin: "repo" } }, { source: " " }],
      query: "", took_ms: 15,
    }));
    await expect(searchDocUnified(request)).resolves.toEqual({
      results: [{ source: "semantic", score: 0.8, path: "/x", relative_path: undefined, scenario: undefined, line_number: undefined, snippet: undefined, doc_type: undefined, content: undefined, id: undefined, metadata: { origin: "repo" } }],
      query: "needle", took_ms: 15,
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/docs/search/unified");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify(request) });
    fetchMock.mockResolvedValueOnce(response([]));
    await expect(searchDocUnified(request)).rejects.toThrow("Invalid unified search response");
  });

  it("encodes document content query parameters, defaults sparse data, and validates the path", async () => {
    fetchMock.mockResolvedValueOnce(response({ path: "", content: " ", format: "", size: Infinity, modified_at: "" }));
    await expect(fetchDocContent(" /docs/a file.md ", " html ")).resolves.toEqual({
      path: "/docs/a file.md", content: "", format: "raw", doc_type: undefined, size: 0, modified_at: "",
    });
    const url = new URL(fetchMock.mock.calls[0]?.[0] as string);
    expect(url.pathname).toBe("/api/v1/docs/content");
    expect(url.searchParams.get("path")).toBe("/docs/a file.md");
    expect(url.searchParams.get("format")).toBe("html");
    await expect(fetchDocContent(" ")).rejects.toThrow("Document path is required");
    fetchMock.mockResolvedValueOnce(response("bad"));
    await expect(fetchDocContent("a.md")).rejects.toThrow("Invalid doc content response");
  });

  it("starts deep search and filters incomplete hits, then fetches jobs with encoded IDs", async () => {
    const payload = { query: "needle", max_results: 8, follow_refs: true };
    fetchMock.mockResolvedValueOnce(response({
      job_id: "j1", status: "complete", results: [
        { path: "/a.md", relevance: 0.9, summary: "found", match_reason: "text", references: ["b.md", " "], snippet: "..." },
        { path: "/bad.md", relevance: "high", summary: "bad", match_reason: "text" },
      ],
    }));
    await expect(startDeepSearch(payload)).resolves.toMatchObject({
      job_id: "j1", status: "complete", results: [{ path: "/a.md", relevance: 0.9, summary: "found", match_reason: "text", references: ["b.md"], snippet: "..." }],
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/docs/search/deep");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify(payload) });

    fetchMock.mockResolvedValueOnce(response({ job_id: "", status: "", results: "invalid" }));
    await expect(fetchDeepSearchJob(" job/1 ")).resolves.toEqual({ job_id: "", status: "unknown", progress: undefined, started_at: undefined, completed_at: undefined, error: undefined, results: [] });
    expect(fetchMock.mock.calls[1]?.[0]).toBe("http://test-base/api/v1/docs/search/deep/job%2F1");
    await expect(fetchDeepSearchJob(" ")).rejects.toThrow("Job ID is required");
    fetchMock.mockResolvedValueOnce(response(null));
    await expect(startDeepSearch(payload)).rejects.toThrow("Invalid deep search response");
  });

  it("starts healing with the scenario in the route and normalizes diffs", async () => {
    const payload = { scenario_name: " alpha/beta ", issues: ["missing"], auto_approve: false, dry_run: true };
    fetchMock.mockResolvedValueOnce(response({
      job_id: "h1", scenario_name: "alpha/beta", status: "ready", health_before: 0.4, health_after: 0.8,
      diff: { summary: "move docs", files: [
        { path: "README.md", operation: "move", old_path: "docs/README.md", diff: "@@" },
        { path: "incomplete", operation: "write" }, null,
      ] },
    }));
    await expect(startDocHealing(payload)).resolves.toMatchObject({
      job_id: "h1", scenario_name: "alpha/beta", status: "ready", health_before: 0.4, health_after: 0.8,
      diff: { summary: "move docs", files: [{ path: "README.md", operation: "move", old_path: "docs/README.md", diff: "@@" }] },
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/scenarios/alpha%2Fbeta/docs/heal");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify(payload) });
    await expect(startDocHealing({ scenario_name: " " })).rejects.toThrow("Scenario name is required");
    fetchMock.mockResolvedValueOnce(response(false));
    await expect(startDocHealing({ scenario_name: "alpha" })).rejects.toThrow("Invalid doc healing response");
  });

  it("fetches healing jobs and submits approve/reject actors and reasons", async () => {
    fetchMock.mockResolvedValueOnce(response({ job_id: "h/1", status: "pending" }));
    await expect(fetchDocHealingJob(" h/1 ")).resolves.toMatchObject({ job_id: "h/1", status: "pending" });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/docs/heal/h%2F1");
    await expect(fetchDocHealingJob(" ")).rejects.toThrow("Job ID is required");

    fetchMock.mockResolvedValueOnce(response({ job_id: "h/1", status: "approved" }));
    await approveDocHealing(" h/1 ", " operator ");
    expect(fetchMock.mock.calls[1]?.[0]).toBe("http://test-base/api/v1/docs/heal/h%2F1/approve");
    expect(requestBody(fetchMock.mock.calls[1] ?? [])).toEqual({ actor: "operator" });

    fetchMock.mockResolvedValueOnce(response({ job_id: "h/1", status: "rejected" }));
    await rejectDocHealing("h/1", " ", " stale plan ");
    expect(fetchMock.mock.calls[2]?.[0]).toBe("http://test-base/api/v1/docs/heal/h%2F1/reject");
    expect(requestBody(fetchMock.mock.calls[2] ?? [])).toEqual({ reason: "stale plan" });
    await expect(approveDocHealing(" ")).rejects.toThrow("Job ID is required");
    await expect(rejectDocHealing(" ")).rejects.toThrow("Job ID is required");
  });

  it("posts auto-fix dry-run choice and filters malformed moved/skipped entries", async () => {
    fetchMock.mockResolvedValueOnce(response({
      scenario_name: "alpha", moved: [null, { from_path: "docs/README.md", to_path: "README.md", doc_type: "readme" }, { from_path: "", to_path: "x" }],
      skipped: [{ from_path: "docs/x.md", to_path: "x.md", reason: "exists" }, { from_path: "bad", to_path: "" }],
      health_before: 0.5, health_after: 0.8, dry_run: true,
    }));
    await expect(autoFixDocs(" alpha ", true)).resolves.toEqual({
      scenario_name: "alpha",
      moved: [{ from_path: "docs/README.md", to_path: "README.md", doc_type: "readme" }],
      skipped: [{ from_path: "docs/x.md", to_path: "x.md", doc_type: "", reason: "exists" }],
      health_before: 0.5, health_after: 0.8, dry_run: true,
    });
    expect(fetchMock.mock.calls[0]?.[0]).toBe("http://test-base/api/v1/scenarios/alpha/docs/autofix");
    expect(fetchMock.mock.calls[0]?.[1]).toMatchObject({ method: "POST", body: JSON.stringify({ dry_run: true }) });
    await expect(autoFixDocs(" ")).rejects.toThrow("Scenario name is required");
    fetchMock.mockResolvedValueOnce(response(null));
    await expect(autoFixDocs("alpha")).rejects.toThrow("Invalid auto-fix response");
  });

  it("uses server error messages and status fallbacks across endpoint families", async () => {
    fetchMock.mockResolvedValueOnce(response({ error: "search denied" }, { ok: false, status: 401 }));
    await expect(searchDocFiles({ pattern: "*" })).rejects.toThrow("search denied");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 502 }));
    await expect(searchDocText({ query: "q" })).rejects.toThrow("Doc text search failed: 502");
    fetchMock.mockResolvedValueOnce(response({ error: "unavailable" }, { ok: false, status: 503 }));
    await expect(searchDocUnified({ query: "q" })).rejects.toThrow("unavailable");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 404 }));
    await expect(fetchDocContent("a.md")).rejects.toThrow("Doc content failed: 404");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 500 }));
    await expect(fetchDeepSearchJob("j1")).rejects.toThrow("Deep search status failed: 500");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 500 }));
    await expect(fetchDocHealingJob("h1")).rejects.toThrow("Doc healing status failed: 500");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 409 }));
    await expect(approveDocHealing("h1")).rejects.toThrow("Doc healing approve failed: 409");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 409 }));
    await expect(rejectDocHealing("h1")).rejects.toThrow("Doc healing reject failed: 409");
    fetchMock.mockResolvedValueOnce(response(null, { ok: false, status: 400 }));
    await expect(autoFixDocs("alpha")).rejects.toThrow("Doc auto-fix failed: 400");
  });
});
