import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { QualityReview } from "./QualityReview";

afterEach(() => vi.unstubAllGlobals());

const edition = "a".repeat(64);
const second = "b".repeat(64);
const findingID = "c".repeat(32);
const config = {
  schema_version: 1,
  default_posture: "adaptive",
  facets: [{ id: "cover", label: "Cover" }, { id: "interior", label: "Interior" }],
  finding_kinds: [{ id: "defect", label: "Defect" }, { id: "preference", label: "Preference" }],
  severities: [{ id: "high", label: "High" }, { id: "medium", label: "Medium" }],
  decisions: [{ id: "revise", label: "Revise" }, { id: "keep", label: "Keep" }],
  statuses: [{ id: "open", label: "Open" }, { id: "fixed", label: "Fixed" }],
  root_cause_classes: [{ id: "style-data", label: "Style data" }],
  postures: {
    adaptive: { label: "Adaptive", summary: "Use skills as a start", use_when: "default" },
    unrecorded: { label: "Unrecorded", summary: "Historical", use_when: "old" },
  },
  invariants: [],
  trust_states: [],
  trust_policy: { closed_statuses: ["fixed", "verified", "accepted", "wontfix", "duplicate"], high_severities: ["blocker", "high"] },
  auto_flag: { enabled: true, min_severities: ["blocker", "high"], flag_decisions: ["revise", "reject"] },
};
const snapshotSummary = {
  snapshot_id: "s1", edition_id: edition, book_key: "the-lantern-hour", is_latest: true,
  review_requested: true,
  title: "The Lantern Hour", version: "0.1.0",
  template_id: "prompt-journal", book_type: "prompt-journal", posture: "adaptive",
  cover_style_ids: ["quiet-journal-cover"], illustration_style_ids: ["editorial-ink-line-illustration"],
  models: ["flux-2-klein-4b"], routes: ["image-tools-ai"], audit_passed: true, unknown_count: 1, feature_count: 14,
};
const secondSummary = {
  ...snapshotSummary, snapshot_id: "s2", edition_id: second, book_key: "second-book", title: "Second Book", version: "0.2.0",
  posture: "unrecorded", unknown_count: 0, is_latest: true, review_requested: true,
};
const oldEdition = "d".repeat(64);
const olderSummary = {
  ...snapshotSummary, snapshot_id: "s0", edition_id: oldEdition, book_key: "the-lantern-hour", is_latest: false,
  version: "0.0.9", audit_passed: false, review_requested: false, unknown_count: 3,
};
const snapshot = {
  snapshot_id: "s1",
  edition_id: edition,
  book: {
    title: "The Lantern Hour", subtitle: "A quiet journal", version: "0.1.0", template_id: "prompt-journal",
    book_type: "prompt-journal", engine_package_version: "0.1.0", author: "Matt Halloran", page_count: 24,
  },
  brief: {},
  recipe: {
    styles: {
      covers: [{
        name: "v1", style_id: "quiet-journal-cover", style_name: "Quiet Journal", route: "image-tools-ai",
        seed: 42, form: [{ axis: "palette", value: "oat", source: "set" }],
        fonts: { display: { id: "literata", family: "Literata" } },
      }],
      illustrations: [{
        id: "scene-1", style_id: "editorial-ink-line-illustration", style_name: "Editorial Ink",
        route: "image-tools-ai", model: "flux-2-klein-4b", tier: "local-gpu", job_id: "job-42", seed: 7,
        spreads: ["s-01"], form: [{ axis: "palette", value: "ink", source: "random" }],
      }],
    },
    forms: [{ role: "cover", item: "v1", style_id: "quiet-journal-cover", axes: [{ axis: "palette", value: "oat", source: "set" }] }],
    routes: ["image-tools-ai"], models: ["flux-2-klein-4b"],
    fonts: [{ id: "literata", family: "Literata", license: "OFL-1.1" }],
  },
  guidance: {
    posture: "adaptive",
    skills: [{ id: "book-studio-book-design", revision: 2, usage: "applied" }],
    deviations: [{ note: "Used a larger title than the default" }],
    invariants: [], recorded: true,
  },
  execution: { generation_dates: ["2026-12-16"], generation_run_count: 2, generation_runs: [], physical_proof: ["not_run"] },
  evidence: { audit: { present: true, passed: true, failures: [], warnings: ["cover legibility notice"], checks: {} }, composition: {} },
  features: {},
  unknowns: ["guidance: posture was recorded"],
};
const finding = {
  id: findingID, edition_id: edition, edition_title: "The Lantern Hour", facet: "cover", kind: "defect",
  severity: "high", status: "open", scope: { type: "edition" }, title: "Cover title too small",
  statement: "The cover title is too small at thumbnail size.", desired_outcome: "Readable title",
  evidence: [], decision: "revise", rating: 6, root_cause: { class: "style-data", shared_entity: "cover-style:paper-essay-cover" },
  tags: [], fix_edition_id: second, resolution_note: "", linked_editions: [],
  created_at: "2026-12-16T00:00:00Z", updated_at: "2026-12-16T00:00:00Z", history: [],
};
const flag = {
  id: "f".repeat(32), finding_id: findingID, finding_title: "Cover title too small",
  finding_facet: "cover", finding_severity: "high", edition_id: edition,
  edition_title: "The Lantern Hour", edition_version: "0.1.0", score: 6.25,
  why: "shared cover style: quiet-journal-cover", status: "open", note: "", resolution_note: "",
  created_at: "2026-12-16T00:00:00Z", updated_at: "2026-12-16T00:00:00Z",
};
const proofSummary = {
  proof_id: edition, title: "The Lantern Hour", version: "0.1.0", template_id: "prompt-journal",
  audit_passed: true, cover_front: "covers/v1-front.png", cover_count: 1, scene_count: 1, spread_count: 2,
};
const proof = {
  proof_id: edition, title: "The Lantern Hour", version: "0.1.0",
  covers: [{ slug: "v1", style_id: "quiet-journal-cover", style_name: "Quiet Journal", front_asset: "covers/v1-front.png" }],
  spreads: [], preview: { contact_sheet: "contact-sheet.png" },
};
const trust = {
  totals: { editions: 2, findings: 1, open_findings: 1, blockers: 0, ratings: 1, calibrated_ratings: 1 },
  dimensions: {
    templates: { count: 1, items: [{ id: "prompt-journal", editions: 2, audit_passed: 2, audit_failed: 0, open_findings: 1, open_blockers: 0, trust_state: "audit-passed", ratings: { count: 1, calibrated_count: 1, average: 8, calibrated_average: 8 }, reasons: ["2 retained edition(s), 2 audit-passed"] }] },
    cover_styles: { count: 1, items: [{ id: "quiet-journal-cover", editions: 1, audit_passed: 1, audit_failed: 0, open_findings: 0, open_blockers: 0, trust_state: "experimental", ratings: { count: 1, calibrated_count: 1, average: 4, calibrated_average: 4 }, reasons: ["mean 4.00/10"] }] },
  },
};
const check = {
  edition_id: edition, snapshot_id: "s1", status: "warn",
  own_count: 1, shared_count: 1, open_count: 2, blocker_count: 0,
  own_findings: [{ id: findingID, title: "Cover title too small", statement: "Too small", facet: "cover", kind: "defect", severity: "high", status: "open", edition_id: edition, scope: "own", matched: [], why: "recorded on this exact edition" }],
  shared_findings: [{ id: "e".repeat(32), title: "Shared cover contrast", statement: "Contrast low", facet: "cover", kind: "defect", severity: "high", status: "open", edition_id: second, edition_title: "Second Book", edition_version: "0.2.0", scope: "shared", matched: [], why: "confirmed shared entity: quiet-journal-cover" }],
  warnings: ["Provenance unknown: guidance"],
  summary: "1 own and 1 shared open finding(s); 0 blocker(s); 1 provenance warning(s).",
};
const propagation = {
  finding_id: findingID, count: 1, note: "Candidates share features",
  candidates: [{ edition_id: second, title: "Second Book", version: "0.2.0", template_id: "prompt-journal",
    audit_passed: true, open_findings: 0, open_blockers: 0, already_linked: false, score: 6.25, why: "shared cover style: quiet-journal-cover" }],
};
const causes = {
  schema_version: 1, count: 1, open_findings: 1, blockers: 0,
  note: "Groups open findings by shared root cause.",
  causes: [{
    key: "cover-style:paper-essay-cover", kind: "shared_entity", label: "Cover style: paper-essay-cover",
    class: "style-data", classes: ["style-data"], owner: "asset-generation", owners: ["asset-generation"],
    facets: ["cover"], open_findings: 1, blockers: 0, high_severities: 1, affected_edition_count: 2,
    affected_editions: [
      { edition_id: edition, title: "The Lantern Hour", version: "0.1.0", audit_passed: true, scopes: ["own"], finding_ids: [findingID] },
      { edition_id: second, title: "Second Book", version: "0.2.0", audit_passed: true, scopes: ["shared"], finding_ids: [findingID] },
    ],
    findings: [{ id: findingID, title: "Cover title too small", statement: "Too small", facet: "cover", kind: "defect", severity: "high", status: "open", decision: "revise", edition_id: edition, edition_title: "The Lantern Hour", edition_version: "0.1.0" }],
    latest_at: "2026-12-16T00:00:00Z",
  }],
};
const verification = {
  finding_id: findingID, finding_status: "open", status: "ready_for_review",
  base: { edition_id: edition, title: "The Lantern Hour", version: "0.1.0", snapshot_id: "s1" },
  fix: { edition_id: second, title: "Second Book", version: "0.2.0", snapshot_id: "s2" },
  checks: [{ id: "fix_edition_audit_passed", passed: true, detail: "fix edition automated audit passed=True" }],
  relevant_features: ["cover_styles"],
  relevant_changes: [{ feature: "cover_styles", from: ["paper-essay-cover"], to: ["quiet-journal-cover"], changed: true }],
  changed_features: ["cover_styles"],
  cause_absent_from_fix: true,
  fix_check: { status: "pass", own_count: 0, shared_count: 0, open_count: 0, blocker_count: 0, warnings: [] },
  diff_summary: "1 changed feature(s)",
  note: "Signals support operator re-review of the exact fix edition.",
};

it("organizes book review by concept and edition, then creates a finding", async () => {
  let posted: Record<string, unknown> | null = null;
  let patched: Record<string, unknown> | null = null;
  const respond = (value: unknown, status = 200) => Promise.resolve(Response.json(value, { status }));
  const bodyText = (init?: RequestInit): string => typeof init?.body === "string" ? init.body : "{}";
  const requestedSnapshots: string[] = [];
  vi.stubGlobal("fetch", vi.fn((url: string, init?: RequestInit): Promise<Response> => {
    const path = new URL(url, window.location.origin).pathname;
    if (path.endsWith("/quality/config")) return respond(config);
    if (path.endsWith("/quality/snapshots")) return respond({ count: 3, snapshots: [snapshotSummary, secondSummary, olderSummary] });
    if (path.endsWith("/quality/findings") && init?.method === "POST") {
      posted = JSON.parse(bodyText(init)) as Record<string, unknown>;
      return respond({ ...finding, ...posted, id: "d".repeat(32), statement: posted.statement,
        auto_flags_created: 1, auto_flagged_edition_ids: [second] }, 201);
    }
    if (path.endsWith("/quality/findings")) return respond({ count: 1, findings: [finding] });
    if (path.endsWith("/quality/flags")) return respond({ count: 1, flags: [flag] });
    if (path.endsWith("/quality/prompt")) return respond({ posture: "adaptive", prompt: "Start from the skills and act like a working book designer." });
    if (path.endsWith("/quality/trust")) return respond(trust);
    if (path.endsWith("/proofs")) return respond({ count: 1, proofs: [proofSummary] });
    if (path.endsWith(`/quality/snapshots/${edition}`)) { requestedSnapshots.push(edition); return respond(snapshot); }
    if (path.endsWith(`/quality/snapshots/${second}`)) return respond({ ...snapshot, snapshot_id: "s2", edition_id: second, book: { ...snapshot.book, title: "Second Book", version: "0.2.0" } });
    if (path.endsWith(`/quality/check/${edition}`)) return respond(check);
    if (path.endsWith("/quality/causes")) return respond(causes);
    if (path.endsWith(`/quality/verify/${findingID}`)) return respond(verification);
    if (path.endsWith(`/proofs/${edition}`)) return respond(proof);
    if (path.endsWith(`/quality/findings/${findingID}/propagation`)) return respond(propagation);
    if (path.endsWith(`/quality/findings/${findingID}`) && init?.method === "PATCH") {
      patched = JSON.parse(bodyText(init)) as Record<string, unknown>;
      return respond({ ...finding, ...patched });
    }
    if (path.endsWith(`/quality/flags/${flag.id}`) && init?.method === "PATCH") {
      return respond({ ...flag, ...(JSON.parse(bodyText(init)) as Record<string, unknown>) });
    }
    return Promise.reject(new Error(`Unexpected request ${init?.method ?? "GET"} ${path}`));
  }));
  const user = userEvent.setup();
  renderWithProviders(<QualityReview />);

  // The review defaults to the featured proof edition, not the oldest stored edition.
  expect((await screen.findAllByText(/The Lantern Hour/)).length).toBeGreaterThan(0);
  expect(await screen.findByText(strings.quality.proofedBooksHeading)).toBeInTheDocument();
  expect(screen.getAllByTestId(selectors.quality.card)).toHaveLength(2);
  expect(requestedSnapshots).toContain(edition);
  expect(requestedSnapshots).not.toContain(oldEdition);
  const reader = screen.getByTitle(/quality\.readerLabel/);
  expect(reader).toHaveAttribute("src", expect.stringContaining(`/editions/${edition}/proof/whole-book?view=inline#page=1`));
  await user.click(screen.getByRole("button", { name: strings.quality.readerNext }));
  expect(reader).toHaveAttribute("src", expect.stringContaining("#page=2&view=FitH"));
  await user.click(screen.getByRole("button", { name: strings.quality.interiorReaderLabel }));
  expect(reader).toHaveAttribute("src", expect.stringContaining(`/editions/${edition}/proof/pdf?view=inline#page=1`));
  const cover = screen.getByAltText(/The Lantern Hour — Quiet Journal/);
  expect(cover.getAttribute("src")).toContain(`/proofs/${edition}/asset/covers/v1-front.png`);
  expect(screen.getByTestId("quality-versions").textContent).toContain("0.1.0");
  await user.click(screen.getByRole("button", { name: strings.quality.bookVersionsMore.replace("{{count}}", "1") }));
  expect(screen.getByTestId("quality-versions").textContent).toContain("0.0.9");

  // Production tab: exact snapshot, supply chain, guidance prompt and evidence.
  await user.click(screen.getByRole("tab", { name: strings.quality.bookTabProduction }));
  expect((await screen.findAllByText(/quiet-journal-cover/)).length).toBeGreaterThan(0);
  const forms = await screen.findByTestId(selectors.quality.forms);
  expect(forms.textContent).toContain("palette = oat");
  expect(forms.textContent).toContain("set");
  expect(screen.getAllByText(/Used a larger title than the default/).length).toBeGreaterThan(0);
  expect(screen.getAllByText(/cover legibility notice/).length).toBeGreaterThan(0);
  const supplyChain = screen.getByTestId(selectors.quality.supplyChain);
  expect(within(supplyChain).getAllByText(/image-tools-ai/).length).toBeGreaterThan(0);
  expect(supplyChain.textContent).toContain("quality.seedLabel: 42");
  expect(supplyChain.textContent).toContain("job-42");
  await user.click(screen.getByRole("button", { name: strings.quality.promptShow }));
  expect(await screen.findByText(/Start from the skills/)).toBeInTheDocument();

  // Review tab: quality check, flags, findings, propagation and fix verification.
  await user.click(screen.getByRole("tab", { name: /quality\.bookTabReview/ }));
  const checkPanel = await screen.findByTestId(selectors.quality.check);
  expect(within(checkPanel).getByText(/Shared cover contrast/)).toBeInTheDocument();
  expect(within(checkPanel).getByText(/Provenance unknown: guidance/)).toBeInTheDocument();
  const flagsPanel = screen.getByTestId("quality-flags");
  expect(within(flagsPanel).getAllByText(/Cover title too small/).length).toBeGreaterThan(0);
  expect(within(flagsPanel).getByText(/shared cover style: quiet-journal-cover/)).toBeInTheDocument();
  expect(screen.getAllByText(/The cover title is too small at thumbnail size/).length).toBeGreaterThan(0);
  await user.click(screen.getByRole("button", { name: strings.quality.propagate }));
  const propagationSection = await screen.findByTestId(selectors.quality.propagation);
  expect(within(propagationSection).getByText(/Second Book/)).toBeInTheDocument();
  expect(within(propagationSection).getByText(/shared cover style: quiet-journal-cover/)).toBeInTheDocument();
  await user.click(within(propagationSection).getByRole("button", { name: strings.quality.markAffected }));
  expect(patched).toMatchObject({ linked_editions: [second] });
  expect(within(propagationSection).getByText(strings.quality.linkedBadge)).toBeInTheDocument();
  const findingCard = screen.getByTestId(selectors.quality.findingCard);
  await user.click(within(findingCard).getByRole("button", { name: strings.quality.verifyFix }));
  const verificationPanel = await screen.findByTestId(selectors.quality.verification);
  expect(within(verificationPanel).getByText(/fix_edition_audit_passed/)).toBeInTheDocument();
  expect(within(verificationPanel).getByText(/cover_styles/)).toBeInTheDocument();
  const statement = screen.getByLabelText(strings.quality.statement);
  await user.type(statement, "Interior pages feel sparse.");
  await user.click(screen.getByRole("button", { name: strings.quality.saveFinding }));
  expect(posted).toMatchObject({
    edition_id: edition, facet: "cover", kind: "defect", severity: "medium",
    statement: "Interior pages feel sparse.",
  });
  expect(await screen.findByText(strings.quality.findingSavedWithFlags)).toBeInTheDocument();

  // Quality ledger view: investigation queue, shared causes and trust.
  await user.click(screen.getByRole("tab", { name: /quality\.tabQualityLedger/ }));
  const flagsQueue = await screen.findByTestId(selectors.quality.flagsQueue);
  expect(within(flagsQueue).getByText(/Cover title too small/)).toBeInTheDocument();
  const causesPanel = await screen.findByTestId(selectors.quality.causes);
  expect(within(causesPanel).getByText(/Cover style: paper-essay-cover/)).toBeInTheDocument();
  expect(within(causesPanel).getByText(strings.quality.causeOwner)).toBeInTheDocument();
  expect(screen.getByTestId(selectors.quality.trust)).toBeInTheDocument();

  // Sidebar search finds books including legacy concepts.
  await user.click(screen.getByRole("tab", { name: strings.quality.tabBookReview }));
  const search = screen.getByLabelText(strings.quality.searchLabel);
  await user.type(search, "Second");
  expect(screen.getAllByTestId(selectors.quality.card)).toHaveLength(1);
  expect(within(screen.getByTestId(selectors.quality.list)).getAllByText(/Second Book/).length).toBeGreaterThan(0);
});

it("shows the forbidden state when the ledger denies access", async () => {
  vi.stubGlobal("fetch", vi.fn(() => Promise.resolve(new Response(null, { status: 403 }))));
  renderWithProviders(<QualityReview />);
  expect(await screen.findByRole("alert")).toHaveTextContent(strings.quality.forbidden);
});
