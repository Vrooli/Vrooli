/**
 * Fixtures and a fetch stub for the concepts, books and quality endpoints.
 * Tests describe a small catalogue in the server's own shapes and assert on
 * what the screens send back, so they stay tied to the HTTP contract
 * (docs/reference/concepts-and-books-api.md) rather than to component state.
 */
import { vi } from "vitest";

import type {
  BookDetail,
  BookSummary,
  ConceptDetail,
  ConceptSummary,
  ConceptVersion,
  CoverRef,
  Finding,
  Flag,
  PortfolioConfig,
  ProofRecord,
  QualityConfig,
} from "../api/studio";

export const editionId = (seed: string) => seed.repeat(64).slice(0, 64);

export function makeCover(proofId: string, slug: string, overrides: Partial<CoverRef> = {}): CoverRef {
  return {
    proof_id: proofId,
    asset: `covers/${slug}-front.png`,
    cover_slug: slug,
    style_id: `${slug}-style`,
    style_name: slug,
    palette: { paper: "#ffffff", ink: "#121820", accent: "#84b2bd" },
    source: "default",
    ...overrides,
  };
}

export const FACETS = [
  { id: "cover", label: "Cover" },
  { id: "illustration", label: "Illustrations" },
  { id: "prose", label: "Prose" },
  { id: "other", label: "Other" },
];

/**
 * Decide what `matchMedia` answers for the rest of the test. The review panel
 * sits beside the book on a wide screen and becomes a sheet on a narrow one;
 * `wide` picks which of the two a test is about.
 */
export function stubViewport({ wide }: { wide: boolean }) {
  vi.stubGlobal("matchMedia", (query: string): MediaQueryList => ({
    matches: wide && query.includes("min-width"),
    media: query,
    onchange: null,
    addEventListener: () => undefined,
    removeEventListener: () => undefined,
    addListener: () => undefined,
    removeListener: () => undefined,
    dispatchEvent: () => false,
  }));
}

export function makeConcept(key: string, overrides: Partial<ConceptSummary> = {}): ConceptSummary {
  const featured = overrides.featured_edition_id ?? editionId(key.charAt(0));
  return {
    key,
    title: key.split("-").map((word) => word.charAt(0).toUpperCase() + word.slice(1)).join(" "),
    subtitle: null,
    book_type: "picture-book",
    template_id: "picture-book",
    stage: "concept",
    featured_edition_id: featured,
    featured_version: "0.2.0-open-proof",
    edition_ids: [featured],
    version_count: 1,
    page_count: 32,
    updated_at: "2026-12-16T19:54:08Z",
    has_proof: true,
    reviewable: true,
    audit_passed: true,
    posture: "open",
    thumbnail: makeCover(featured, "second"),
    preferred_cover: null,
    review: {
      state: "reviewed", requested: false, open_findings: 0, open_flags: 0, blockers: 0,
      rating: null, priority: 0, reasons: [],
      facets: FACETS.map((facet) => ({ ...facet, open: 0, flagged: 0, rating: null })),
    },
    ...overrides,
  };
}

export function makeVersion(edition: string, overrides: Partial<ConceptVersion> = {}): ConceptVersion {
  return {
    edition_id: edition, version: "0.2.0-open-proof", template_id: "picture-book", book_type: "picture-book",
    kind: "primary", is_featured: true, is_latest: true, has_proof: true, audit_passed: true,
    review_requested: false, posture: "open", rating: null, open_findings: 0, open_flags: 0,
    thumbnail: makeCover(edition, "second"), updated_at: "2026-12-16T19:54:08Z",
    ...overrides,
  };
}

export function makeConceptDetail(summary: ConceptSummary, overrides: Partial<ConceptDetail> = {}): ConceptDetail {
  return { ...summary, versions: [makeVersion(summary.featured_edition_id)], book: null, ...overrides };
}

export function makeProof(edition: string, slugs: readonly string[] = ["first", "second", "third"]): ProofRecord {
  return {
    proof_id: edition, edition_id: edition, title: "Fixture", version: "0.2.0", template_id: "picture-book",
    book_type: "picture-book", page_count: 32,
    covers: slugs.map((slug) => ({
      slug, style_id: `${slug}-style`, style_name: `${slug} style`, front_asset: `covers/${slug}-front.png`,
      wrap_asset: `covers/${slug}-wrap.png`, pdf_asset: `covers/${slug}-cover.pdf`, receipt_asset: `covers/${slug}-receipt.json`,
      contrast: 12.4, palette: { paper: "#ffffff", ink: "#121820", accent: "#a04a2f" },
    })),
    scenes: [],
    spreads: [
      { spread: 1, pages: [5, 6], asset: "spreads/spread-01.png" },
      { spread: 2, pages: [7, 8], asset: "spreads/spread-02.png" },
    ],
    audit: { passed: true, failures: [], warnings: [], gates: [{ id: "files", label: "File hashes match", passed: true, detail: "1 file" }] },
  };
}

export function makeBook(key: string, overrides: Partial<BookSummary> = {}): BookSummary {
  const edition = overrides.edition_id ?? editionId(key.charAt(0));
  return {
    key,
    title: key.split("-").map((word) => word.charAt(0).toUpperCase() + word.slice(1)).join(" "),
    subtitle: null, book_type: "picture-book", template_id: "picture-book",
    edition_id: edition, version: "1.0.0", page_count: 32,
    completed_at: "2026-12-17T18:00:00Z", completed_year: 2026,
    lifecycle: "ready", category: null,
    cover: makeCover(edition, "second", { source: "preferred" }),
    listing_count: 0, primary_listing: null,
    metrics: { units: 0, revenue: { amount: 0, currency: null }, royalties: { amount: 0, currency: null }, reviews: 0, last_event_at: null, evidence: "none" },
    ...overrides,
  };
}

export function makeBookDetail(summary: BookSummary, overrides: Partial<BookDetail> = {}): BookDetail {
  return {
    ...summary, concept_key: summary.key, note: "", listings: [], analytics_sources: [], events: [],
    files: { pdf: true, epub: true, whole_book: true },
    release: { production_ready: true, packet_prepared: false, quality_status: "pass" },
    history: [{ at: summary.completed_at, actor: "local", action: "completed" }],
    ...overrides,
  };
}

export const PORTFOLIO_CONFIG: PortfolioConfig = {
  lifecycle: [
    { id: "ready", label: "Ready to publish", description: "Finished and approved; not yet listed." },
    { id: "published", label: "Published", description: "Listed for sale.", requires_listing: true },
    { id: "archived", label: "Archived", description: "Kept, no longer promoted." },
    { id: "withdrawn", label: "Withdrawn", operator_settable: false },
  ],
  channels: [{ id: "kdp", label: "Amazon KDP" }, { id: "own-site", label: "Own site" }],
  source_kinds: [{ id: "manual", label: "Entered by hand", implemented: true }, { id: "api", label: "Store connection", implemented: false }],
  event_kinds: [{ id: "sale", label: "Sale" }, { id: "royalty", label: "Royalty" }, { id: "review", label: "Review" }],
  groupings: [
    { id: "lifecycle", label: "Status", field: "lifecycle", order: ["published", "ready", "archived"], labels: { published: "Published", ready: "Ready to publish", archived: "Archived" } },
    { id: "type", label: "Type", field: "book_type", order: [], labels: { "picture-book": "Picture book", novel: "Novel" } },
  ],
};

export const QUALITY_CONFIG: QualityConfig = {
  default_posture: "adaptive",
  facets: FACETS,
  finding_kinds: [{ id: "defect", label: "Defect" }, { id: "idea", label: "Idea" }],
  severities: [{ id: "high", label: "High" }, { id: "medium", label: "Medium" }, { id: "note", label: "Note" }],
  decisions: [
    { id: "keep", label: "Keep", description: "Good as it is." },
    { id: "revise", label: "Revise", description: "Needs changes." },
    { id: "reject", label: "Reject" },
  ],
  statuses: [{ id: "open", label: "Open" }, { id: "fixed", label: "Fixed" }],
  flag_statuses: [{ id: "open", label: "Open" }, { id: "resolved", label: "Resolved", closed: true }],
  root_cause_classes: [{ id: "generator", label: "Generator" }],
  postures: { open: { label: "Open", summary: "Skills are a starting point.", use_when: "" } },
  invariants: [],
  trust_states: [],
  trust_policy: { closed_statuses: ["fixed"] },
  auto_flag: { enabled: true, min_severities: ["high"], flag_decisions: ["revise", "reject"], clear_rating: 7 },
  rating_aspects: { overall: { id: "overall", label: "Overall" } },
};

export function makeFinding(id: string, edition: string, overrides: Partial<Finding> = {}): Finding {
  return {
    id, edition_id: edition, actor: "local", facet: "illustration", facets: ["illustration"], kind: "defect", severity: "medium", status: "open",
    scope: { type: "edition" }, title: "Text sits outside the picture", statement: "Text sits outside the picture.",
    desired_outcome: "", decision: "revise", rating: 4, ratings: { overall: 4 }, marks: [], attachments: [],
    root_cause: null, tags: [], fix_edition_id: null,
    resolution_note: "", linked_editions: [], created_at: "2026-12-16T10:00:00Z", updated_at: "2026-12-16T10:00:00Z",
    ...overrides,
  };
}

export interface StudioCall { method: string; path: string; body: unknown }

export interface StudioApiState {
  concepts: ConceptSummary[];
  details?: Record<string, ConceptDetail>;
  proofs?: Record<string, ProofRecord>;
  books?: BookSummary[];
  bookDetails?: Record<string, BookDetail>;
  findings?: Finding[];
  flags?: Flag[];
  portfolio?: PortfolioConfig;
  quality?: QualityConfig;
  /** Answer a write. Return the JSON body, or a `Response` to send an error status. */
  onWrite?: (call: StudioCall) => unknown;
}

/**
 * Stub `fetch` with a small in-memory Book Studio. Returns the list of
 * writes the UI made. Unknown paths fail the test loudly.
 */
export function stubStudioApi(state: StudioApiState): StudioCall[] {
  const calls: StudioCall[] = [];
  const counts = () => ({
    concepts: state.concepts.length,
    awaiting: state.concepts.filter((concept) => concept.review.state === "awaiting").length,
    attention: state.concepts.filter((concept) => concept.review.state === "attention").length,
    books: (state.books ?? []).length,
  });
  const respond = (input: string | URL | Request, init?: RequestInit): Response => {
    const url = new URL(typeof input === "string" ? input : input instanceof URL ? input.href : input.url, window.location.origin);
    const path = url.pathname.replace(/^.*\/api/, "");
    const method = (init?.method ?? "GET").toUpperCase();
    if (method !== "GET") {
      const call: StudioCall = { method, path, body: typeof init?.body === "string" ? JSON.parse(init.body) as unknown : undefined };
      calls.push(call);
      const answer = state.onWrite?.(call) ?? {};
      return answer instanceof Response ? answer : Response.json(answer);
    }
    if (path === "/concepts") return Response.json({ schema_version: 1, counts: counts(), concepts: state.concepts });
    if (path.startsWith("/concepts/")) {
      const key = path.slice("/concepts/".length);
      const summary = state.concepts.find((concept) => concept.key === key);
      const detail = state.details?.[key] ?? (summary ? makeConceptDetail(summary) : undefined);
      return detail ? Response.json(detail) : new Response(null, { status: 404 });
    }
    if (path === "/books") {
      const books = state.books ?? [];
      const byLifecycle: Record<string, number> = {};
      for (const book of books) byLifecycle[book.lifecycle] = (byLifecycle[book.lifecycle] ?? 0) + 1;
      return Response.json({ schema_version: 1, counts: { books: books.length, by_lifecycle: byLifecycle }, books });
    }
    if (path.startsWith("/books/")) {
      const key = path.slice("/books/".length);
      const summary = (state.books ?? []).find((book) => book.key === key);
      const detail = state.bookDetails?.[key] ?? (summary ? makeBookDetail(summary) : undefined);
      return detail ? Response.json(detail) : new Response(null, { status: 404 });
    }
    if (path === "/portfolio/config") return Response.json(state.portfolio ?? PORTFOLIO_CONFIG);
    if (path.startsWith("/proofs/")) {
      const id = path.slice("/proofs/".length);
      return Response.json(state.proofs?.[id] ?? makeProof(id));
    }
    if (path === "/quality/config") return Response.json(state.quality ?? QUALITY_CONFIG);
    if (path.startsWith("/quality/snapshots/") || path.startsWith("/quality/check/")) return new Response(null, { status: 404 });
    if (path === "/quality/findings") {
      const edition = url.searchParams.get("edition");
      const findings = (state.findings ?? []).filter((finding) => !edition || finding.edition_id === edition);
      return Response.json({ findings });
    }
    if (path === "/quality/flags") return Response.json({ flags: state.flags ?? [] });
    if (path === "/quality/causes") return Response.json({ count: 0, open_findings: 0, blockers: 0, causes: [], note: "" });
    if (path === "/quality/trust") return Response.json({ totals: { editions: 0, findings: 0, open_findings: 0, blockers: 0 }, dimensions: {} });
    if (path === "/health" || path.endsWith("/health")) return Response.json({ status: "healthy", service: "book-studio", timestamp: "2026-12-17T00:00:00Z" });
    throw new Error(`Unexpected request: ${method} ${path}`);
  };
  vi.stubGlobal("fetch", vi.fn((input: string | URL | Request, init?: RequestInit) => {
    try {
      return Promise.resolve(respond(input, init));
    } catch (failure) {
      return Promise.reject(failure instanceof Error ? failure : new Error(String(failure)));
    }
  }));
  return calls;
}
