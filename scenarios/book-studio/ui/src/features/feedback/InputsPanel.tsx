import { useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";

import { fetchGuidancePrompt, type FormAxis, type ProofRecord, type QualityConfig } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useQualityCheck, useSnapshot } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { humanizeId, shortId } from "../../lib/bookFormat";

interface InputsPanelProps {
  editionId: string;
  proof: ProofRecord | null;
  config: QualityConfig;
}

function show(value: unknown): string {
  if (value === null || value === undefined) return "";
  if (typeof value === "string") return value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  return JSON.stringify(value);
}

/** Which choices were set on purpose and which the generator rolled. */
function Axes({ axes }: { axes?: FormAxis[] }) {
  const { t } = useTranslation();
  if (!axes || axes.length === 0) return null;
  return (
    <ul className="record-axes">
      {axes.map((axis) => (
        <li key={axis.axis} data-source={axis.source}>
          <span className="record-axis-name">{axis.axis}</span>
          <span className="record-axis-value">{show(axis.value)}</span>
          <span className="record-axis-source">{axis.source === "rng" || axis.source === "random" ? t(strings.production.rolled) : axis.source}</span>
        </li>
      ))}
    </ul>
  );
}

/**
 * What went into this exact edition: the guidance it was made under, the
 * styles, fonts, models and routes, the checks it passed, and the feedback
 * it inherits from books made the same way. It is the other half of a
 * review: feedback says what to change, this says what there is to change.
 */
export function InputsPanel({ editionId, proof, config }: InputsPanelProps) {
  const { t } = useTranslation();
  const snapshot = useSnapshot(editionId, true);
  const check = useQualityCheck(editionId, true);
  const [prompt, setPrompt] = useState<{ status: "idle" | "loading" | "error" } | { status: "ready"; text: string }>({ status: "idle" });
  const [copied, setCopied] = useState(false);

  function loadPrompt() {
    setPrompt({ status: "loading" });
    fetchGuidancePrompt(editionId)
      .then((text) => { setPrompt({ status: "ready", text }); })
      .catch(() => { setPrompt({ status: "error" }); });
  }
  function copyPrompt() {
    if (prompt.status !== "ready") return;
    navigator.clipboard.writeText(prompt.text).then(() => { setCopied(true); }).catch(() => { setCopied(false); });
  }

  const data = snapshot.data;
  const posture = data ? config.postures[data.guidance.posture] : undefined;
  const gates = proof?.audit?.gates ?? [];
  const trim = data?.brief?.trim;
  const facts = data ? [
    { label: t(strings.production.briefType), value: humanizeId(data.book.book_type ?? data.book.template_id) },
    { label: t(strings.production.briefTrim), value: trim?.width_in && trim.height_in ? t(strings.production.briefTrimValue, { width: trim.width_in, height: trim.height_in }) : "" },
    { label: t(strings.production.briefPages), value: data.book.page_count === undefined ? "" : formatNumber(data.book.page_count) },
    { label: t(strings.production.briefWords), value: typeof data.brief?.total_words === "number" ? formatNumber(data.brief.total_words) : "" },
    { label: t(strings.production.briefSpreads), value: typeof data.brief?.spread_count === "number" ? formatNumber(data.brief.spread_count) : "" },
  ].filter((fact) => fact.value !== "") : [];

  return (
    <div className="record" data-testid={selectors.production.record}>
      <p className="studio-muted record-intro">{t(strings.production.intro)}</p>
      <div className="record-body">
          {snapshot.isPending && <p role="status">{t(strings.production.loading)}</p>}
          {snapshot.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.production.loadError)}</p>}
          {data && (
            <>
              <p className="slug">
                <span>{t(strings.production.snapshotId, { id: shortId(data.snapshot_id) })}</span>
                <span>{t(strings.production.editionId, { id: shortId(data.edition_id) })}</span>
                {data.execution.generation_dates.map((date) => <span key={date}>{date}</span>)}
              </p>

              <section className="record-brief" aria-labelledby="record-brief-heading">
                <h4 id="record-brief-heading" className="studio-eyebrow">{t(strings.production.brief)}</h4>
                {data.brief?.reader_promise
                  ? <p className="record-promise">{data.brief.reader_promise}</p>
                  : <p className="studio-muted">{t(strings.production.briefUnrecorded)}</p>}
                <dl className="record-facts">
                  {facts.map((fact) => <div key={fact.label}><dt>{fact.label}</dt><dd>{fact.value}</dd></div>)}
                </dl>
              </section>

              <h4 className="studio-eyebrow">{t(strings.production.madeWith)}</h4>
              <div className="record-grid">
                <div className="record-cell">
                  <h4 className="studio-eyebrow">{t(strings.production.posture)}</h4>
                  <p className="record-strong">{posture?.label ?? data.guidance.posture}</p>
                  {posture?.summary && <p className="studio-muted">{posture.summary}</p>}
                  {!data.guidance.recorded && <p className="studio-muted">{t(strings.production.guidanceUnrecorded)}</p>}
                </div>
                <div className="record-cell">
                  <h4 className="studio-eyebrow">{t(strings.production.skills)}</h4>
                  {data.guidance.skills.length === 0
                    ? <p className="studio-muted">{t(strings.production.none)}</p>
                    : (
                      <ul className="record-list">
                        {data.guidance.skills.map((skill) => (
                          <li key={skill.id}>
                            <span className="studio-mono">{skill.id}</span>
                            {skill.revision !== null && skill.revision !== undefined && <span className="studio-muted"> {t(strings.production.revision, { revision: skill.revision })}</span>}
                            {skill.usage && <span className="studio-muted"> · {skill.usage}</span>}
                          </li>
                        ))}
                      </ul>
                    )}
                </div>
                <div className="record-cell">
                  {data.recipe.credits && <>
                    <h4 className="studio-eyebrow">{t(strings.production.credits)}</h4>
                    {data.recipe.credits.tasks.map((credit, index) => (
                      <p key={index}><strong>{credit.task}</strong> · {credit.agent} · {credit.execution} · {credit.model ?? t(strings.production.modelUnknown)}</p>
                    ))}
                    <p className="studio-muted">{data.recipe.credits.source}</p>
                  </>}
                  <h4 className="studio-eyebrow">{t(strings.production.models)}</h4>
                  <p className="studio-mono">{data.recipe.models.join(", ") || t(strings.production.none)}</p>
                  <h4 className="studio-eyebrow">{t(strings.production.routes)}</h4>
                  <p className="studio-mono">{data.recipe.routes.join(", ") || t(strings.production.none)}</p>
                </div>
                <div className="record-cell">
                  <h4 className="studio-eyebrow">{t(strings.production.fonts)}</h4>
                  {data.recipe.fonts.length === 0
                    ? <p className="studio-muted">{t(strings.production.none)}</p>
                    : <ul className="record-list">{data.recipe.fonts.map((font) => <li key={`${font.role ?? ""}-${font.id ?? font.family ?? ""}`}>{font.family ?? font.id} <span className="studio-muted">{[font.role, font.license].filter(Boolean).join(" · ")}</span></li>)}</ul>}
                </div>
              </div>

              {data.guidance.deviations.length > 0 && (
                <div className="record-block">
                  <h4 className="studio-eyebrow">{t(strings.production.deviations)}</h4>
                  <ul className="record-list">
                    {data.guidance.deviations.map((deviation) => <li key={deviation.note}>{deviation.note}{deviation.why ? <span className="studio-muted"> — {deviation.why}</span> : null}</li>)}
                  </ul>
                </div>
              )}

              {data.recipe.styles.covers.length > 0 && (
                <details className="record-block">
                  <summary className="studio-eyebrow">{t(strings.production.coverChoices, { count: data.recipe.styles.covers.length })}</summary>
                  {data.recipe.styles.covers.map((cover) => (
                    <div key={cover.name} className="record-item">
                      <p><span className="record-strong">{cover.style_name ?? cover.style_id ?? cover.name}</span> <span className="studio-mono">{[cover.route, cover.seed === null || cover.seed === undefined ? null : t(strings.production.seed, { seed: cover.seed })].filter(Boolean).join(" · ")}</span></p>
                      <Axes axes={cover.form} />
                    </div>
                  ))}
                </details>
              )}

              {data.recipe.styles.illustrations.length > 0 && (
                <details className="record-block">
                  <summary className="studio-eyebrow">{t(strings.production.illustrationChoices, { count: data.recipe.styles.illustrations.length })}</summary>
                  {data.recipe.styles.illustrations.map((item) => (
                    <div key={item.id} className="record-item">
                      <p><span className="record-strong">{item.id}</span> <span className="studio-mono">{[item.style_id, item.model, item.tier, item.seed === null || item.seed === undefined ? null : t(strings.production.seed, { seed: item.seed })].filter(Boolean).join(" · ")}</span></p>
                      {item.prompt && <p className="record-prompt">{item.prompt}</p>}
                      <Axes axes={item.form} />
                    </div>
                  ))}
                </details>
              )}

              {gates.length > 0 && (
                <details className="record-block">
                  <summary className="studio-eyebrow">{t(strings.production.gates, { count: gates.length })}</summary>
                  <ul className="record-gates">
                    {gates.map((gate) => (
                      <li key={gate.id} data-passed={gate.passed === null ? "unknown" : String(gate.passed)}>
                        <span className="record-gate-result">{gate.passed === true ? t(strings.production.gatePass) : gate.passed === false ? t(strings.production.gateFail) : t(strings.production.gateNotice)}</span>
                        <span>{gate.label}</span>
                        {gate.detail && <span className="studio-muted">{gate.detail}</span>}
                      </li>
                    ))}
                  </ul>
                </details>
              )}

              {check.data && (check.data.shared_findings.length > 0 || check.data.warnings.length > 0) && (
                <details className="record-block" data-testid={selectors.production.check}>
                  <summary className="studio-eyebrow">{t(strings.production.inherited, { count: check.data.shared_findings.length })}</summary>
                  <p className="studio-muted">{check.data.summary}</p>
                  <ul className="record-list">
                    {check.data.shared_findings.map((finding) => <li key={finding.id}>{finding.title}<span className="studio-muted"> — {finding.why}</span></li>)}
                    {check.data.warnings.map((warning) => <li key={warning} className="studio-muted">{warning}</li>)}
                  </ul>
                </details>
              )}

              {data.unknowns.length > 0 && (
                <details className="record-block">
                  <summary className="studio-eyebrow">{t(strings.production.unknowns, { count: data.unknowns.length })}</summary>
                  <p className="studio-mono">{data.unknowns.join(", ")}</p>
                </details>
              )}

              <div className="record-block">
                <h4 className="studio-eyebrow">{t(strings.production.promptHeading)}</h4>
                <p className="studio-muted">{t(strings.production.promptIntro)}</p>
                <div className="record-prompt-actions">
                  <Button shape="square" variant="secondary" size="sm" pending={prompt.status === "loading"} onClick={loadPrompt}>{t(strings.production.promptLoad)}</Button>
                  {prompt.status === "ready" && (
                    <Button shape="square" variant="ghost" size="sm" onClick={copyPrompt}>{t(copied ? strings.production.promptCopied : strings.production.promptCopy)}</Button>
                  )}
                </div>
                {prompt.status === "error" && <p className="studio-notice" data-tone="error" role="alert">{t(strings.production.loadError)}</p>}
                {prompt.status === "ready" && <pre className="record-prompt-text">{prompt.text}</pre>}
              </div>
            </>
          )}
      </div>
    </div>
  );
}
