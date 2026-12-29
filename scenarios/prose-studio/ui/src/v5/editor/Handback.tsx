import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState } from "react";
import { Link } from "react-router-dom";
import type { Workspace } from "./useDraft";
import { download, path, useVersions } from "./data";
import { sections } from "./findings";
export function Handback({
  w,
  suggestions,
}: {
  w: Workspace;
  suggestions: number;
}) {
  const { t } = useTranslation();

  const p = w.piece;
  const versions = useVersions(p.id);
  const [decision, setDecision] = useState(p.reviewNote ?? "");
  const [signed, setSigned] = useState(false);
  const reviewed = p.reviewed ?? p.status === "reviewed";
  const notes = p.notes.filter((n) => !n.resolved);
  const ledger = p.source?.match(/^review:(.+)@([^@]+)$/);
  const edits = versions.data?.versions.filter(
    (v) => v.label === "Accepted changes",
  ).length;
  function record() {
    download(
      p.title + "-private.json",
      JSON.stringify(
        {
          pieceId: p.id,
          revisionId: p.headId,
          title: p.title,
          notes: p.notes,
          reviewNote: p.reviewNote,
          history: versions.data?.versions.map((v) => ({
            id: v.id,
            label: v.label,
            at: v.createdAt,
            actor: v.actor,
          })),
        },
        null,
        2,
      ),
      "application/json",
    );
  }
  return (
    <>
      <section className="pfProof pfReceipt">
        <div className="pfLine">
          <span className="tag">{t(strings.studioEditor.editorialRecord)}</span>
          <span className="pfSeal">
            {reviewed
              ? t(strings.studioEditor.reviewed)
              : p.status === "changed"
                ? t(strings.studioEditor.changed)
                : t(strings.studioEditor.unchecked)}
          </span>
        </div>
        <h2>{p.title}</h2>
        <div className="pfNumbers">
          <span>
            {edits ?? "—"}
            <small>{t(strings.studioEditor.edits)}</small>
          </span>
          <span>
            {p.notes.filter((n) => n.resolved && n.reason).length}
            <small>{t(strings.studioEditor.kept)}</small>
          </span>
          <span>
            {notes.length}
            <small>{t(strings.studioEditor.questions)}</small>
          </span>
        </div>
        {!!notes.length && (
          <div className="pfRecord">
            <h3>{notes[0]?.text}</h3>
            <Link className="link" to={path(p.id, "write?tab=Notes")}>
              {t(strings.studioEditor.openManuscriptNotes)}
            </Link>
          </div>
        )}
      </section>
      <details className="edRelease">
        <summary>{t(strings.studioEditor.finalRead2)}</summary>
        <p>
          {t(
            strings.studioEditor
              .thisPrivateReviewLeavesOpenQuestionsAndOfficialVe,
          )}
        </p>
        <label>
          {t(strings.studioEditor.lastThoughts)}
          <textarea
            id="edDecision"
            value={decision}
            onChange={(e) => setDecision(e.target.value)}
            rows={3}
          />
        </label>
        <button
          className="primary"
          disabled={w.busy || !p.text.trim()}
          onClick={() =>
            w.save(
              "/working",
              { reviewed: true, reviewNote: decision },
              () => setSigned(true),
              "PUT",
            )
          }
        >
          {t(strings.studioEditor.markReviewed)}
        </button>
        {reviewed && signed && (
          <p role="status">{t(strings.studioEditor.finalReadSaved)}</p>
        )}
      </details>
      {ledger && (
        <Link
          className="link"
          to={
            "/classic/review?" +
            new URLSearchParams({
              deliverable_id: ledger[1] ?? "",
              version: ledger[2] ?? "",
            }).toString()
          }
        >
          {t(strings.studioEditor.reviewOriginalDeliverable)}
        </Link>
      )}
      <div className="pfActions">
        <Link className="outline" to={path(p.id, "reader")}>
          {t(strings.studioEditor.readCleanCopy)}
        </Link>
        <Link className="primary" to={path(p.id, "export")}>
          {t(strings.studioEditor.exportCleanCopy)}
        </Link>
      </div>
      <p className="edInfo">
        {t(
          strings.studioEditor
            .yourNotesSourceMaterialAndChecksStayOutOfTheReade,
        )}
      </p>
      <details>
        <summary>
          {t(strings.studioEditor.suggestions)} {suggestions}
        </summary>
        {sections.slice(0, -1).map(([key, label]) => (
          <Link key={key} to={"?mode=" + key}>
            {t(label)} →
          </Link>
        ))}
      </details>
      <button className="outline" disabled={!versions.data} onClick={record}>
        {t(strings.studioEditor.downloadPrivateNotes)}
      </button>
      <p className="edInfo">
        {t(
          strings.studioEditor
            .theSeparateJSONIncludesPassageExcerptsPrivateDeci,
        )}
      </p>
      {versions.error && <p role="alert">{versions.error.message}</p>}
    </>
  );
}
