import { OriginalEvidence, SourceText } from "./Sources";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { decision } from "./comparison";
import { PairedPassages } from "./PairedPassages";
import { keepFinding } from "./keepFinding";
import { findingContext } from "./findingContext";
import type { Workspace } from "./useDraft";
import type { Finding } from "./findings";
export function FindingCard({
  w,
  finding: f,
  index,
  total,
  step,
  evidence,
}: {
  w: Workspace;
  finding: Finding;
  index: number;
  total: number;
  step: (n: number) => void;
  evidence: boolean;
}) {
  const { t } = useTranslation();

  const [action, setAction] = useState("");
  const kept = f.comparison && decision(w.piece, f.comparison);
  const [reason, setReason] = useState("");
  const [edit, setEdit] = useState(f.quote);
  const p = w.piece;
  const navigate = useNavigate();
  const canEdit =
    f.offset >= 0 &&
    p.text.slice(f.offset, f.offset + f.quote.length) === f.quote;
  const context = canEdit
    ? findingContext(p.text, f.offset, f.quote)
    : { before: "", after: "" };
  function apply() {
    if (action === "keep") {
      w.run(async (current) => {
        await keepFinding(
          current,
          f,
          reason,
          w.commit,
          t(strings.studioEditor.continuityStale),
        );
        setAction("");
        if (!f.comparison) await navigate("?mode=Return");
      });
    } else if (canEdit) {
      const candidate =
        p.text.slice(0, f.offset) +
        edit +
        p.text.slice(f.offset + f.quote.length);
      w.propose(candidate, reason || f.label);
    }
  }
  return (
    <section className="pfProof">
      <div className="pfPager">
        <button
          aria-label={t(strings.studioEditor.previousFinding)}
          disabled={total <= 1}
          onClick={() => step(-1)}
        >
          ‹
        </button>
        <span>
          {index + 1} {t(strings.studioEditor.of)} {total}{" "}
          {t(strings.studioEditor.passages, { count: total })}
        </span>
        <button
          aria-label={t(strings.studioEditor.nextFinding)}
          disabled={total <= 1}
          onClick={() => step(1)}
        >
          ›
        </button>
      </div>
      <h2>{f.label}</h2>
      {f.comparison ? (
        <PairedPassages piece={p} id={f.id} pair={f.comparison} />
      ) : (
        <div className="pfQuote" style={{ overflowWrap: "anywhere" }}>
          {context.before}
          <mark>{f.quote}</mark>
          {context.after}
        </div>
      )}
      <p>{f.detail}</p>
      {evidence && (
        <div className="pfEvidence">
          <span className="tag">{t(strings.studioEditor.source)}</span>
          <SourceText
            text={
              f.passages || p.source || t(strings.studioEditor.noSourceAttached)
            }
          />
          <OriginalEvidence runId={p.runId} />
        </div>
      )}
      {kept?.resolved && (
        <div className="pfSaved">
          <span className="tag">{t(strings.studioEditor.decision)}</span>
          <p role="status" dir="auto">
            {kept.reason}
          </p>
          <button
            className="outline"
            disabled={w.busy}
            onClick={() =>
              w.save(
                "/notes/" + encodeURIComponent(kept.id),
                { resolved: false, reason: kept.reason },
                undefined,
                "PATCH",
              )
            }
          >
            {t(strings.studioEditor.reopen)}
          </button>
        </div>
      )}
      {action ? (
        <div className="pfSaved">
          {action === "edit" && (
            <label>
              {t(strings.studioEditor.revision)}
              <textarea
                value={edit}
                onChange={(e) => setEdit(e.target.value)}
              />
            </label>
          )}
          <label>
            {t(strings.studioEditor.reason)}
            <textarea
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </label>
          <button
            className="primary"
            disabled={
              w.busy || (action === "keep" ? !reason.trim() : edit === f.quote)
            }
            onClick={apply}
          >
            {action === "keep"
              ? t(strings.studioEditor.saveDecision)
              : t(strings.studioEditor.reviewChanges)}
          </button>
          <button onClick={() => setAction("")}>
            {t(strings.studioEditor.cancel)}
          </button>
        </div>
      ) : (
        <div className="pfActions">
          <button
            className="primary"
            disabled={!canEdit}
            onClick={() => {
              setReason("");
              setAction("edit");
            }}
          >
            {t(strings.studioEditor.revise)}
          </button>
          {!kept?.resolved && (
            <button
              className="outline"
              onClick={() => {
                setReason(kept?.reason ?? "");
                setAction("keep");
              }}
            >
              {t(strings.studioEditor.keepWithReason)}
            </button>
          )}
        </div>
      )}
    </section>
  );
}
