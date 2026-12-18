import { useState } from "react";
import { Link } from "react-router-dom";
import { jobsApi, type Fact, type Opening } from "../../api/jobs";
import type { Run, WritingSelection } from "../../api/studio";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";

type Props = {
  selection: WritingSelection;
  onOpening?: (opening?: Opening) => void;
  disabled: boolean;
  localOnly: boolean;
  onChange: (value: WritingSelection) => void;
};
export function WritingMaterials({
  selection,
  onOpening,
  onChange,
  disabled,
  localOnly,
}: Props) {
  const { t } = useTranslation();
  const labels = strings.workspace;
  const [catalog, setCatalog] = useState<{
    facts: Fact[];
    openings: Opening[];
  }>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState("");
  const [label, setLabel] = useState("");
  const [content, setContent] = useState("");
  const ids = selection.factIds ?? [];
  const count = ids.length + Number(!!selection.openingId);
  async function load() {
    setLoading(true);
    setError("");
    try {
      const [facts, openings] = await Promise.all([
        jobsApi.facts(),
        jobsApi.openings(),
      ]);
      setCatalog({
        facts: facts.facts,
        openings: openings.openings,
      });
    } catch {
      setError(t(labels.evidenceLoad));
    } finally {
      setLoading(false);
    }
  }
  async function add() {
    if (!catalog) return;
    setLoading(true);
    setError("");
    try {
      const { fact } = await jobsApi.addFact({
        label: label.trim(),
        content: content.trim(),
      });
      setCatalog({ ...catalog, facts: [fact, ...catalog.facts] });
      onChange({ ...selection, factIds: [...ids, fact.id] });
      setContent("");
      setLabel("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : t(labels.evidenceLoad));
    } finally {
      setLoading(false);
    }
  }
  return (
    <details
      className="material-picker"
      onToggle={(event) => {
        if (event.currentTarget.open && !loading) void load();
      }}
    >
      <summary>
        {t(labels.savedMaterial)}
        {count > 0 && <strong> · {count}</strong>}
      </summary>
      {error && <p role="alert">{error}</p>}
      {loading && <progress />}
      {catalog && (
        <fieldset disabled={disabled || loading}>
          <label>
            {t(labels.selectedOpening)}
            <select
              value={selection.openingId ?? ""}
              onChange={(e) => {
                onOpening?.(
                  catalog.openings.find((o) => o.id === e.target.value),
                );
                onChange({
                  ...selection,
                  openingId: e.target.value || undefined,
                });
              }}
            >
              <option value="">{t(labels.chooseOpening)}</option>
              {catalog.openings.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.title} · {o.company}
                </option>
              ))}
            </select>
          </label>
          <div className="material-facts">
            {catalog.facts.length === 0 && <p>{t(labels.noFacts)}</p>}
            {catalog.facts.map((f) => (
              <label key={f.id}>
                <input
                  type="checkbox"
                  checked={ids.includes(f.id)}
                  onChange={(e) =>
                    onChange({
                      ...selection,
                      factIds: e.target.checked
                        ? [...ids, f.id]
                        : ids.filter((id) => id !== f.id),
                    })
                  }
                />
                <span>
                  <strong>{f.label}</strong>
                  <br />
                  {f.content}
                </span>
              </label>
            ))}
          </div>
          <details>
            <summary>{t(labels.newFact)}</summary>
            <label>
              {t(labels.factLabel)}
              <input
                type="text"
                value={label}
                onChange={(e) => setLabel(e.target.value)}
              />
            </label>
            <label>
              {t(labels.factBody)}
              <textarea
                value={content}
                rows={3}
                onChange={(e) => setContent(e.target.value)}
              />
            </label>
            <button
              type="button"
              disabled={!label.trim() || !content.trim()}
              onClick={() => void add()}
            >
              {t(labels.saveFact)}
            </button>
          </details>
          <Link to="/jobs" target="_blank" rel="noreferrer">
            {t(labels.manageJobs)}
          </Link>
        </fieldset>
      )}
      {count > 0 && !localOnly && <p>{t(labels.materialPrivacy)}</p>}
    </details>
  );
}

export function ClaimNotes({
  run,
  index,
  text,
  selection,
}: {
  run: Run;
  index: number;
  text: string;
  selection: WritingSelection;
}) {
  const { t } = useTranslation();
  const labels = strings.workspace;
  const claims = run.claims?.[index];
  const facts = run.material?.facts ?? [];
  if (
    run.drafts?.[index] !== text ||
    selection.materialFrom !== run.request.materialFrom ||
    selection.openingId !== run.request.openingId ||
    JSON.stringify(selection.factIds ?? []) !==
      JSON.stringify(run.request.factIds ?? [])
  )
    return <p className="claim-notes">{t(labels.refreshClaims)}</p>;
  if (!claims?.length) return null;
  const flags = claims.filter((c) => !c.factIds.length).length;
  return (
    <details className="claim-notes">
      <summary>
        {t(labels.reviewClaims)} · {claims.length}
        {flags > 0 && (
          <strong>
            {" "}
            · {t(labels.checkRecords)} ({flags})
          </strong>
        )}
      </summary>
      <p>{t(labels.reviewClaimsHint)}</p>
      {claims.map((c, i) => (
        <article key={i}>
          <p>{c.text}</p>
          {c.factIds.length ? (
            facts
              .filter((f) => c.factIds.includes(f.id))
              .map((f) => (
                <div key={f.id}>
                  <strong>{f.label}</strong> · {f.content}
                </div>
              ))
          ) : (
            <strong>{t(labels.checkRecords)}</strong>
          )}
        </article>
      ))}
    </details>
  );
}
