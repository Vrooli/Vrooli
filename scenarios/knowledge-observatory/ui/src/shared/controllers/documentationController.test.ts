import { describe, expect, it } from "vitest";
import {
  buildDocumentationSummaryView,
  buildDocHealthViewModel,
  buildFileSearchViewModel,
  buildScenarioSummaryViews,
  buildTextSearchViewModel,
  buildUnifiedSearchViewModel,
  getHealthTone,
} from "./documentationController";

describe("documentationController", () => {
  it("maps scenario summaries, filters by name or path, and retains source order", () => {
    const views = buildScenarioSummaryViews(
      [
        {
          name: "Prompt Manager",
          path: "scenarios/prompt-manager",
          doc_count: 3,
          health_score: 0.9,
          has_manifest: true,
          has_readme: false,
          last_modified: "2026-12-11T12:00:00Z",
        },
        {
          name: "Knowledge Observatory",
          path: "scenarios/knowledge-observatory",
          doc_count: 1,
          health_score: 0.8,
          has_manifest: false,
          has_readme: true,
          last_modified: "not a date",
        },
        {
          name: "Test Genie",
          path: "scenarios/test-genie",
          doc_count: 0,
          health_score: 0.74,
          has_manifest: false,
          has_readme: false,
        },
      ],
      "  SCENARIOS/KNOWLEDGE  ",
    );

    expect(views).toHaveLength(1);
    expect(views[0]).toMatchObject({
      name: "Knowledge Observatory",
      path: "scenarios/knowledge-observatory",
      docCountLabel: "1 docs",
      healthScoreLabel: "80%",
      healthTone: "medium",
      hasManifest: false,
      hasReadme: true,
      lastModifiedLabel: "Unknown",
    });

    expect(buildScenarioSummaryViews([
      { name: "First", path: "a", doc_count: 1, health_score: 1, has_manifest: false, has_readme: false },
      { name: "Second", path: "b", doc_count: 1, health_score: 1, has_manifest: false, has_readme: false },
    ], "").map(({ name }) => name)).toEqual(["First", "Second"]);
    expect(buildScenarioSummaryViews(undefined, "anything")).toEqual([]);
  });

  it("maps health details without losing issue paths and supplies partial-data defaults", () => {
    const view = buildDocHealthViewModel({
      scenario_name: "docs",
      health_score: 0.72,
      total_docs: 2,
      misplaced_docs: [
        { actual_path: "README.md", expected_path: "docs/README.md", doc_type: "readme", severity: "warning" },
        { actual_path: " ", expected_path: "", doc_type: "", severity: " " },
      ],
      missing_docs: ["docs/API.md"],
      extra_docs: [],
      warnings: [{ type: "missing", message: "API docs missing", severity: "warning" }],
      can_auto_fix: true,
      fix_category: "documentation",
    });

    expect(view).toMatchObject({
      healthScoreLabel: "72%",
      healthTone: "poor",
      totalDocsLabel: "2 docs",
      missingDocs: ["docs/API.md"],
      extraDocs: [],
      warningCount: 1,
      hasIssues: true,
      canAutoFix: true,
      fixCategory: "documentation",
    });
    expect(view.misplacedDocs).toEqual([
      { actualPath: "README.md", expectedPath: "docs/README.md", docType: "readme", severity: "warning" },
      { actualPath: "", expectedPath: "", docType: "", severity: "info" },
    ]);

    expect(buildDocHealthViewModel(undefined)).toMatchObject({
      healthScoreLabel: "0%",
      totalDocsLabel: "0 docs",
      missingDocs: [],
      extraDocs: [],
      misplacedDocs: [],
      warningCount: 0,
      hasIssues: false,
      canAutoFix: false,
      fixCategory: "none",
    });
    expect(buildDocHealthViewModel(null).healthTone).toBe("poor");
  });

  it("maps file-search paths and metadata while keeping duplicate-path hits distinct", () => {
    const view = buildFileSearchViewModel(
      [
        {
          path: "/repo/scenarios/a/README.md",
          relative_path: "scenarios/a/README.md",
          scenario: "a",
          size: 2 * 1024 * 1024,
          doc_type: "readme",
          content_preview: "first preview",
        },
        {
          path: "/repo/scenarios/a/README.md",
          relative_path: "",
          scenario: "",
          size: Number.NaN,
          doc_type: "",
        },
      ],
      "  README  ",
    );

    expect(view).toMatchObject({
      totalResults: 2,
      displayQuery: "README",
      hasResults: true,
      tookMsLabel: "?ms",
    });
    expect(view.results).toEqual([
      {
        id: "/repo/scenarios/a/README.md-0",
        title: "scenarios/a/README.md",
        path: "/repo/scenarios/a/README.md",
        snippet: "first preview",
        meta: ["Scenario: a", "Type: readme", "2.0 MB"],
      },
      {
        id: "/repo/scenarios/a/README.md-1",
        title: "/repo/scenarios/a/README.md",
        path: "/repo/scenarios/a/README.md",
        snippet: undefined,
        meta: [],
      },
    ]);
    expect(buildFileSearchViewModel(undefined, " ")).toMatchObject({
      results: [],
      totalResults: 0,
      displayQuery: "pattern",
      hasResults: false,
    });
  });

  it("maps text matches with line identity and ordered context", () => {
    const view = buildTextSearchViewModel(
      [
        {
          path: "/repo/docs/guide.md",
          relative_path: "docs/guide.md",
          scenario: "docs",
          line_number: 12,
          context_before: "before",
          content: "match",
          context_after: "after",
        },
        {
          path: "/repo/docs/guide.md",
          relative_path: "",
          content: "other match",
        },
      ],
      "  identity  ",
    );

    expect(view.displayQuery).toBe("identity");
    expect(view.results).toEqual([
      {
        id: "/repo/docs/guide.md-0",
        title: "docs/guide.md",
        path: "/repo/docs/guide.md",
        snippet: "before\nmatch\nafter",
        meta: ["Scenario: docs", "Line: 12"],
      },
      {
        id: "/repo/docs/guide.md-1",
        title: "/repo/docs/guide.md",
        path: "/repo/docs/guide.md",
        snippet: "other match",
        meta: [],
      },
    ]);
  });

  it("uses unified source identity and falls back cleanly for incomplete results", () => {
    const view = buildUnifiedSearchViewModel(
      {
        query: "  ",
        took_ms: 0,
        results: [
          {
            id: "semantic:1",
            source: "semantic",
            path: "/repo/docs/guide.md",
            relative_path: "docs/guide.md",
            scenario: "docs",
            line_number: 7,
            snippet: "preferred snippet",
            content: "fallback content",
            doc_type: "guide",
            score: 0.825,
          },
          { id: "catalog:2", source: "catalog", content: "content only", score: Number.NaN },
          { source: "text" },
        ],
      },
      "  fallback query ",
    );

    expect(view).toMatchObject({
      totalResults: 3,
      displayQuery: "fallback query",
      tookMsLabel: "?ms",
      hasResults: true,
    });
    expect(view.results).toEqual([
      {
        id: "/repo/docs/guide.md",
        title: "docs/guide.md",
        path: "/repo/docs/guide.md",
        snippet: "preferred snippet",
        meta: ["Source: semantic", "Scenario: docs", "Line: 7", "Type: guide"],
        scoreLabel: "82.5%",
        sourceLabel: "semantic",
      },
      {
        id: "catalog:2",
        title: "catalog:2",
        path: "",
        snippet: "content only",
        meta: ["Source: catalog"],
        scoreLabel: undefined,
        sourceLabel: "catalog",
      },
      {
        id: "2",
        title: "Result 3",
        path: "",
        snippet: undefined,
        meta: ["Source: text"],
        scoreLabel: undefined,
        sourceLabel: "text",
      },
    ]);
    expect(buildUnifiedSearchViewModel(null, " ")).toMatchObject({
      results: [],
      totalResults: 0,
      displayQuery: "query",
      hasResults: false,
      tookMsLabel: "?ms",
    });
  });

  it("uses inclusive health-tone boundaries", () => {
    expect(getHealthTone(0.9)).toBe("good");
    expect(getHealthTone(0.75)).toBe("medium");
    expect(getHealthTone(0.749)).toBe("poor");
    expect(buildDocumentationSummaryView(undefined)).toMatchObject({
      totalScenarios: 0,
      coverageLabel: "0 of 0 documented",
      coveragePercentLabel: "0%",
      manifestCoverageLabel: "0% have manifests",
      lastModifiedLabel: "Unknown",
    });

    expect(buildDocumentationSummaryView([
      { name: "older", path: "a", doc_count: 4, health_score: 0.8, has_manifest: true, has_readme: false, last_modified: "2026-12-10" },
      { name: "newer", path: "b", doc_count: 0, health_score: 0.6, has_manifest: false, has_readme: true, last_modified: "2026-12-12" },
      { name: "no date", path: "c", doc_count: 2, health_score: 0, has_manifest: false, has_readme: false },
    ])).toMatchObject({
      totalScenarios: 3,
      coverageLabel: "2 of 3 documented",
      coveragePercentLabel: "67%",
      coverageTone: "poor",
      averageHealthLabel: "47%",
      averageHealthTone: "poor",
      manifestCoverageLabel: "33% have manifests",
      lastModifiedLabel: new Date("2026-12-12").toLocaleDateString(),
    });
  });
});
