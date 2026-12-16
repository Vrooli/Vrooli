import { useEffect, useMemo, useState, type FormEvent } from "react";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { SignIn } from "../review/ReviewWorkspace";
import "./quality.css";

type Option = { id: string; label: string; description?: string; owner?: string; meaning?: string };
type QualityConfig = {
  schema_version: number;
  default_posture: string;
  facets: Option[];
  finding_kinds: Option[];
  severities: Option[];
  decisions: Option[];
  statuses: Option[];
  flag_statuses?: Option[];
  root_cause_classes: Option[];
  postures: Record<string, { label: string; summary: string; use_when: string }>;
  invariants: string[];
  trust_states: Option[];
  trust_policy?: { closed_statuses?: string[]; high_severities?: string[] };
};
type SnapshotSummary = {
  snapshot_id: string;
  edition_id: string;
  title: string;
  version: string | null;
  template_id: string | null;
  book_type: string | null;
  posture: string;
  cover_style_ids: string[];
  illustration_style_ids: string[];
  models: string[];
  routes: string[];
  audit_passed: boolean | null;
  unknown_count: number;
  feature_count: number;
};
type FormAxis = { axis: string; value: unknown; source: string; prompt?: string };
type Cover = {
  name: string;
  style_id?: string | null;
  style_name?: string | null;
  form?: FormAxis[];
  seed?: number | null;
  route?: string | null;
  fonts?: Record<string, { id?: string; family?: string; license?: string }>;
  palette?: Record<string, string>;
  zone_contrast?: number | null;
  raw_zone_contrast?: number | null;
};
type Illustration = {
  id: string;
  asset?: string;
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
};
type Snapshot = {
  snapshot_id: string;
  edition_id: string;
  book: {
    title?: string; subtitle?: string; version?: string; template_id?: string; book_type?: string;
    engine_package_version?: string; author?: string; publisher?: string; page_count?: number; language?: string;
  };
  brief: Record<string, unknown>;
  recipe: {
    template?: Record<string, unknown>;
    styles: { covers: Cover[]; illustrations: Illustration[] };
    forms: { role?: string; item?: string; style_id?: string; axes: FormAxis[] }[];
    routes: string[];
    models: string[];
    fonts: { role?: string; id?: string; family?: string; license?: string }[];
    artifacts?: Record<string, string | null>;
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
    generation_runs: Record<string, unknown>[];
    notes?: string | null;
    physical_proof: string[];
  };
  evidence: {
    audit: { present: boolean; passed: boolean | null; failures: string[]; warnings: string[]; checks: Record<string, unknown> };
    composition: Record<string, unknown>;
    rights?: Record<string, unknown>;
    deliverable?: Record<string, unknown> | null;
  };
  features: Record<string, unknown>;
  unknowns: string[];
};
type Finding = {
  id: string;
  edition_id: string;
  edition_title?: string;
  edition_version?: string;
  facet: string;
  kind: string;
  severity: string;
  status: string;
  scope: Record<string, unknown>;
  title: string;
  statement: string;
  desired_outcome: string;
  evidence: unknown[];
  decision: string | null;
  rating: number | null;
  root_cause: { class?: string; owner?: string; shared_entity?: string; note?: string } | null;
  tags: string[];
  fix_edition_id: string | null;
  resolution_note: string;
  linked_editions: string[];
  created_at: string;
  updated_at: string;
  history: { at: string; actor: string; action: string; changed?: string[] }[];
};
type Flag = {
  id: string;
  finding_id: string;
  finding_title?: string;
  finding_facet?: string;
  finding_severity?: string;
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
};
type ProofSummary = {
  proof_id: string;
  title: string;
  version: string | null;
  template_id: string | null;
  audit_passed: boolean | null;
  cover_front: string | null;
  cover_count: number;
  scene_count: number;
  spread_count: number;
};
type ProofRecord = {
  proof_id: string;
  title: string;
  version: string | null;
  covers: { slug: string; style_id: string; style_name?: string; front_asset?: string; wrap_asset?: string; pdf_asset?: string; contrast?: number; palette?: Record<string, string> }[];
  spreads: { spread: number; pages: number[]; asset: string }[];
  preview?: { contact_sheet?: string | null; cover_directions?: string | null };
  package?: { pdf_sha256?: string; epub_sha256?: string };
};
type Propagation = {
  finding_id: string;
  count: number;
  candidates: {
    edition_id: string; title: string; version: string; template_id: string; audit_passed: boolean | null;
    open_findings: number; open_blockers: number; score: number; why: string;
  }[];
  note: string;
};
type RatingSummary = {
  count: number; calibrated_count: number; operator_count?: number; critic_count?: number;
  average: number | null; calibrated_average: number | null;
};
type TrustRow = {
  id: string; editions: number; audit_passed: number; audit_failed: number;
  open_findings: number; open_blockers: number; trust_state: string;
  ratings?: RatingSummary; reasons?: string[];
};
type Trust = {
  totals: {
    editions: number; findings: number; open_findings: number; blockers: number;
    ratings?: number; calibrated_ratings?: number;
  };
  dimensions: Record<string, { count: number; items: TrustRow[] }>;
};
type MatchedFeature = { feature: string; label: string; value: unknown[]; weight?: number };
type CheckFinding = {
  id: string; title: string; statement: string; facet: string; kind: string; severity: string; status: string;
  edition_id: string; edition_title?: string; edition_version?: string;
  scope: "own" | "shared"; matched: MatchedFeature[]; score?: number | null; why: string;
};
type QualityCheck = {
  edition_id: string; snapshot_id: string; status: "pass" | "warn" | "blocked";
  own_count: number; shared_count: number; open_count: number; blocker_count: number;
  own_findings: CheckFinding[]; shared_findings: CheckFinding[]; warnings: string[]; summary: string;
};
type CauseFinding = {
  id: string; title: string; statement: string; facet: string; kind: string; severity: string;
  status: string; decision: string | null; edition_id: string; edition_title?: string;
  edition_version?: string; created_at?: string; updated_at?: string;
};
type CauseAffectedEdition = {
  edition_id: string; title?: string; version?: string; audit_passed: boolean | null;
  scopes: string[]; finding_ids: string[];
};
type Cause = {
  key: string; kind: string; label: string; class: string | string[]; classes: string[];
  owner: string | string[]; owners: string[]; facets: string[];
  open_findings: number; blockers: number; high_severities: number;
  affected_editions: CauseAffectedEdition[]; affected_edition_count: number;
  findings: CauseFinding[]; latest_at: string;
};
type Causes = {
  schema_version: number; count: number; open_findings: number; blockers: number;
  causes: Cause[]; note: string;
};
type VerificationCheck = { id: string; passed: boolean; detail: string };
type Verification = {
  finding_id: string; finding_status?: string;
  status: "ready_for_review" | "needs_attention" | "no_fix_edition" | "missing_fix_edition";
  base?: { edition_id?: string; title?: string; version?: string; snapshot_id?: string };
  fix?: { edition_id?: string; title?: string; version?: string; snapshot_id?: string } | null;
  checks: VerificationCheck[];
  relevant_features: string[];
  relevant_changes: { feature: string; from: unknown; to: unknown; changed: boolean }[];
  changed_features: string[];
  cause_absent_from_fix?: boolean | null;
  fix_check?: { status: string; own_count: number; shared_count: number; open_count: number; blocker_count: number; warnings: string[] } | null;
  diff_summary?: string;
  note?: string;
  error?: string;
};

const FALLBACK_CLOSED_STATUSES = ["fixed", "verified", "accepted", "wontfix", "duplicate"];

function closedStatusSet(config: QualityConfig | null): Set<string> {
  const configured = config?.trust_policy?.closed_statuses;
  return new Set(configured && configured.length > 0 ? configured : FALLBACK_CLOSED_STATUSES);
}

const api = (path: string) =>
  buildApiUrl(path, { baseUrl: resolveApiBase({ appendSuffix: true, apiSuffix: "/api" }) });

class QualityRequestError extends Error {
  constructor(readonly status: number) { super(String(status)); }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(api(path), { ...init, credentials: "same-origin", cache: "no-store" });
  if (!response.ok) throw new QualityRequestError(response.status);
  if (response.status === 204) return undefined as T;
  return response.json() as Promise<T>;
}

function assetURL(proofId: string, asset: string): string {
  return api(`/proofs/${proofId}/asset/${asset.split("/").map(encodeURIComponent).join("/")}`);
}

function badgeVariant(value: boolean | null | undefined): "success" | "danger" | "warning" {
  if (value === true) return "success";
  if (value === false) return "danger";
  return "warning";
}

function statusVariant(value: string): "success" | "danger" | "warning" | "neutral" {
  if (["fixed", "verified", "accepted"].includes(value)) return "success";
  if (value === "blocked" || value === "rejected") return "danger";
  if (["open", "investigating"].includes(value)) return "warning";
  return "neutral";
}

const EMPTY_FORM = {
  facet: "cover", kind: "defect", severity: "medium", decision: "", rating: "",
  title: "", statement: "", desiredOutcome: "", scopeType: "edition",
  scopePage: "", scopeCover: "", rootCause: "", sharedEntity: "", tags: "",
};

export function QualityReview() {
  const { t } = useTranslation();
  const [config, setConfig] = useState<QualityConfig | null>(null);
  const [summaries, setSummaries] = useState<SnapshotSummary[] | null>(null);
  const [findings, setFindings] = useState<Finding[]>([]);
  const [flags, setFlags] = useState<Flag[]>([]);
  const [trust, setTrust] = useState<Trust | null>(null);
  const [proofSummaries, setProofSummaries] = useState<Record<string, ProofSummary>>({});
  const [selected, setSelected] = useState(() => new URLSearchParams(window.location.search).get("edition") ?? "");
  const [query, setQuery] = useState("");
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null);
  const [proof, setProof] = useState<ProofRecord | null>(null);
  const [error, setError] = useState<number | null>(null);
  const [detailError, setDetailError] = useState(false);
  const [retry, retryLoad] = useState(0);
  const [reloadFindings, bumpFindings] = useState(0);
  const [evidenceVersion, bumpEvidence] = useState(0);
  const [check, setCheck] = useState<QualityCheck | null>(null);
  const [causes, setCauses] = useState<Causes | null>(null);
  const [verification, setVerification] = useState<Record<string, Verification | "loading">>({});
  const [progress, setProgress] = useState<Record<string, Propagation | "loading">>({});
  const [statusNotice, setStatusNotice] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    Promise.all([
      request<QualityConfig>("/quality/config", { signal: controller.signal }),
      request<{ snapshots: SnapshotSummary[] }>("/quality/snapshots", { signal: controller.signal }),
      request<{ findings: Finding[] }>("/quality/findings", { signal: controller.signal }),
      request<{ flags: Flag[] }>("/quality/flags", { signal: controller.signal }).catch(() => ({ flags: [] as Flag[] })),
      request<Trust>("/quality/trust", { signal: controller.signal }),
    ]).then(([cfg, snapshotPayload, findingPayload, flagPayload, trustPayload]) => {
      if (controller.signal.aborted) return;
      const rows = Array.isArray(snapshotPayload.snapshots) ? snapshotPayload.snapshots : [];
      setConfig(cfg);
      setSummaries(rows);
      setFindings(Array.isArray(findingPayload.findings) ? findingPayload.findings : []);
      setFlags(Array.isArray(flagPayload.flags) ? flagPayload.flags : []);
      setTrust(trustPayload);
      setSelected((previous) => rows.some((row) => row.edition_id === previous) ? previous : rows[0]?.edition_id ?? "");
    }).catch((failure: unknown) => {
      if (!controller.signal.aborted) setError(failure instanceof QualityRequestError ? failure.status : 500);
    });
    return () => controller.abort();
  }, [retry]);

  useEffect(() => {
    const controller = new AbortController();
    request<{ proofs: ProofSummary[] }>("/proofs", { signal: controller.signal })
      .then((payload) => {
        if (controller.signal.aborted) return;
        const map: Record<string, ProofSummary> = {};
        for (const row of payload.proofs) map[row.proof_id] = row;
        setProofSummaries(map);
      })
      .catch(() => undefined);
    return () => controller.abort();
  }, [retry]);

  useEffect(() => {
    if (!selected) { setSnapshot(null); setProof(null); return; }
    const controller = new AbortController();
    setDetailError(false);
    request<Snapshot>(`/quality/snapshots/${selected}`, { signal: controller.signal })
      .then((next) => { if (!controller.signal.aborted) setSnapshot(next); })
      .catch(() => { if (!controller.signal.aborted) { setSnapshot(null); setDetailError(true); } });
    setProof(null);
    if (proofSummaries[selected]) {
      request<ProofRecord>(`/proofs/${selected}`, { signal: controller.signal })
        .then((next) => { if (!controller.signal.aborted) setProof(next); })
        .catch(() => undefined);
    }
    return () => controller.abort();
  }, [selected, retry, proofSummaries]);

  useEffect(() => {
    if (reloadFindings === 0 || evidenceVersion === 0) return;
    const controller = new AbortController();
    Promise.all([
      request<{ findings: Finding[] }>("/quality/findings", { signal: controller.signal }).catch(() => ({ findings: [] as Finding[] })),
      request<{ flags: Flag[] }>("/quality/flags", { signal: controller.signal }).catch(() => ({ flags: [] as Flag[] })),
    ]).then(([findingPayload, flagPayload]) => {
      if (controller.signal.aborted) return;
      setFindings(Array.isArray(findingPayload.findings) ? findingPayload.findings : []);
      setFlags(Array.isArray(flagPayload.flags) ? flagPayload.flags : []);
    }).catch(() => undefined);
    return () => controller.abort();
  }, [reloadFindings, evidenceVersion]);

  useEffect(() => {
    if (!selected) { setCheck(null); return; }
    const controller = new AbortController();
    request<QualityCheck>(`/quality/check/${selected}`, { signal: controller.signal })
      .then((next) => { if (!controller.signal.aborted) setCheck(next); })
      .catch(() => { if (!controller.signal.aborted) setCheck(null); });
    return () => controller.abort();
  }, [selected, retry, evidenceVersion]);

  useEffect(() => {
    const controller = new AbortController();
    request<Causes>("/quality/causes", { signal: controller.signal })
      .then((next) => { if (!controller.signal.aborted) setCauses(next); })
      .catch(() => { if (!controller.signal.aborted) setCauses(null); });
    return () => controller.abort();
  }, [retry, evidenceVersion]);

  const closedStatuses = useMemo(() => closedStatusSet(config), [config]);
  const filteredSummaries = useMemo(() => {
    const haystack = query.trim().toLowerCase();
    const rows = summaries ?? [];
    if (!haystack) return rows;
    return rows.filter((row) => [
      row.title, row.version, row.template_id, row.book_type, row.posture, row.edition_id,
    ].some((value) => (value ?? "").toLowerCase().includes(haystack)));
  }, [summaries, query]);
  const editionFindings = useMemo(
    () => findings.filter((item) => item.edition_id === selected),
    [findings, selected],
  );
  const openByEdition = useMemo(() => {
    const counts: Record<string, number> = {};
    for (const item of findings) {
      if (closedStatuses.has(item.status)) continue;
      counts[item.edition_id] = (counts[item.edition_id] ?? 0) + 1;
    }
    return counts;
  }, [findings, closedStatuses]);

  function selectEdition(id: string) {
    const url = new URL(window.location.href);
    if (url.searchParams.get("edition") !== id) {
      url.searchParams.set("edition", id);
      window.history.replaceState(window.history.state, "", url);
    }
    setSelected(id);
    setStatusNotice("");
  }

  async function propagate(findingId: string) {
    setProgress((current) => ({ ...current, [findingId]: "loading" }));
    try {
      const result = await request<Propagation>(`/quality/findings/${findingId}/propagation`);
      setProgress((current) => ({ ...current, [findingId]: result }));
    } catch {
      setProgress((current) => Object.fromEntries(Object.entries(current).filter(([key]) => key !== findingId)));
      setStatusNotice(t(strings.quality.loadError));
    }
  }

  async function updateStatus(finding: Finding, status: string) {
    try {
      const updated = await request<Finding>(`/quality/findings/${finding.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ status }),
      });
      setFindings((current) => current.map((item) => item.id === finding.id ? updated : item));
      setStatusNotice(t(strings.quality.findingUpdated));
      bumpEvidence((value) => value + 1);
    } catch {
      setStatusNotice(t(strings.quality.saveError));
    }
  }

  async function verify(findingId: string) {
    setVerification((current) => ({ ...current, [findingId]: "loading" }));
    try {
      const result = await request<Verification>(`/quality/verify/${findingId}`);
      setVerification((current) => ({ ...current, [findingId]: result }));
    } catch {
      setVerification((current) => Object.fromEntries(Object.entries(current).filter(([key]) => key !== findingId)));
      setStatusNotice(t(strings.quality.loadError));
    }
  }

  async function linkCandidate(finding: Finding, editionId: string) {
    const linked = Array.from(new Set([...finding.linked_editions, editionId])).sort();
    try {
      const updated = await request<Finding>(`/quality/findings/${finding.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ linked_editions: linked }),
      });
      setFindings((current) => current.map((item) => item.id === finding.id ? updated : item));
      setStatusNotice(t(strings.quality.findingUpdated));
      bumpEvidence((value) => value + 1);
    } catch {
      setStatusNotice(t(strings.quality.saveError));
    }
  }

  async function updateFlag(flag: Flag, patch: { status?: string; note?: string; resolution_note?: string }) {
    try {
      const updated = await request<Flag>(`/quality/flags/${flag.id}`, {
        method: "PATCH",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(patch),
      });
      setFlags((current) => current.map((item) => item.id === flag.id ? updated : item));
      setStatusNotice(t(strings.quality.flagUpdated));
      bumpEvidence((value) => value + 1);
    } catch {
      setStatusNotice(t(strings.quality.flagUpdateError));
    }
  }

  if (error === 401) return <SignIn onSuccess={() => { setError(null); retryLoad((value) => value + 1); }} />;
  if (error) return <div className="quality-error" role="alert">
    <p>{t(error === 403 ? strings.quality.forbidden : strings.quality.loadError)}</p>
    <RclButton type="button" onClick={() => { setError(null); retryLoad((value) => value + 1); }}>{t(strings.quality.retry)}</RclButton>
  </div>;
  if (!summaries || !config) return <p role="status">{t(strings.quality.loading)}</p>;
  if (!summaries.length) return <p className="quality-empty" role="status">{t(strings.quality.empty)}</p>;
  const selectedSummary = summaries.find((row) => row.edition_id === selected);

  return <div className="quality-workspace" aria-label={t(strings.quality.workspaceLabel)} data-testid={selectors.quality.surface}>
    <aside className="quality-sidebar" aria-label={t(strings.quality.listLabel)} data-testid={selectors.quality.sidebar}>
      <Input
        aria-label={t(strings.quality.searchLabel)}
        placeholder={t(strings.quality.searchPlaceholder)}
        value={query}
        onChange={(event) => setQuery(event.target.value)}
      />
      <p className="quality-muted">
        {query.trim()
          ? t(strings.quality.filteredCount, { shown: filteredSummaries.length, total: summaries.length })
          : t(strings.quality.snapshotCount, { count: summaries.length })}
      </p>
      <div className="quality-list" data-testid={selectors.quality.list}>
        {filteredSummaries.length === 0 && <p className="quality-muted">{t(strings.quality.noFilteredEditions)}</p>}
        {filteredSummaries.map((summary) => {
          const open = openByEdition[summary.edition_id] ?? 0;
          return <button
            key={summary.edition_id}
            type="button"
            className="quality-card"
            aria-current={summary.edition_id === selected}
            data-testid={selectors.quality.card}
            onClick={() => selectEdition(summary.edition_id)}
          >
            <span className="quality-card-title">{summary.title}</span>
            <span className="quality-card-meta">{summary.version} · {summary.template_id ?? "unknown template"}</span>
            <span className="quality-badges">
              <Badge variant={badgeVariant(summary.audit_passed)}>{summary.audit_passed ? t(strings.quality.auditPassed) : t(strings.quality.auditFailed)}</Badge>
              <Badge variant="neutral">{summary.posture}</Badge>
              {open > 0 && <Badge variant="warning">{t(strings.quality.openFindings, { count: open })}</Badge>}
            </span>
          </button>;
        })}
      </div>
    </aside>

    <div className="quality-main">
      {detailError && <p className="quality-error" role="alert">{t(strings.quality.detailError)}</p>}
      {!snapshot && !detailError && <p role="status">{t(strings.quality.loading)}</p>}
      {snapshot && <SnapshotDetail
        key={snapshot.edition_id}
        snapshot={snapshot}
        proof={proof}
        summary={selectedSummary}
        config={config}
        check={check && check.edition_id === snapshot.edition_id ? check : null}
        flags={flags.filter((flag) => flag.edition_id === snapshot.edition_id)}
        onUpdateFlag={(flag, patch) => { void updateFlag(flag, patch); }}
        findings={editionFindings}
        progress={progress}
        verification={verification}
        statusNotice={statusNotice}
        onPropagate={(findingId) => { void propagate(findingId); }}
        onVerify={(findingId) => { void verify(findingId); }}
        onUpdateStatus={(finding, status) => { void updateStatus(finding, status); }}
        onLinkCandidate={(finding, editionId) => { void linkCandidate(finding, editionId); }}
        onFindingCreated={() => {
          bumpFindings((value) => value + 1);
          bumpEvidence((value) => value + 1);
          setStatusNotice(t(strings.quality.findingSavedFlagged));
        }}
        onError={() => setStatusNotice(t(strings.quality.saveError))}
      />}
      {causes && <CausesPanel causes={causes} onSelectEdition={selectEdition} />}
      {trust && <TrustPanel trust={trust} />}
    </div>
  </div>;
}

function SnapshotDetail({ snapshot, proof, summary, config, check, flags, onUpdateFlag, findings, progress, verification, statusNotice, onPropagate, onVerify, onUpdateStatus, onLinkCandidate, onFindingCreated, onError }: {
  snapshot: Snapshot;
  proof: ProofRecord | null;
  summary?: SnapshotSummary;
  config: QualityConfig;
  check: QualityCheck | null;
  flags: Flag[];
  onUpdateFlag: (flag: Flag, patch: { status?: string; note?: string; resolution_note?: string }) => void;
  findings: Finding[];
  progress: Record<string, Propagation | "loading">;
  verification: Record<string, Verification | "loading">;
  statusNotice: string;
  onPropagate: (findingId: string) => void;
  onVerify: (findingId: string) => void;
  onUpdateStatus: (finding: Finding, status: string) => void;
  onLinkCandidate: (finding: Finding, editionId: string) => void;
  onFindingCreated: () => void;
  onError: () => void;
}) {
  const { t } = useTranslation();
  const facets = config.facets;
  const closed = closedStatusSet(config);
  const openFindings = findings.filter((item) => !closed.has(item.status));
  const [form, setForm] = useState(EMPTY_FORM);
  const [saving, setSaving] = useState(false);
  const [formError, setFormError] = useState("");
  const [promptText, setPromptText] = useState<string | null>(null);
  const [promptLoading, setPromptLoading] = useState(false);
  const [promptCopied, setPromptCopied] = useState(false);

  async function showPrompt() {
    setPromptLoading(true);
    try {
      const result = await request<{ prompt: string }>(`/quality/prompt?edition=${snapshot.edition_id}`);
      setPromptText(result.prompt);
    } catch {
      onError();
    } finally {
      setPromptLoading(false);
    }
  }

  async function copyPrompt() {
    if (!promptText) return;
    try {
      await navigator.clipboard.writeText(promptText);
      setPromptCopied(true);
    } catch {
      setPromptCopied(false);
    }
  }

  useEffect(() => {
    setForm((current) => ({ ...current, facet: facets.some((item) => item.id === current.facet) ? current.facet : facets[0]?.id ?? "other" }));
  }, [facets]);

  async function submit(event: FormEvent) {
    event.preventDefault();
    if (!form.statement.trim()) { setFormError(t(strings.quality.statement)); return; }
    setSaving(true);
    setFormError("");
    const scope: Record<string, unknown> = { type: form.scopeType };
    if (form.scopeType === "page" && form.scopePage) scope.page = Number(form.scopePage);
    if (form.scopeType === "cover" && form.scopeCover.trim()) scope.cover = form.scopeCover.trim();
    const payload: Record<string, unknown> = {
      edition_id: snapshot.edition_id,
      facet: form.facet,
      kind: form.kind,
      severity: form.severity,
      statement: form.statement.trim(),
      desired_outcome: form.desiredOutcome.trim(),
      scope,
      tags: form.tags.split(",").map((item) => item.trim()).filter(Boolean),
    };
    if (form.title.trim()) payload.title = form.title.trim();
    if (form.decision) payload.decision = form.decision;
    if (form.rating !== "") payload.rating = Number(form.rating);
    if (form.rootCause) {
      payload.root_cause = {
        class: form.rootCause,
        ...(form.sharedEntity.trim() ? { shared_entity: form.sharedEntity.trim() } : {}),
      };
    }
    try {
      await request<Finding>("/quality/findings", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      setForm((current) => ({ ...EMPTY_FORM, facet: current.facet, kind: current.kind, severity: current.severity }));
      onFindingCreated();
    } catch {
      setFormError(t(strings.quality.saveError));
      onError();
    } finally {
      setSaving(false);
    }
  }

  const book = snapshot.book;
  const posture = config.postures[snapshot.guidance.posture] ?? { label: snapshot.guidance.posture, summary: "", use_when: "" };
  const pdfURL = api(`/editions/${snapshot.edition_id}/proof/pdf`);
  const inlineURL = api(`/editions/${snapshot.edition_id}/proof/pdf?view=inline`);
  const epubURL = api(`/editions/${snapshot.edition_id}/proof/epub`);

  return <article className="quality-detail" data-testid={selectors.quality.detail} aria-label={`${book.title ?? snapshot.edition_id} review`}>
    <header className="quality-detail-head">
      <div>
        <h2>{book.title} <span className="quality-muted">{book.version}</span></h2>
        <p className="quality-muted">
          {[book.subtitle, book.author ?? t(strings.quality.unknownAuthor),
            book.page_count !== undefined ? t(strings.quality.pageCountLabel, { count: book.page_count }) : null]
            .filter(Boolean).join(" · ")}
        </p>
        <div className="quality-badges">
          <Badge variant={badgeVariant(snapshot.evidence.audit.passed)}>{snapshot.evidence.audit.passed ? t(strings.quality.auditPassed) : t(strings.quality.auditFailed)}</Badge>
          <Badge variant="neutral">{book.template_id ?? t(strings.quality.unknownTemplate)}</Badge>
          <Badge variant="neutral">{book.book_type ?? t(strings.quality.unknownType)}</Badge>
          <Badge variant="warning">{posture.label}</Badge>
          {openFindings.length > 0 &&
            <Badge variant="warning">{t(strings.quality.openFindings, { count: openFindings.length })}</Badge>}
        </div>
      </div>
      <div className="quality-actions">
        <a href={pdfURL} target="_blank" rel="noreferrer">{t(strings.quality.openPdf)}</a>
        <a href={epubURL} target="_blank" rel="noreferrer">{t(strings.quality.openEpub)}</a>
        <a href={inlineURL} target="_blank" rel="noreferrer">{t(strings.quality.openInline)}</a>
      </div>
    </header>

    {check && <QualityCheckPanel check={check} />}

    <section className="quality-panel" data-testid="quality-prompt">
      <div className="quality-detail-head">
        <div>
          <h3>{t(strings.quality.promptHeading)}</h3>
          <p className="quality-muted">{t(strings.quality.promptNote)}</p>
        </div>
        <RclButton type="button" onClick={() => { void showPrompt(); }} disabled={promptLoading}>
          {promptLoading ? t(strings.quality.promptLoading) : t(strings.quality.promptShow)}
        </RclButton>
      </div>
      {promptText && <>
        <pre className="quality-json">{promptText}</pre>
        <RclButton type="button" onClick={() => { void copyPrompt(); }}>
          {promptCopied ? t(strings.quality.promptCopied) : t(strings.quality.promptCopy)}
        </RclButton>
      </>}
    </section>

    <section className="quality-panel" data-testid="quality-flags">
      <h3>{t(strings.quality.flagsHeading)}</h3>
      <p className="quality-muted">{t(strings.quality.flagsNote)}</p>
      {flags.length === 0 && <p className="quality-muted">{t(strings.quality.flagsEmpty)}</p>}
      <div className="quality-finding-list">
        {flags.map((flag) => <FlagCard key={flag.id} flag={flag} config={config} onUpdate={onUpdateFlag} />)}
      </div>
    </section>

    <section className="quality-panel" data-testid={selectors.quality.snapshot}>
      <h3>{t(strings.quality.snapshotHeading)}</h3>
      <p className="quality-muted">{t(strings.quality.snapshotNote)}</p>
      <p className="quality-muted">{t(strings.quality.guidanceNote)}</p>
      <dl className="quality-facts">
        <div><dt>{t(strings.quality.template)}</dt><dd>{book.template_id ?? t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.engine)}</dt><dd>{book.engine_package_version ?? t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.bookType)}</dt><dd>{book.book_type ?? t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.posture)}</dt><dd>{posture.label} · {snapshot.guidance.posture}</dd></div>
        <div><dt>{t(strings.quality.models)}</dt><dd>{snapshot.recipe.models.length ? snapshot.recipe.models.join(", ") : t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.routes)}</dt><dd>{snapshot.recipe.routes.length ? snapshot.recipe.routes.join(", ") : t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.fonts)}</dt><dd>{snapshot.recipe.fonts.length ? snapshot.recipe.fonts.map((font) => font.family ?? font.id).filter(Boolean).join(", ") : t(strings.quality.noValue)}</dd></div>
        <div><dt>{t(strings.quality.skills)}</dt><dd>{snapshot.guidance.skills.length ? snapshot.guidance.skills.map((skill) => `${skill.id}@${skill.revision ?? skill.digest ?? "?"}`).join(", ") : t(strings.quality.noValue)}</dd></div>
      </dl>
      {snapshot.guidance.deviations.length > 0 && <div className="quality-callout">
        <strong>{t(strings.quality.deviations)}</strong>
        <ul>{snapshot.guidance.deviations.map((item, index) => <li key={index}>{item.note}{item.why ? ` — ${item.why}` : ""}</li>)}</ul>
      </div>}
      <div className="quality-forms" data-testid={selectors.quality.forms}>
        <strong>{t(strings.quality.forms)}</strong>
        <ul>{snapshot.recipe.forms.flatMap((row) => row.axes.map((axis) => <li key={`${row.item}-${row.style_id}-${axis.axis}`}>
          <span className="quality-mono">{row.style_id ?? row.item}</span> · {axis.axis} = {String(axis.value)} <Badge variant="neutral">{axis.source}</Badge>
        </li>))}</ul>
        {snapshot.recipe.forms.length === 0 && <p className="quality-muted">{t(strings.quality.noValue)}</p>}
      </div>
      {snapshot.unknowns.length > 0 && <div className="quality-callout quality-warning" data-testid={selectors.quality.unknowns}>
        <strong>{t(strings.quality.unknowns)}</strong>
        <ul>{snapshot.unknowns.map((item) => <li key={item}>{item}</li>)}</ul>
      </div>}
      <details>
        <summary>{t(strings.quality.rawSnapshot)}</summary>
        <pre className="quality-json">{JSON.stringify(snapshot, null, 2)}</pre>
      </details>
    </section>

    <section className="quality-panel" data-testid={selectors.quality.evidence}>
      <h3>{t(strings.quality.evidenceHeading)}</h3>
      <h4>{t(strings.quality.auditHeading)}</h4>
      <p><Badge variant={badgeVariant(snapshot.evidence.audit.passed)}>{snapshot.evidence.audit.passed ? t(strings.quality.auditPassed) : t(strings.quality.auditFailed)}</Badge>{" "}
        {snapshot.evidence.audit.warnings.length > 0 ? snapshot.evidence.audit.warnings.join(" · ") : t(strings.quality.noValue)}</p>
      {snapshot.execution.generation_run_count > 0 && <p className="quality-muted">
        {t(strings.quality.generationRuns, { count: snapshot.execution.generation_run_count })} · {snapshot.execution.generation_dates.join(", ")}
      </p>}
    </section>

    {(proof || summary) && <section className="quality-panel" data-testid={selectors.quality.reader}>
      <h3>{t(strings.quality.readerHeading)}</h3>
      <iframe className="quality-reader" title={`${book.title ?? t(strings.quality.unknownBook)} ${t(strings.quality.readerLabel)}`} src={`${inlineURL}#view=FitH`} />
      {proof && proof.covers.length > 0 && <div className="quality-covers" data-testid={selectors.quality.covers}>
        <h4>{t(strings.quality.coversHeading)}</h4>
        <div className="quality-cover-grid">{proof.covers.map((cover) => <figure className="quality-cover" key={cover.slug}>
          {cover.front_asset && <img src={assetURL(proof.proof_id, cover.front_asset)} alt={`${proof.title} — ${cover.style_name ?? cover.style_id}`} loading="lazy" />}
          <figcaption>{cover.style_name ?? cover.style_id}</figcaption>
        </figure>)}</div>
      </div>}
      {proof?.preview?.contact_sheet && <img className="quality-contact" src={assetURL(proof.proof_id, proof.preview.contact_sheet)} alt={`${proof.title} ${t(strings.quality.contactSheetAlt)}`} loading="lazy" />}
    </section>}

    <section className="quality-panel" data-testid={selectors.quality.findings}>
      <h3>{t(strings.quality.findingsHeading)}</h3>
      <form className="quality-form" data-testid={selectors.quality.findingForm} onSubmit={(event) => { void submit(event); }}>
        <h4>{t(strings.quality.addFinding)}</h4>
        <div className="quality-form-grid">
          <label>{t(strings.quality.facet)}
            <Select aria-label={t(strings.quality.facet)} value={form.facet} onChange={(event) => setForm({ ...form, facet: event.target.value })}
              options={facets.map((item) => ({ value: item.id, label: item.label }))} />
          </label>
          <label>{t(strings.quality.kind)}
            <Select aria-label={t(strings.quality.kind)} value={form.kind} onChange={(event) => setForm({ ...form, kind: event.target.value })}
              options={config.finding_kinds.map((item) => ({ value: item.id, label: item.label }))} />
          </label>
          <label>{t(strings.quality.severity)}
            <Select aria-label={t(strings.quality.severity)} value={form.severity} onChange={(event) => setForm({ ...form, severity: event.target.value })}
              options={config.severities.map((item) => ({ value: item.id, label: item.label }))} />
          </label>
          <label>{t(strings.quality.decision)}
            <Select aria-label={t(strings.quality.decision)} value={form.decision} onChange={(event) => setForm({ ...form, decision: event.target.value })}
              options={[{ value: "", label: "—" }, ...config.decisions.map((item) => ({ value: item.id, label: item.label }))]} />
          </label>
          <label>{t(strings.quality.rating)}
            <Select aria-label={t(strings.quality.rating)} value={form.rating} onChange={(event) => setForm({ ...form, rating: event.target.value })}
              options={[{ value: "", label: "—" }, ...Array.from({ length: 11 }, (_, score) => ({ value: String(score), label: String(score) }))]} />
          </label>
          <label>{t(strings.quality.scopeType)}
            <Select aria-label={t(strings.quality.scopeType)} value={form.scopeType} onChange={(event) => setForm({ ...form, scopeType: event.target.value })}
              options={[
                { value: "edition", label: t(strings.quality.scopeEdition) },
                { value: "cover", label: t(strings.quality.scopeCover) },
                { value: "page", label: t(strings.quality.scopePage) },
                { value: "asset", label: t(strings.quality.scopeAsset) },
              ]} />
          </label>
          {form.scopeType === "page" && <label>{t(strings.quality.scopePageNumber)}
            <Input aria-label={t(strings.quality.scopePageNumber)} type="number" min="1" value={form.scopePage} onChange={(event) => setForm({ ...form, scopePage: event.target.value })} />
          </label>}
          {form.scopeType === "cover" && <label>{t(strings.quality.scopeCoverName)}
            <Input aria-label={t(strings.quality.scopeCoverName)} value={form.scopeCover} onChange={(event) => setForm({ ...form, scopeCover: event.target.value })} />
          </label>}
          <label>{t(strings.quality.rootCause)}
            <Select aria-label={t(strings.quality.rootCause)} value={form.rootCause} onChange={(event) => setForm({ ...form, rootCause: event.target.value })}
              options={[{ value: "", label: "—" }, ...config.root_cause_classes.map((item) => ({ value: item.id, label: item.label }))]} />
          </label>
          <label>{t(strings.quality.sharedEntity)}
            <Input aria-label={t(strings.quality.sharedEntity)} placeholder={t(strings.quality.sharedEntityHint)} value={form.sharedEntity} onChange={(event) => setForm({ ...form, sharedEntity: event.target.value })} />
          </label>
          <label>{t(strings.quality.title)}
            <Input aria-label={t(strings.quality.title)} value={form.title} onChange={(event) => setForm({ ...form, title: event.target.value })} />
          </label>
          <label>{t(strings.quality.tags)}
            <Input aria-label={t(strings.quality.tags)} value={form.tags} onChange={(event) => setForm({ ...form, tags: event.target.value })} />
          </label>
        </div>
        <label>{t(strings.quality.statement)}
          <Textarea aria-label={t(strings.quality.statement)} rows={3} value={form.statement} onChange={(event) => setForm({ ...form, statement: event.target.value })} />
        </label>
        <label>{t(strings.quality.desiredOutcome)}
          <Textarea aria-label={t(strings.quality.desiredOutcome)} rows={2} value={form.desiredOutcome} onChange={(event) => setForm({ ...form, desiredOutcome: event.target.value })} />
        </label>
        {formError && <p className="quality-error" role="alert">{formError}</p>}
        <RclButton type="submit" disabled={saving}>{saving ? t(strings.quality.saving) : t(strings.quality.saveFinding)}</RclButton>
      </form>

      <p className="quality-status" role="status">{statusNotice}</p>
      {findings.length === 0 && <p className="quality-muted">{t(strings.quality.noFindings)}</p>}
      <div className="quality-finding-list">
        {findings.map((finding) => <article className="quality-finding" data-testid={selectors.quality.findingCard} key={finding.id}>
          <div className="quality-finding-head">
            <div>
              <h4>{finding.title}</h4>
              <div className="quality-badges">
                <Badge variant="neutral">{finding.facet}</Badge>
                <Badge variant={finding.severity === "blocker" || finding.severity === "high" ? "danger" : "warning"}>{finding.severity}</Badge>
                <Badge variant={statusVariant(finding.status)}>{finding.status}</Badge>
                {finding.decision && <Badge variant="neutral">{finding.decision}</Badge>}
                {finding.rating !== null && <Badge variant="neutral">{finding.rating}/10</Badge>}
              </div>
            </div>
            <label className="quality-inline-control">{t(strings.quality.updateStatus)}
              <Select aria-label={`${t(strings.quality.updateStatus)} ${finding.title}`} value={finding.status}
                onChange={(event) => onUpdateStatus(finding, event.target.value)}
                options={config.statuses.map((item) => ({ value: item.id, label: item.label }))} />
            </label>
          </div>
          <p>{finding.statement}</p>
          {finding.desired_outcome && <p className="quality-muted"><strong>{t(strings.quality.desiredOutcome)}:</strong> {finding.desired_outcome}</p>}
          {finding.root_cause && <p className="quality-muted">
            {finding.root_cause.class}{finding.root_cause.shared_entity ? ` · ${finding.root_cause.shared_entity}` : ""}{finding.root_cause.owner ? ` · ${finding.root_cause.owner}` : ""}
          </p>}
          <div className="quality-actions">
            <RclButton type="button" onClick={() => onPropagate(finding.id)} disabled={progress[finding.id] === "loading"}>
              {progress[finding.id] === "loading" ? t(strings.quality.propagating) : t(strings.quality.propagate)}
            </RclButton>
            {finding.fix_edition_id && <RclButton type="button" onClick={() => onVerify(finding.id)} disabled={verification[finding.id] === "loading"}>
              {verification[finding.id] === "loading" ? t(strings.quality.verifying) : t(strings.quality.verifyFix)}
            </RclButton>}
          </div>
          {progress[finding.id] && progress[finding.id] !== "loading" && <PropagationList
            result={progress[finding.id] as Propagation}
            linkedEditions={finding.linked_editions}
            onLink={(editionId) => onLinkCandidate(finding, editionId)}
          />}
          {verification[finding.id] && verification[finding.id] !== "loading" && <VerificationPanel result={verification[finding.id] as Verification} />}
        </article>)}
      </div>
    </section>
  </article>;
}

function FlagCard({ flag, config, onUpdate }: {
  flag: Flag;
  config: QualityConfig;
  onUpdate: (flag: Flag, patch: { status?: string; note?: string; resolution_note?: string }) => void;
}) {
  const { t } = useTranslation();
  const [note, setNote] = useState(flag.resolution_note || flag.note || "");
  const statuses = config.flag_statuses?.length ? config.flag_statuses : [
    { id: "open", label: "Open" }, { id: "acknowledged", label: "Acknowledged" },
    { id: "investigating", label: "Investigating" }, { id: "resolved", label: "Resolved" },
    { id: "dismissed", label: "Dismissed" },
  ];
  return <article className="quality-finding" data-testid="quality-flag-card">
    <div className="quality-finding-head">
      <div>
        <h4>{flag.finding_title ?? flag.finding_id}</h4>
        <div className="quality-badges">
          <Badge variant="neutral">{flag.finding_facet}</Badge>
          <Badge variant={flag.finding_severity === "blocker" || flag.finding_severity === "high" ? "danger" : "warning"}>{flag.finding_severity}</Badge>
          <Badge variant={statusVariant(flag.status)}>{flag.status}</Badge>
          {flag.score !== null && flag.score !== undefined && <Badge variant="neutral">score {flag.score}</Badge>}
        </div>
      </div>
      <label className="quality-inline-control">{t(strings.quality.flagStatus)}
        <Select aria-label={`${t(strings.quality.flagStatus)} ${flag.id}`} value={flag.status}
          onChange={(event) => onUpdate(flag, { status: event.target.value })}
          options={statuses.map((item) => ({ value: item.id, label: item.label }))} />
      </label>
    </div>
    {flag.why && <p className="quality-muted">{flag.why}</p>}
    <p className="quality-muted">{t(strings.quality.flaggedFrom)}: <span className="quality-mono">{flag.finding_id}</span></p>
    <div className="quality-actions">
      <Input aria-label={t(strings.quality.flagNote)} placeholder={t(strings.quality.flagNote)} value={note} onChange={(event) => setNote(event.target.value)} />
      <RclButton type="button" onClick={() => onUpdate(flag, { resolution_note: note })}>
        {t(strings.quality.flagNote)}
      </RclButton>
    </div>
  </article>;
}

function QualityCheckPanel({ check }: { check: QualityCheck }) {
  const { t } = useTranslation();
  const statusLabel = check.status === "blocked"
    ? t(strings.quality.checkBlocked)
    : check.status === "warn" ? t(strings.quality.checkWarn) : t(strings.quality.checkPass);
  const variant = check.status === "blocked" ? "danger" : check.status === "warn" ? "warning" : "success";
  return <section className={`quality-panel quality-check quality-check-${check.status}`} data-testid={selectors.quality.check}>
    <div className="quality-detail-head">
      <h3>{t(strings.quality.checkHeading)}</h3>
      <Badge variant={variant}>{statusLabel}</Badge>
    </div>
    <p className="quality-muted">{check.summary}</p>
    {check.shared_findings.length > 0 && <div>
      <h4>{t(strings.quality.checkSharedHeading)}</h4>
      <ul className="quality-check-list">
        {check.shared_findings.map((item) => <li key={item.id}>
          <Badge variant={item.severity === "blocker" || item.severity === "high" ? "danger" : "warning"}>{item.severity}</Badge>{" "}
          <strong>{item.title}</strong>
          <div className="quality-muted">
            {t(strings.quality.checkSharedFrom, {
              title: item.edition_title ?? item.edition_id,
              version: item.edition_version ?? "",
              why: item.why,
            })}
          </div>
        </li>)}
      </ul>
    </div>}
    {check.warnings.length > 0 && <div>
      <h4>{t(strings.quality.checkWarningsHeading)}</h4>
      <ul className="quality-check-list">{check.warnings.map((warning) => <li key={warning}>{warning}</li>)}</ul>
    </div>}
  </section>;
}

function PropagationList({ result, linkedEditions, onLink }: {
  result: Propagation;
  linkedEditions: string[];
  onLink: (editionId: string) => void;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(true);
  const linked = new Set(linkedEditions);
  return <details className="quality-propagation" data-testid={selectors.quality.propagation} open={open} onToggle={(event) => setOpen((event.target as HTMLDetailsElement).open)}>
    <summary>{t(strings.quality.propagationHeading)} ({result.count})</summary>
    <p className="quality-muted">{t(strings.quality.propagationNote)}</p>
    {result.count === 0 ? <p className="quality-muted">{t(strings.quality.propagationEmpty)}</p> : <ul>
      {result.candidates.map((candidate) => <li key={candidate.edition_id}>
        <strong>{candidate.title}</strong> {candidate.version} · {t(strings.quality.propagationScore, { score: candidate.score })} · {t(strings.quality.propagationOpenLabel, { count: candidate.open_findings })}
        {linked.has(candidate.edition_id) && <Badge variant="success">{t(strings.quality.linkedBadge)}</Badge>}
        <div className="quality-mono">{candidate.edition_id}</div>
        <div className="quality-muted">{candidate.why}</div>
        {!linked.has(candidate.edition_id) && <RclButton type="button" onClick={() => onLink(candidate.edition_id)}>
          {t(strings.quality.markAffected)}
        </RclButton>}
      </li>)}
    </ul>}
  </details>;
}

function VerificationPanel({ result }: { result: Verification }) {
  const { t } = useTranslation();
  const label = result.status === "ready_for_review"
    ? t(strings.quality.verifyReady)
    : result.status === "needs_attention" ? t(strings.quality.verifyAttention)
      : result.status === "no_fix_edition" ? t(strings.quality.verifyNoFix) : t(strings.quality.verifyMissing);
  const variant = result.status === "ready_for_review" ? "success" : result.status === "needs_attention" ? "warning" : "neutral";
  return <section className="quality-verification" data-testid={selectors.quality.verification}>
    <div className="quality-detail-head">
      <h4>{t(strings.quality.verificationHeading)}</h4>
      <Badge variant={variant}>{label}</Badge>
    </div>
    {result.diff_summary && <p className="quality-muted">{result.diff_summary}</p>}
    {result.error && <p className="quality-error" role="alert">{result.error}</p>}
    {result.checks.length > 0 && <ul className="quality-check-list">
      {result.checks.map((check) => <li key={check.id}>
        <Badge variant={check.passed ? "success" : "danger"}>{check.passed ? t(strings.quality.verifyCheckPassed) : t(strings.quality.verifyCheckFailed)}</Badge>{" "}
        <span className="quality-mono">{check.id}</span> — {check.detail}
      </li>)}
    </ul>}
    {result.relevant_changes.length > 0 && <div>
      <strong>{t(strings.quality.verifyRelevantChanges)}</strong>
      <ul className="quality-check-list">
        {result.relevant_changes.map((row) => <li key={row.feature}>
          <span className="quality-mono">{row.feature}</span>: {JSON.stringify(row.from)} → {JSON.stringify(row.to)}
        </li>)}
      </ul>
    </div>}
    {result.fix_check && <p className="quality-muted">
      {t(strings.quality.verifyFixCheck, {
        status: result.fix_check.status,
        own: result.fix_check.own_count,
        shared: result.fix_check.shared_count,
      })}
    </p>}
    {result.note && <p className="quality-muted">{result.note}</p>}
  </section>;
}

function CausesPanel({ causes, onSelectEdition }: {
  causes: Causes;
  onSelectEdition: (editionId: string) => void;
}) {
  const { t } = useTranslation();
  return <section className="quality-panel" data-testid={selectors.quality.causes}>
    <h3>{t(strings.quality.causesHeading)}</h3>
    <p className="quality-muted">{t(strings.quality.causesNote)}</p>
    {causes.causes.length === 0 ? <p className="quality-muted">{t(strings.quality.causesEmpty)}</p> : <div className="quality-cause-list">
      {causes.causes.map((cause) => {
        const ownerLabel = Array.isArray(cause.owner) ? cause.owner.join(", ") : cause.owner;
        return <article className="quality-cause" data-testid={selectors.quality.causeCard} key={cause.key}>
          <div className="quality-finding-head">
            <div>
              <h4>{cause.label}</h4>
              <span className="quality-mono">{cause.key}</span>
            </div>
            <span className="quality-muted">{t(strings.quality.causeOwner, { owner: ownerLabel })}</span>
          </div>
          <div className="quality-badges">
            {cause.blockers > 0 && <Badge variant="danger">{t(strings.quality.causeBlockers, { count: cause.blockers })}</Badge>}
            <Badge variant="warning">{t(strings.quality.causeOpenFindings, { count: cause.open_findings })}</Badge>
            <Badge variant="neutral">{t(strings.quality.causeAffected, { count: cause.affected_edition_count })}</Badge>
            {cause.facets.map((facet) => <Badge variant="neutral" key={facet}>{facet}</Badge>)}
          </div>
          {cause.affected_editions.length > 0 && <div className="quality-actions">
            {cause.affected_editions.map((edition) => <button
              type="button"
              className="quality-link"
              key={edition.edition_id}
              onClick={() => onSelectEdition(edition.edition_id)}
            >
              {edition.title ?? edition.edition_id.slice(0, 12)} {edition.version ?? ""}
            </button>)}
          </div>}
          <ul className="quality-check-list">
            {cause.findings.slice(0, 5).map((finding) => <li key={finding.id}>
              <Badge variant={finding.severity === "blocker" || finding.severity === "high" ? "danger" : "warning"}>{finding.severity}</Badge>{" "}
              {finding.title} · {finding.edition_title ?? finding.edition_id.slice(0, 12)} {finding.edition_version ?? ""}
            </li>)}
          </ul>
        </article>;
      })}
    </div>}
  </section>;
}

function trustStateLabel(t: ReturnType<typeof useTranslation>["t"], state: string): string {
  if (state === "verified") return t(strings.quality.trustVerified);
  if (state === "audit-passed") return t(strings.quality.trustAuditPassed);
  if (state === "experimental") return t(strings.quality.trustExperimental);
  return t(strings.quality.trustUnrecorded);
}

function ratingEvidenceLabel(row: TrustRow, t: ReturnType<typeof useTranslation>["t"]): string {
  const ratings = row.ratings;
  if (!ratings || ratings.count === 0) return t(strings.quality.noValue);
  const average = ratings.calibrated_average ?? ratings.average;
  return t(strings.quality.ratingSummary, {
    rated: ratings.calibrated_count,
    total: ratings.count,
    average: average ?? t(strings.quality.noValue),
  });
}

function TrustPanel({ trust }: { trust: Trust }) {
  const { t } = useTranslation();
  const templates = trust.dimensions.templates?.items ?? [];
  const covers = trust.dimensions.cover_styles?.items ?? [];
  if (!templates.length && !covers.length) return <section className="quality-panel" data-testid={selectors.quality.trust}>
    <h3>{t(strings.quality.trustHeading)}</h3>
    <p className="quality-muted">{t(strings.quality.trustEmpty)}</p>
  </section>;
  return <section className="quality-panel" data-testid={selectors.quality.trust}>
    <h3>{t(strings.quality.trustHeading)}</h3>
    <p className="quality-muted">
      {t(strings.quality.trustNote)} · {t(strings.quality.trustTotals, { editions: trust.totals.editions, open: trust.totals.open_findings })}
      {(trust.totals.ratings ?? 0) > 0 && ` · ${t(strings.quality.trustRatingTotals, {
        ratings: trust.totals.ratings ?? 0,
        calibrated: trust.totals.calibrated_ratings ?? 0,
      })}`}
    </p>
    <div className="quality-trust-grid">
      <div>
        <h4>{t(strings.quality.templateTrust)}</h4>
        <table className="quality-table">
          <thead><tr>
            <th>{t(strings.quality.columnId)}</th><th>{t(strings.quality.columnEditions)}</th>
            <th>{t(strings.quality.columnAudit)}</th><th>{t(strings.quality.columnOpen)}</th>
            <th>{t(strings.quality.columnRatings)}</th><th>{t(strings.quality.columnState)}</th>
          </tr></thead>
          <tbody>{templates.map((row) => <tr key={row.id}>
            <td>{row.id}</td><td>{row.editions}</td><td>{row.audit_passed}/{row.editions}</td><td>{row.open_findings}</td>
            <td>{ratingEvidenceLabel(row, t)}</td>
            <td><Badge variant={row.trust_state === "audit-passed" || row.trust_state === "verified" ? "success" : row.trust_state === "experimental" ? "warning" : "neutral"}>{trustStateLabel(t, row.trust_state)}</Badge>
              {row.reasons && row.reasons.length > 0 && <div className="quality-muted">{row.reasons.join(" · ")}</div>}
            </td>
          </tr>)}</tbody>
        </table>
      </div>
      <div>
        <h4>{t(strings.quality.coverStyleTrust)}</h4>
        <table className="quality-table">
          <thead><tr>
            <th>{t(strings.quality.columnId)}</th><th>{t(strings.quality.columnEditions)}</th>
            <th>{t(strings.quality.columnOpen)}</th><th>{t(strings.quality.columnRatings)}</th>
            <th>{t(strings.quality.columnState)}</th>
          </tr></thead>
          <tbody>{covers.map((row) => <tr key={row.id}>
            <td>{row.id}</td><td>{row.editions}</td><td>{row.open_findings}</td>
            <td>{ratingEvidenceLabel(row, t)}</td>
            <td><Badge variant={row.trust_state === "audit-passed" || row.trust_state === "verified" ? "success" : row.trust_state === "experimental" ? "warning" : "neutral"}>{trustStateLabel(t, row.trust_state)}</Badge>
              {row.reasons && row.reasons.length > 0 && <div className="quality-muted">{row.reasons.join(" · ")}</div>}
            </td>
          </tr>)}</tbody>
        </table>
      </div>
    </div>
  </section>;
}
