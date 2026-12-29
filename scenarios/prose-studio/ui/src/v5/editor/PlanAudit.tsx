import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { Piece, Project } from "../desk";
import { useVolume } from "./volume";
import {
  auditKey,
  auditManuscriptText,
  auditPlan,
  readPlanTitles,
  type PlanAuditResponse,
  type PlanAuditInput,
} from "./planAudit";

const labels = strings.studioEditor;

type Outcome =
  | { kind: "done"; response: PlanAuditResponse; key: string }
  | { kind: "error"; message: string; key: string }
  | { kind: "cancelled"; key: string };

export function PlanAudit({
  p,
  project,
}: {
  p: Piece;
  project: Project;
}) {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const [fileName, setFileName] = useState("");
  const [planText, setPlanText] = useState("");
  const [planError, setPlanError] = useState("");
  const [titles, setTitles] = useState<string[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [last, setLast] = useState<PlanAuditInput | null>(null);
  const controller = useRef<AbortController | null>(null);
  const volume = useVolume(p, project, open, "proof");

  useEffect(() => () => controller.current?.abort(), []);

  const manuscript = useMemo(
    () => auditManuscriptText(volume.items),
    [volume.items],
  );
  const key = auditKey(planText, p, volume.items);
  const stale = outcome !== null && outcome.key !== key;
  const matchIndex = titles
    ? titles.findIndex((title) => title === p.title.trim())
    : -1;

  function reset() {
    controller.current?.abort();
    setOutcome(null);
    setBusy(false);
    setLast(null);
  }

  async function chooseFile(file: File | undefined) {
    controller.current?.abort();
    setBusy(false);
    setLast(null);
    setPlanError("");
    if (!file) {
      setFileName("");
      setPlanText("");
      setTitles(null);
      return;
    }
    const text = await file.text();
    const parsed = readPlanTitles(text);
    setFileName(file.name);
    setPlanText(text);
    if (!parsed) {
      setTitles(null);
      setPlanError(t(labels.planAuditBadPlan));
      return;
    }
    setTitles(parsed.titles);
    if (!parsed.titles.includes(p.title.trim()))
      setPlanError(t(labels.planAuditNoChapter));
  }

  async function run() {
    if (!planText || !titles) {
      setPlanError(t(labels.planAuditNoFile));
      return;
    }
    const chapter = titles.findIndex((title) => title === p.title.trim());
    if (chapter < 0) {
      setPlanError(t(labels.planAuditNoChapter));
      return;
    }
    const input: PlanAuditInput = { plan: planText, manuscript, chapter: chapter + 1 };
    setPlanError("");
    setLast(input);
    controller.current?.abort();
    const next = new AbortController();
    controller.current = next;
    setBusy(true);
    setOutcome(null);
    try {
      const response = await auditPlan(input, next.signal);
      if (next.signal.aborted) return;
      setOutcome({ kind: "done", response, key });
    } catch (error) {
      if (next.signal.aborted) {
        setOutcome({ kind: "cancelled", key });
        return;
      }
      setOutcome({
        kind: "error",
        message: error instanceof Error && error.message ? error.message : t(labels.planAuditFailed),
        key,
      });
    } finally {
      if (controller.current === next) {
        controller.current = null;
        setBusy(false);
      }
    }
  }

  function cancel() {
    controller.current?.abort();
    controller.current = null;
    setBusy(false);
  }

  return (
    <section className="pfPlanAudit">
      <button
        className="outline"
        aria-expanded={open}
        onClick={() => {
          if (open) reset();
          setOpen(!open);
        }}
      >
        {t(open ? labels.planAuditClose : labels.planAuditOpen)}
      </button>
      {open && (
        <div>
          <p className="edInfo">{t(labels.planAuditIntro)}</p>
          <label>
            {t(labels.planAuditFile)}
            <input
              type="file"
              accept=".json,application/json"
              disabled={busy}
              onChange={(e) => void chooseFile(e.target.files?.[0])}
            />
            <small>{t(labels.planAuditFileHelp)}</small>
          </label>
          {fileName && <p className="tag" dir="auto">{fileName}</p>}
          {planError && <p role="alert">{planError}</p>}
          <div className="row">
            <button
              className="primary"
              disabled={busy || !planText || !titles || matchIndex < 0 || volume.loading || !!volume.error}
              onClick={() => void run()}
            >
              {t(labels.planAuditAction)}
            </button>
            {busy && (
              <button onClick={cancel}>{t(labels.planAuditCancel)}</button>
            )}
            {!busy && last && (outcome?.kind === "error" || outcome?.kind === "cancelled") && (
              <button onClick={() => void run()}>{t(labels.planAuditRetry)}</button>
            )}
          </div>
          {volume.loading && <p role="status">{t(labels.planAuditChecking)}</p>}
          {volume.error && <p role="alert">{volume.error.message}</p>}
          {busy && !volume.loading && (
            <p role="status">{t(labels.planAuditChecking)}</p>
          )}
          {outcome?.kind === "cancelled" && (
            <p role="status">{t(labels.planAuditCancelled)}</p>
          )}
          {outcome?.kind === "error" && (
            <p role="alert">
              {t(labels.planAuditFailed)} {outcome.message}
            </p>
          )}
          {outcome && stale && (
            <p role="status">{t(labels.planAuditStale)}</p>
          )}
          {outcome?.kind === "done" && !stale && (
            <Results response={outcome.response} />
          )}
          <p className="edInfo">{t(labels.planAuditLimitations)}</p>
        </div>
      )}
    </section>
  );
}

function Results({ response }: { response: PlanAuditResponse }) {
  const { t } = useTranslation();
  const status = response.status;
  if (status !== "complete" && status !== "partial") {
    return (
      <p role="alert">
        {t(labels.planAuditUnavailable)}{" "}
        {response.unavailableReason || ""}
      </p>
    );
  }
  const findings = response.chapters.flatMap((chapter) => chapter.findings);
  const skipped = response.chapters.reduce(
    (n, chapter) => n + (chapter.skipped?.length ?? 0),
    0,
  );
  const partial = status === "partial";
  return (
    <div className="pfPlanResults">
      {response.planTitle && (
        <p className="tag" dir="auto">{response.planTitle}</p>
      )}
      {partial && (
        <p role="alert">
          {t(labels.planAuditUnavailable)}{" "}
          {response.unavailableReason || ""}
        </p>
      )}
      <h3>
        {findings.length
          ? t(labels.planAuditFindings, { count: findings.length })
          : t(labels.planAuditNoFindings)}
      </h3>
      {findings.map((finding, index) => (
        <article
          key={
            [finding.chapter, finding.line, finding.planField, index].join(":")
          }
          className="edSource"
        >
          <span className="tag">{finding.severity}</span>{" "}
          <span className="tag">{finding.kind}</span>
          <h4 dir="auto">{finding.summary}</h4>
          <div className="pfEvidence">
            <span className="tag">{t(labels.planAuditActual)}</span>
            <p className="edInfo">
              {t(labels.planAuditLocation, {
                title: finding.chapterTitle,
                line: finding.line,
              })}
            </p>
            <blockquote className="pfQuote" dir="auto">
              <mark>{finding.actualQuote}</mark>
            </blockquote>
            <span className="tag">{t(labels.planAuditPlan)}</span>
            <p className="edInfo">
              {finding.planLine
                ? t(labels.planAuditPlanLocation, {
                    field: finding.planField,
                    line: finding.planLine,
                  })
                : t(labels.planAuditPlanField, { field: finding.planField })}
            </p>
            <blockquote className="pfQuote" dir="auto">
              <mark>{finding.planQuote}</mark>
            </blockquote>
          </div>
          <p dir="auto">{finding.explanation}</p>
        </article>
      ))}
      {skipped > 0 && (
        <p className="edInfo">
          {t(labels.planAuditSkipped, { count: skipped })}
        </p>
      )}
      <p className="edInfo" dir="auto">{response.notice || t(labels.planAuditLimitations)}</p>
      <p className="edInfo">{t(labels.planAuditLimitations)}</p>
      {response.localOnly && !response.uploaded && !response.stored && (
        <p className="edInfo">{t(labels.planAuditReadOnly)}</p>
      )}
    </div>
  );
}
