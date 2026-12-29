/**
 * Book Studio's REST boundary: concepts and books (the portfolio store),
 * proof records and the quality ledger. The server owns every projection;
 * this file only types the responses and gives each one a query key.
 *
 * Contract: docs/reference/concepts-and-books-api.md.
 */
import { restUrl } from "./client";

const REASON_LIMIT = 300;

export class StudioRequestError extends Error {
  /**
   * `reason` is the server's own plain-text explanation of a refused write
   * ("marks[0].region must stay inside the image"), when it sent one.
   */
  constructor(readonly status: number, readonly reason = "") {
    super(`Book Studio request failed with status ${String(status)}`);
    this.name = "StudioRequestError";
  }
}

/** Errors are plain text. Anything else (an HTML error page from a proxy, say) is not a reason worth showing. */
async function refusalReason(response: Response): Promise<string> {
  if (!(response.headers.get("Content-Type") ?? "").startsWith("text/plain")) return "";
  try {
    return (await response.text()).trim().slice(0, REASON_LIMIT);
  } catch {
    return "";
  }
}

export const apiUrl = restUrl;

export async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(apiUrl(path), { ...init, credentials: "same-origin", cache: "no-store" });
  if (!response.ok) throw new StudioRequestError(response.status, await refusalReason(response));
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

function send<T>(method: string, path: string, body?: unknown): Promise<T> {
  return request<T>(path, {
    method,
    headers: body === undefined ? undefined : { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
}

export function proofAssetUrl(proofId: string, asset: string): string {
  return apiUrl(`/proofs/${proofId}/asset/${asset.split("/").map(encodeURIComponent).join("/")}`);
}

export type EditionFile = "interactive" | "pdf" | "whole-book" | "epub";

export function editionFileUrl(editionId: string, file: EditionFile, inline = false): string {
  return apiUrl(`/editions/${editionId}/proof/${file}${inline ? "?view=inline" : ""}`);
}

/* ── Concepts and books ─────────────────────────────────────────────── */

export interface CoverPalette { paper?: string; ink?: string; accent?: string }

export interface CoverRef {
  proof_id: string;
  asset: string;
  cover_slug: string | null;
  style_id: string | null;
  style_name: string | null;
  palette?: CoverPalette | null;
  source: "preferred" | "default";
}

export interface PreferredCover {
  style_id: string | null;
  cover_slug: string;
  edition_id: string;
  chosen_at: string;
}

export type ReviewState = "awaiting" | "attention" | "reviewed" | "none";

export interface FacetReview { id: string; label: string; open: number; flagged: number; rating: number | null }

export interface ConceptReview {
  state: ReviewState;
  requested: boolean;
  open_findings: number;
  open_flags: number;
  blockers: number;
  rating: number | null;
  priority: number;
  reasons: string[];
  facets: FacetReview[];
}

export interface ConceptSummary {
  preview_edition_id?: string | null;
  key: string;
  title: string;
  subtitle: string | null;
  book_type: string | null;
  template_id: string | null;
  stage: "concept" | "book" | "showcase";
  production_brief?: string | null;
  featured_edition_id: string;
  featured_version: string | null;
  /** Every edition grouped into this concept. */
  edition_ids: string[];
  version_count: number;
  page_count: number | null;
  updated_at: string | null;
  has_proof: boolean;
  reviewable: boolean;
  audit_passed: boolean | null;
  posture: string | null;
  thumbnail: CoverRef | null;
  preferred_cover: PreferredCover | null;
  review: ConceptReview;
}

/** Who made an assessment. */
export type Assessor = "operator" | "ai";

export interface AssessedRating { value: number; assessor: Assessor }

export interface ConceptVersion {
  page_count?: number | null;
  cover_group?: string | null;
  cover_slug?: string | null;
  pdf_only?: boolean;
  interactive?: boolean;
  edition_id: string;
  version: string | null;
  template_id: string | null;
  book_type: string | null;
  kind: "primary" | "other";
  is_featured: boolean;
  is_latest: boolean;
  has_proof: boolean;
  audit_passed: boolean | null;
  review_requested: boolean;
  posture: string | null;
  rating: number | null;
  /** Every rated aspect with who rated it; the operator's rating outranks an AI's. */
  ratings?: Record<string, AssessedRating>;
  open_findings: number;
  open_flags: number;
  thumbnail: CoverRef | null;
  updated_at: string | null;
}

export interface ConceptDetail extends ConceptSummary {
  versions: ConceptVersion[];
  book: BookDetail | null;
}

export interface ConceptIndex {
  counts: { concepts: number; showcases?: number; awaiting: number; attention: number; books: number };
  concepts: ConceptSummary[];
}

export interface Money {
  /** Null when the recorded events mix currencies; `by_currency` then carries each total. */
  amount: number | null;
  currency: string | null;
  by_currency?: Record<string, number>;
}

export interface BookMetrics {
  units: number;
  revenue: Money;
  royalties: Money;
  reviews: number;
  last_event_at: string | null;
  evidence: "none" | "recorded" | "imported";
}

export interface BookListing {
  id: string;
  channel: string;
  label: string;
  url: string;
  published_at: string | null;
  added_at: string;
}

export interface BookSummary {
  key: string;
  title: string;
  subtitle: string | null;
  book_type: string | null;
  template_id: string | null;
  edition_id: string;
  version: string | null;
  page_count: number | null;
  completed_at: string;
  completed_year: number | null;
  lifecycle: string;
  category: string | null;
  cover: CoverRef | null;
  listing_count: number;
  primary_listing: Pick<BookListing, "id" | "channel" | "label" | "url"> | null;
  metrics: BookMetrics;
}

export interface AnalyticsSource {
  id: string;
  kind: string;
  channel: string | null;
  label: string;
  url: string | null;
  status: string;
  added_at: string;
  last_import_at: string | null;
}

export interface BookEvent {
  id: string;
  kind: string;
  at: string;
  channel: string | null;
  quantity: number | null;
  amount: number | null;
  currency: string | null;
  note: string;
  evidence: string | null;
}

export interface BookDetail extends BookSummary {
  concept_key: string;
  note: string;
  listings: BookListing[];
  analytics_sources: AnalyticsSource[];
  events: BookEvent[];
  files: { interactive?: boolean; pdf: boolean; epub: boolean; whole_book: boolean };
  release: { production_ready: boolean | null; packet_prepared: boolean | null; quality_status: string | null };
  history: { at: string; actor: string; action: string; detail?: string }[];
}

export interface BookIndex {
  counts: { books: number; by_lifecycle: Record<string, number> };
  books: BookSummary[];
}

export interface VocabularyItem {
  id: string;
  label: string;
  description?: string;
  /** Analytics source kinds: false until the import exists. */
  implemented?: boolean;
  /** Lifecycle states: false for states only the server sets, such as withdrawn. */
  operator_settable?: boolean;
  /** Lifecycle states: true when the book needs a listing with a link first. */
  requires_listing?: boolean;
}

export interface ShelfGrouping {
  id: string;
  label: string;
  /** The book field this grouping reads, e.g. `lifecycle` or `book_type`. */
  field: string;
  /** Display order of known group values; unknown values follow alphabetically. */
  order?: string[];
  labels?: Record<string, string>;
}

export interface PortfolioConfig {
  /** Grouping id the shelf opens with. */
  default_grouping?: string;
  lifecycle: VocabularyItem[];
  channels: VocabularyItem[];
  source_kinds: VocabularyItem[];
  event_kinds: VocabularyItem[];
  groupings: ShelfGrouping[];
}

export const fetchConcepts = (signal?: AbortSignal) => request<ConceptIndex>("/concepts", { signal });
export const fetchConcept = (key: string, signal?: AbortSignal) => request<ConceptDetail>(`/concepts/${key}`, { signal });
export const fetchBooks = (signal?: AbortSignal) => request<BookIndex>("/books", { signal });
export const fetchBook = (key: string, signal?: AbortSignal) => request<BookDetail>(`/books/${key}`, { signal });
export const fetchPortfolioConfig = (signal?: AbortSignal) => request<PortfolioConfig>("/portfolio/config", { signal });

export const setPreferredCover = (key: string, editionId: string, coverSlug: string | null) =>
  send<ConceptDetail>("PUT", `/concepts/${key}/preferred-cover`, { edition_id: editionId, cover_slug: coverSlug });
export const completeConcept = (key: string, editionId: string, note?: string) =>
  send<ConceptDetail>("POST", `/concepts/${key}/complete`, { edition_id: editionId, ...(note ? { note } : {}) });
export const reopenConcept = (key: string, note?: string) =>
  send<ConceptDetail>("POST", `/concepts/${key}/reopen`, note ? { note } : {});

export const patchBook = (key: string, patch: { lifecycle?: string; category?: string | null; note?: string }) =>
  send<BookDetail>("PATCH", `/books/${key}`, patch);
export const addListing = (key: string, listing: { channel: string; url: string; label?: string; published_at?: string }) =>
  send<BookDetail>("POST", `/books/${key}/listings`, listing);
export const removeListing = (key: string, id: string) => send<BookDetail>("DELETE", `/books/${key}/listings/${id}`);
export const addAnalyticsSource = (key: string, source: { kind: string; channel?: string; label: string; url?: string }) =>
  send<BookDetail>("POST", `/books/${key}/analytics-sources`, source);
export const removeAnalyticsSource = (key: string, id: string) =>
  send<BookDetail>("DELETE", `/books/${key}/analytics-sources/${id}`);
export interface BookEventInput {
  kind: string; at?: string; channel?: string; quantity?: number; amount?: number; currency?: string; note?: string; evidence?: string;
}
export const recordBookEvent = (key: string, event: BookEventInput) => send<BookDetail>("POST", `/books/${key}/events`, event);

/* ── Proof records ──────────────────────────────────────────────────── */

export interface ProofCover {
  slug: string;
  style_id: string;
  style_name?: string;
  name?: string;
  front_asset?: string;
  wrap_asset?: string;
  pdf_asset?: string;
  receipt_asset?: string;
  contrast?: number;
  raw_contrast?: number;
  palette?: CoverPalette;
  fonts?: Record<string, string>;
}

export interface ProofScene {
  id: string;
  number: number;
  asset?: string | null;
  seed?: string | number;
  model?: string;
  tier?: string;
  style_id?: string;
  prompt?: string;
}

export interface ProofGate { id: string; label: string; passed: boolean | null; status?: string; detail?: string }

export interface ProofRecord {
  proof_id: string;
  edition_id: string;
  title: string;
  version: string | null;
  template_id: string | null;
  book_type: string | null;
  page_count: number | null;
  covers: ProofCover[];
  scenes: ProofScene[];
  spreads: { spread: number; pages: number[]; asset: string }[];
  preview?: { contact_sheet?: string | null; cover_directions?: string | null };
  package?: { pdf_bytes?: number; epub_bytes?: number; whole_book_asset?: string | null; whole_book_bytes?: number };
  audit?: { passed: boolean; failures: string[]; warnings: string[]; gates: ProofGate[] };
}

export const fetchProof = (proofId: string, signal?: AbortSignal) => request<ProofRecord>(`/proofs/${proofId}`, { signal });

/* ── Quality ledger ─────────────────────────────────────────────────── */

export interface QualityOption { id: string; label: string; short_label?: string; description?: string; owner?: string; meaning?: string; closed?: boolean }

export interface QualityConfig {
  default_posture: string;
  facets: QualityOption[];
  finding_kinds: QualityOption[];
  severities: QualityOption[];
  decisions: QualityOption[];
  statuses: QualityOption[];
  flag_statuses?: QualityOption[];
  root_cause_classes: QualityOption[];
  postures: Record<string, { label: string; summary: string; use_when: string }>;
  invariants: string[];
  trust_states: QualityOption[];
  trust_policy?: { closed_statuses?: string[]; high_severities?: string[] };
  auto_flag?: { enabled?: boolean; min_severities?: string[]; flag_decisions?: string[]; clear_rating?: number; note?: string };
  /** Aspects that can be rated beside the facets; `overall` is the book as a whole. */
  rating_aspects?: { overall?: QualityOption };
}

export interface FormAxis { axis: string; value: unknown; source: string; prompt?: string }

export interface SnapshotCover {
  name: string;
  style_id?: string | null;
  style_name?: string | null;
  form?: FormAxis[];
  seed?: number | null;
  route?: string | null;
  palette?: Record<string, string>;
  zone_contrast?: number | null;
}

export interface SnapshotIllustration {
  id: string;
  style_id?: string | null;
  style_name?: string | null;
  model?: string | null;
  tier?: string | null;
  job_id?: string | null;
  seed?: number | null;
  route?: string | null;
  form?: FormAxis[];
  prompt?: string | null;
  spreads?: string[];
}

export interface Snapshot {
  snapshot_id: string;
  edition_id: string;
  book: {
    key?: string; title?: string; subtitle?: string; version?: string; template_id?: string; book_type?: string;
    engine_package_version?: string; author?: string; publisher?: string; page_count?: number; language?: string;
  };
  /** What the book set out to be. Every field may be missing on older editions. */
  brief?: {
    reader_promise?: string | null;
    total_words?: number | null;
    spread_count?: number | null;
    trim?: { width_in?: number | null; height_in?: number | null };
  } | null;
  recipe: {
    styles: { covers: SnapshotCover[]; illustrations: SnapshotIllustration[] };
    forms: { role?: string; item?: string; style_id?: string; axes: FormAxis[] }[];
    routes: string[];
    models: string[];
    credits?: { source: string; tasks: { task: string; agent: string; execution: string; model: string | null }[] };
    fonts: { role?: string; id?: string; family?: string; license?: string }[];
  };
  guidance: {
    posture: string;
    skills: { id: string; revision?: number | null; digest?: string | null; usage?: string; note?: string | null }[];
    deviations: { note: string; owner?: string; why?: string }[];
    invariants: string[];
    recorded: boolean;
    note?: string;
  };
  execution: {
    generation_dates: string[];
    generation_run_count: number;
    notes?: string | null;
    physical_proof: string[];
  };
  evidence: {
    audit: { present: boolean; passed: boolean | null; failures: string[]; warnings: string[] };
  };
  unknowns: string[];
}

/** A box on a marked image, as fractions of its width and height from the top left. */
export interface MarkRegion { x: number; y: number; width: number; height: number }
export interface MarkPoint { x: number; y: number }

/** One part of the book a piece of feedback points at. No region and no point means the whole leaf. */
export interface Mark {
  id?: string;
  type: "cover" | "spread" | "page" | "asset";
  cover?: string;
  spread?: number;
  page?: number;
  asset?: string;
  region?: MarkRegion;
  point?: MarkPoint;
  crop_attachment_id?: string;
  note?: string;
}

export interface Attachment {
  id: string;
  edition_id?: string;
  name: string;
  media_type: string;
  size: number;
  sha256?: string;
  created_at?: string;
}

/** Aspect id (`overall` or a facet id) to a score out of ten. */
export type Ratings = Record<string, number>;

export const OVERALL_ASPECT = "overall";

export interface Finding {
  id: string;
  edition_id: string;
  edition_title?: string;
  edition_version?: string;
  actor?: string;
  /** Derived by the API on every read: the operator, or an AI. */
  assessor?: Assessor;
  facet: string;
  facets: string[];
  kind: string;
  severity: string;
  status: string;
  scope: Record<string, unknown>;
  title: string;
  statement: string;
  desired_outcome: string;
  decision: string | null;
  rating: number | null;
  ratings: Ratings;
  marks: Mark[];
  attachments: Attachment[];
  root_cause: { class?: string; owner?: string; shared_entity?: string; note?: string } | null;
  tags: string[];
  fix_edition_id: string | null;
  resolution_note: string;
  linked_editions: string[];
  created_at: string;
  updated_at: string;
  auto_flags_created?: number;
  auto_flagged_edition_ids?: string[];
}

/** One feedback message. Any one of statement, decision, ratings, marks or attachments is enough. */
export interface FindingInput {
  edition_id: string;
  statement?: string;
  decision?: string;
  ratings?: Ratings;
  marks?: Mark[];
  /** Attachment ids from `uploadAttachment`. */
  attachments?: string[];
}

export interface FindingPatch {
  status?: string;
  severity?: string;
  facets?: string[];
  linked_editions?: string[];
}

export interface Flag {
  id: string;
  finding_id: string;
  finding_title?: string;
  finding_facet?: string;
  finding_facets?: string[];
  finding_severity?: string;
  finding_statement?: string;
  /** The book whose feedback raised this flag. */
  source_edition_id?: string;
  source_edition_title?: string;
  source_edition_version?: string;
  edition_id: string;
  edition_title?: string;
  edition_version?: string;
  score?: number | null;
  why?: string;
  status: string;
  note?: string;
  resolution_note?: string;
  created_at?: string;
  updated_at?: string;
}

export interface Propagation {
  finding_id: string;
  count: number;
  candidates: {
    edition_id: string; title: string; version: string; template_id: string; audit_passed: boolean | null;
    open_findings: number; open_blockers: number; score: number; why: string;
  }[];
  note: string;
}

export interface MatchedFeature { feature: string; label: string; value: unknown[]; weight?: number }

export interface CheckFinding {
  id: string; title: string; statement: string; facet: string; kind: string; severity: string; status: string;
  edition_id: string; edition_title?: string; edition_version?: string;
  scope: "own" | "shared"; matched: MatchedFeature[]; score?: number | null; why: string;
}

export interface QualityCheck {
  edition_id: string;
  status: "pass" | "warn" | "blocked";
  own_count: number; shared_count: number; open_count: number; blocker_count: number;
  own_findings: CheckFinding[]; shared_findings: CheckFinding[]; warnings: string[]; summary: string;
}

export interface VerificationCheck { id: string; passed: boolean; detail: string }

export interface Verification {
  finding_id: string;
  status: "ready_for_review" | "needs_attention" | "no_fix_edition" | "missing_fix_edition";
  fix?: { edition_id?: string; title?: string; version?: string } | null;
  checks: VerificationCheck[];
  changed_features: string[];
  diff_summary?: string;
  note?: string;
}

export interface CauseFinding {
  id: string; title: string; statement: string; facet: string; severity: string; status: string;
  edition_id: string; edition_title?: string; edition_version?: string;
}

export interface Cause {
  key: string; kind: string; label: string; classes: string[]; owners: string[]; facets: string[];
  open_findings: number; blockers: number; high_severities: number;
  affected_editions: { edition_id: string; title?: string; version?: string }[];
  affected_edition_count: number;
  findings: CauseFinding[];
  latest_at: string;
}

export interface Causes { count: number; open_findings: number; blockers: number; causes: Cause[]; note: string }

export interface RatingSummary {
  count: number; calibrated_count: number; operator_count?: number; critic_count?: number;
  average: number | null; calibrated_average: number | null;
}

export interface TrustRow {
  id: string; editions: number; audit_passed: number; audit_failed: number;
  open_findings: number; open_blockers: number; trust_state: string;
  ratings?: RatingSummary; reasons?: string[];
}

export interface Trust {
  totals: { editions: number; findings: number; open_findings: number; blockers: number; ratings?: number };
  dimensions: Record<string, { count: number; items: TrustRow[] }>;
}

export const fetchQualityConfig = (signal?: AbortSignal) => request<QualityConfig>("/quality/config", { signal });
export const fetchSnapshot = (editionId: string, signal?: AbortSignal) =>
  request<Snapshot>(`/quality/snapshots/${editionId}`, { signal });
export const fetchFindings = (editionId: string | null, signal?: AbortSignal) =>
  request<{ findings: Finding[] }>(editionId ? `/quality/findings?edition=${editionId}` : "/quality/findings", { signal })
    .then((payload) => (Array.isArray(payload.findings) ? payload.findings : []));
export const fetchFlags = (signal?: AbortSignal) =>
  request<{ flags: Flag[] }>("/quality/flags", { signal }).then((payload) => (Array.isArray(payload.flags) ? payload.flags : []));
export const fetchQualityCheck = (editionId: string, signal?: AbortSignal) =>
  request<QualityCheck>(`/quality/check/${editionId}`, { signal });
export const fetchCauses = (signal?: AbortSignal) => request<Causes>("/quality/causes", { signal });
export const fetchTrust = (signal?: AbortSignal) => request<Trust>("/quality/trust", { signal });
export const fetchPropagation = (findingId: string) => request<Propagation>(`/quality/findings/${findingId}/propagation`);
export const fetchVerification = (findingId: string) => request<Verification>(`/quality/verify/${findingId}`);
export const fetchGuidancePrompt = (editionId: string) =>
  request<{ prompt: string }>(`/quality/prompt?edition=${editionId}`).then((payload) => payload.prompt);

export const createFinding = (input: FindingInput) => send<Finding>("POST", "/quality/findings", input);
export const patchFinding = (id: string, patch: FindingPatch) =>
  send<Finding>("PATCH", `/quality/findings/${id}`, patch);

export function attachmentUrl(id: string): string {
  return apiUrl(`/quality/attachments/${id}`);
}

/** Store one file beside an edition's feedback; the returned id goes into a finding's `attachments`. */
export function uploadAttachment(editionId: string, file: Blob, name: string, signal?: AbortSignal): Promise<Attachment> {
  const body = new FormData();
  body.append("file", file, name);
  return request<Attachment>(`/quality/attachments?edition=${editionId}`, { method: "POST", body, signal });
}

export const deleteAttachment = (id: string) => request<undefined>(`/quality/attachments/${id}`, { method: "DELETE" });
export const patchFlag = (id: string, patch: { status?: string; note?: string; resolution_note?: string }) =>
  send<Flag>("PATCH", `/quality/flags/${id}`, patch);

/* ── Query keys ─────────────────────────────────────────────────────── */

export const studioKeys = {
  concepts: ["studio", "concepts"] as const,
  concept: (key: string) => ["studio", "concept", key] as const,
  books: ["studio", "books"] as const,
  book: (key: string) => ["studio", "book", key] as const,
  portfolioConfig: ["studio", "portfolio-config"] as const,
  proof: (id: string) => ["studio", "proof", id] as const,
  qualityConfig: ["studio", "quality-config"] as const,
  snapshot: (id: string) => ["studio", "snapshot", id] as const,
  findings: (id: string | null) => ["studio", "findings", id ?? "all"] as const,
  flags: ["studio", "flags"] as const,
  check: (id: string) => ["studio", "check", id] as const,
  causes: ["studio", "causes"] as const,
  trust: ["studio", "trust"] as const,
};
