import { useEffect, useState } from "react";
import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import "./proofs.css";

type ProofSummary = {
  proof_id: string;
  edition_id: string;
  title: string;
  version: string | null;
  template_id: string | null;
  page_count: number | null;
  audit_passed: boolean | null;
  audit_failures: string[];
  audit_warnings: string[];
  cover_count: number;
  scene_count: number;
  spread_count: number;
  cover_front: string | null;
  whole_book_asset?: string | null;
  updated_at?: string | null;
};

type Cover = {
  slug: string;
  style_id: string;
  style_name?: string;
  front_asset?: string;
  wrap_asset?: string;
  pdf_asset?: string;
  receipt_asset?: string;
  contrast?: number;
  raw_contrast?: number;
  zone?: string | null;
  wash?: boolean;
  palette?: Record<string, string>;
  fonts?: Record<string, string>;
  art_sha256?: string;
  pdf_sha256?: string;
};

type Scene = {
  id: string;
  number: number;
  asset?: string | null;
  seed?: string | number;
  model?: string;
  tier?: string;
  style_id?: string;
  prompt?: string;
  raw_sha256?: string;
  asset_sha256?: string;
  job_id?: string;
};

type Gate = { id: string; label: string; passed: boolean | null; status?: string; detail?: string };

type ProofRecord = {
  proof_id: string;
  edition_id: string;
  title: string;
  version: string | null;
  template_id: string | null;
  book_type: string | null;
  page_count: number | null;
  updated_at?: string | null;
  package?: {
    pdf_sha256?: string; pdf_bytes?: number; epub_sha256?: string; epub_bytes?: number;
    whole_book_asset?: string | null; whole_book_sha256?: string; whole_book_bytes?: number;
  };
  covers: Cover[];
  scenes: Scene[];
  spreads: { spread: number; pages: number[]; asset: string }[];
  preview?: { contact_sheet?: string | null; cover_directions?: string | null };
  audit?: { passed: boolean; failures: string[]; warnings: string[]; gates: Gate[] };
};

const api = (path: string) =>
  buildApiUrl(path, { baseUrl: resolveApiBase({ appendSuffix: true, apiSuffix: "/api" }) });

class LibraryError extends Error {
  constructor(readonly status: number) { super(String(status)); }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(api(path), { ...init, credentials: "same-origin", cache: "no-store" });
  if (!response.ok) throw new LibraryError(response.status);
  return response.json() as Promise<T>;
}

function assetURL(proofId: string, asset: string): string {
  return api(`/proofs/${proofId}/asset/${asset.split("/").map(encodeURIComponent).join("/")}`);
}

function gateVariant(passed: boolean | null | undefined): "success" | "danger" | "warning" {
  if (passed === true) return "success";
  if (passed === false) return "danger";
  return "warning";
}

export function ProofLibrary() {
  const { t } = useTranslation();
  const [summaries, setSummaries] = useState<ProofSummary[] | null>(null);
  const [selected, setSelected] = useState(() => new URLSearchParams(window.location.search).get("proof") ?? "");
  const [record, setRecord] = useState<ProofRecord | null>(null);
  const [detailFailed, setDetailFailed] = useState(false);
  const [error, setError] = useState<number | null>(null);
  const [retry, retryLoad] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    request<{ proofs: ProofSummary[] }>("/proofs", { signal: controller.signal })
      .then((library) => {
        if (controller.signal.aborted) return;
        const proofs = Array.isArray(library.proofs) ? library.proofs : [];
        setSummaries(proofs);
        setSelected((previous) => proofs.some((proof) => proof.proof_id === previous) ? previous : proofs[0]?.proof_id ?? "");
      })
      .catch((failure: unknown) => {
        if (!controller.signal.aborted) setError(failure instanceof LibraryError ? failure.status : 500);
      });
    return () => controller.abort();
  }, [retry]);

  useEffect(() => {
    if (!selected) { setRecord(null); return; }
    const controller = new AbortController();
    setDetailFailed(false);
    request<ProofRecord>(`/proofs/${selected}`, { signal: controller.signal })
      .then((proof) => { if (!controller.signal.aborted) setRecord(proof); })
      .catch(() => { if (!controller.signal.aborted) setDetailFailed(true); });
    return () => controller.abort();
  }, [selected, retry]);

  function reload() {
    setError(null);
    retryLoad((value) => value + 1);
  }

  function selectProof(id: string) {
    const url = new URL(window.location.href);
    if (url.searchParams.get("proof") !== id) {
      url.searchParams.set("proof", id);
      window.history.replaceState(window.history.state, "", url);
    }
    setSelected(id);
  }

  if (error) return <div className="proof-error" role="alert">
    <p>{t(error === 403 ? strings.proofs.forbidden : strings.proofs.loadError)}</p>
    <RclButton type="button" onClick={reload}>{t(strings.proofs.retry)}</RclButton>
  </div>;
  if (!summaries) return <p role="status">{t(strings.proofs.loading)}</p>;
  if (!summaries.length) return <p className="proof-empty" role="status">{t(strings.proofs.empty)}</p>;
  return <div className="proof-library" data-testid={selectors.proofs.surface}>
    <section className="proof-summary-grid" aria-label={t(strings.proofs.libraryLabel)} data-testid={selectors.proofs.list}>
      {summaries.map((summary) => <a
        key={summary.proof_id}
        className="proof-summary-card"
        href={`?proof=${summary.proof_id}`}
        aria-current={summary.proof_id === selected}
        data-testid={selectors.proofs.card}
        onClick={(event) => { event.preventDefault(); selectProof(summary.proof_id); }}
      >
        {summary.cover_front && <img src={assetURL(summary.proof_id, summary.cover_front)} alt={`${summary.title} ${t(strings.proofs.coverAlt)}`} loading="lazy" />}
        <span className="proof-summary-copy">
          <span className="proof-summary-title">{summary.title}</span>
          <span className="proof-summary-meta">{summary.version} · {summary.template_id} · {t(strings.proofs.pageCount, { count: summary.page_count ?? 0 })}</span>
          <span className="proof-badges">
            <Badge variant={gateVariant(summary.audit_passed)}>{summary.audit_passed ? t(strings.proofs.auditPassed) : t(strings.proofs.auditFailed)}</Badge>
            <Badge variant="neutral">{t(strings.proofs.coverCount, { count: summary.cover_count })}</Badge>
            <Badge variant="neutral">{t(strings.proofs.sceneCount, { count: summary.scene_count })}</Badge>
          </span>
          {summary.audit_warnings.length > 0 && <span className="proof-summary-meta">{t(strings.proofs.warningCount, { count: summary.audit_warnings.length })}</span>}
        </span>
      </a>)}
    </section>
    {detailFailed && <p className="proof-error" role="alert">{t(strings.proofs.detailError)}</p>}
    {record && <ProofDetail proof={record} />}
  </div>;
}

function ProofDetail({ proof }: { proof: ProofRecord }) {
  const { t } = useTranslation();
  const pdfURL = api(`/editions/${proof.edition_id}/proof/pdf`);
  const wholeBookURL = api(`/editions/${proof.edition_id}/proof/whole-book`);
  const epubURL = api(`/editions/${proof.edition_id}/proof/epub`);
  const contact = proof.preview?.contact_sheet;
  return <article className="proof-detail" data-testid={selectors.proofs.detail} aria-label={`${proof.title} ${proof.version ?? ""}`}>
    <header className="proof-detail-head">
      <div>
        <h2>{proof.title} <span className="proof-muted">{proof.version}</span></h2>
        <div className="proof-badges">
          <Badge variant={gateVariant(proof.audit?.passed)}>{proof.audit?.passed ? t(strings.proofs.auditPassed) : t(strings.proofs.auditFailed)}</Badge>
          {proof.template_id && <Badge variant="neutral">{proof.template_id}</Badge>}
          {proof.page_count && <Badge variant="neutral">{t(strings.proofs.pageCount, { count: proof.page_count })}</Badge>}
          {proof.audit?.warnings.map((warning) => <Badge key={warning} variant="warning">{warning}</Badge>)}
        </div>
        <p className="proof-muted">{t(strings.proofs.auditCaption)}</p>
      </div>
      <div className="proof-actions">
        <a href={wholeBookURL} target="_blank" rel="noreferrer">{t(strings.proofs.wholeBookPdf)}</a>
        <a href={pdfURL} target="_blank" rel="noreferrer">{t(strings.proofs.openPdf)}</a>
        <a href={epubURL} target="_blank" rel="noreferrer">{t(strings.proofs.openEpub)}</a>
      </div>
    </header>

    {proof.audit && <section className="proof-panel" data-testid={selectors.proofs.audit}>
      <h3>{t(strings.proofs.auditHeading)}</h3>
      <table className="proof-gates" data-testid={selectors.proofs.gates}>
        <thead><tr><th>{t(strings.proofs.gateColumn)}</th><th>{t(strings.proofs.resultColumn)}</th><th>{t(strings.proofs.evidenceColumn)}</th></tr></thead>
        <tbody>{proof.audit.gates.map((gate) => <tr key={gate.id}>
          <td>{gate.label}</td>
          <td><Badge variant={gateVariant(gate.passed)}>{gate.passed ? t(strings.proofs.pass) : gate.passed === false ? t(strings.proofs.fail) : t(strings.proofs.notice)}</Badge></td>
          <td className="proof-muted">{gate.detail}</td>
        </tr>)}</tbody>
      </table>
      {proof.audit.failures.length > 0 && <p className="proof-error">{proof.audit.failures.join(" · ")}</p>}
      {proof.audit.warnings.length > 0 && <p className="proof-muted">{proof.audit.warnings.join(" · ")}</p>}
    </section>}

    <section className="proof-panel" data-testid={selectors.proofs.covers}>
      <h3>{t(strings.proofs.coversHeading)}</h3>
      <div className="proof-covers">
        {proof.covers.map((cover) => <article className="proof-cover-card" data-testid={selectors.proofs.coverCard} key={cover.slug}>
          {cover.front_asset && <img src={assetURL(proof.proof_id, cover.front_asset)} alt={`${proof.title} — ${cover.style_name ?? cover.style_id}`} loading="lazy" />}
          <h4>{cover.style_name ?? cover.style_id}</h4>
          <p className="proof-muted">{cover.style_id}</p>
          {cover.palette && <p className="proof-muted">
            <span className="proof-swatches">{["paper", "ink", "accent"].map((key) => cover.palette?.[key] && <span key={key} className="proof-swatch" style={{ background: cover.palette?.[key] }} />)}</span>
            {" "}{cover.palette.paper} / {cover.palette.ink} / {cover.palette.accent}
          </p>}
          {typeof cover.contrast === "number" && <p className="proof-muted">{t(strings.proofs.contrastLabel, { contrast: cover.contrast })}</p>}
          <p className="proof-actions">
            {cover.wrap_asset && <a href={assetURL(proof.proof_id, cover.wrap_asset)} target="_blank" rel="noreferrer">{t(strings.proofs.wrapPreview)}</a>}
            {cover.pdf_asset && <a href={assetURL(proof.proof_id, cover.pdf_asset)}>{t(strings.proofs.coverPdf)}</a>}
            {cover.receipt_asset && <a href={assetURL(proof.proof_id, cover.receipt_asset)}>{t(strings.proofs.receipt)}</a>}
          </p>
        </article>)}
      </div>
    </section>

    <section className="proof-panel" data-testid={selectors.proofs.interior}>
      <h3>{t(strings.proofs.interiorHeading)}</h3>
      {contact && <a href={assetURL(proof.proof_id, contact)} target="_blank" rel="noreferrer">
        <img className="proof-contact" src={assetURL(proof.proof_id, contact)} alt={`${proof.title} ${t(strings.proofs.contactAlt)}`} loading="lazy" />
      </a>}
      {proof.spreads.length > 0 && <div className="proof-spreads">
        {proof.spreads.map((spread) => <figure className="proof-spread" key={spread.spread}>
          <img src={assetURL(proof.proof_id, spread.asset)} alt={`${t(strings.proofs.spreadAlt)} ${spread.spread}`} loading="lazy" />
          <figcaption className="proof-muted">{t(strings.proofs.spreadCaption, { spread: spread.spread, left: spread.pages[0], right: spread.pages[1] })}</figcaption>
        </figure>)}
      </div>}
    </section>

    <section className="proof-panel" data-testid={selectors.proofs.scenes}>
      <h3>{t(strings.proofs.scenesHeading)}</h3>
      <div className="proof-scenes">
        {proof.scenes.map((scene) => <article className="proof-scene" data-testid={selectors.proofs.sceneCard} key={scene.id}>
          {scene.asset && <img src={assetURL(proof.proof_id, scene.asset)} alt={`${t(strings.proofs.sceneAlt)} ${scene.number}`} loading="lazy" />}
          <span className="proof-muted">{t(strings.proofs.sceneLabel, { number: scene.number })} · {scene.style_id ?? ""}</span>
          <span className="proof-mono">{scene.model}{scene.tier ? ` / ${scene.tier}` : ""} · seed {scene.seed}</span>
          {scene.prompt && <details><summary>{t(strings.proofs.promptLabel)}</summary><p>{scene.prompt}</p></details>}
        </article>)}
      </div>
    </section>
  </article>;
}
