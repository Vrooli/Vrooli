import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { Piece, Project } from "../desk";
import { useVolume } from "./volume";
import {
  auditKey,
  auditManuscriptText,
  auditPlan,
  matchPlanChapter,
  parsePlan,
  type ParsedPlan,
  type PlanAuditResponse,
  type PlanAuditInput,
} from "./planAudit";
import { PlanLocalComparison } from "./PlanLocalComparison";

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
  const [plan, setPlan] = useState<ParsedPlan | null>(null);
  const [planError, setPlanError] = useState("");
  const [busy, setBusy] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(null);
  const [last, setLast] = useState<PlanAuditInput | null>(null);
  const controller = useRef<AbortController | null>(null);
  const volume = useVolume(p, project, open, "proof");

  useEffect(() => () => controller.current?.abort(), []);

  const outline = useMemo(
    () => project.pieces.filter((item) => !item.cut),
    [project.pieces],
  );
  const orderReady =
    !volume.loading && !volume.fetching && !volume.error;
  const pieces = useMemo(() => {
    if (!orderReady) return null;
    if (volume.items.length !== outline.length || outline.length === 0)
      return null;
    const byId = new Map(volume.items.map((item) => [item.id, item]));
    const ordered: Piece[] = [];
    for (const entry of outline) {
      const item = byId.get(entry.id);
      if (!item || item.cut || item.projectId !== project.id) return null;
      ordered.push(
        item.id === p.id
          ? { ...item, title: p.title, text: p.text }
          : item,
      );
    }
    return ordered;
  }, [orderReady, volume.items, outline, project.id, p.id, p.title, p.text]);

  const titles = useMemo(
    () => plan?.chapters.map((chapter) => chapter.title) ?? [],
    [plan],
  );
  const match = useMemo(
    () => (plan ? matchPlanChapter(titles, p.title) : null),
    [plan, titles, p.title],
  );
  const key = auditKey(planText, p, []);
  const stale = outcome !== null && outcome.key !== key;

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
      setPlan(null);
      return;
    }
    const text = await file.text();
    const parsed = parsePlan(text);
    setFileName(file.name);
    setPlanText(text);
    setPlan(parsed);
    if (!parsed) setPlanError(t(labels.planAuditBadPlan));
  }

  async function run() {
    if (!planText || !plan) {
      setPlanError(t(labels.planAuditNoFile));
      return;
    }
    if (!match || match.status !== "matched") return;
    const input: PlanAuditInput = {
      plan: planText,
      manuscript: auditManuscriptText([{ title: p.title, text: p.text }]),
      chapter: match.chapter,
    };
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
        message:
          error instanceof Error && error.message
            ? error.message
            : t(labels.planAuditFailed),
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
          {fileName && (
            <p className="tag" dir="auto">
              {fileName}
            </p>
          )}
          {planError && <p role="alert">{planError}</p>}
          {plan && match?.status === "not-found" && (
            <p role="alert">{t(labels.planAuditNoChapter)}</p>
          )}
          {plan && match?.status === "ambiguous" && (
            <p role="alert">{t(labels.planAuditAmbiguousChapter)}</p>
          )}
          {plan && (
            <PlanLocalComparison
              plan={plan}
              pieces={pieces}
              loading={volume.loading}
              fetching={volume.fetching}
              error={volume.error ? volume.error.message : null}
              mismatch={orderReady && !pieces}
              onRefresh={() => void volume.refresh()}
            />
          )}
          <div className="pfPlanSemantic">
            <span className="tag">{t(labels.planAuditSemanticTag)}</span>
            <h3>{t(labels.planAuditSemanticTitle)}</h3>
            <p className="edInfo">{t(labels.planAuditIntro)}</p>
            <div className="row">
              <button
                className="primary"
                disabled={
                  busy ||
                  !planText ||
                  !plan ||
                  !match ||
                  match.status !== "matched"
                }
                onClick={() => void run()}
              >
                {t(labels.planAuditAction)}
              </button>
              {busy && (
                <button onClick={cancel}>{t(labels.planAuditCancel)}</button>
              )}
              {!busy &&
                last &&
                (outcome?.kind === "error" ||
                  outcome?.kind === "cancelled") && (
                  <button onClick={() => void run()}>
                    {t(labels.planAuditRetry)}
                  </button>
                )}
            </div>
            {volume.loading && (
              <p role="status">{t(labels.planAuditChecking)}</p>
            )}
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
            <details className="pfPlanHelp">
              <summary>{t(labels.planAuditHelp)}</summary>
              <p className="edInfo">{t(labels.planAuditLimitations)}</p>
            </details>
          </div>
        </div>
      )}
    </section>
  );
}

function chapterLocalLine(line: number, headingLine: number) {
  const local = line - headingLine + 1;
  return local > 0 ? local : line;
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
  const uncertain = response.chapters.flatMap((chapter) =>
    (chapter.skipped ?? []).flatMap((skip, index) =>
      skip.evidence
        ? [{ chapter, evidence: skip.evidence, key: `${chapter.chapter}:${index}` }]
        : [],
    ),
  );
  const skippedWithoutEvidence = skipped - uncertain.length;
  const partial = status === "partial";
  return (
    <div className="pfPlanResults">
      {response.planTitle && (
        <p className="tag" dir="auto">
          {response.planTitle}
        </p>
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
      {!findings.length && skipped > 0 && (
        <p className="edInfo">{t(labels.planAuditNoFindingsWithSkips)}</p>
      )}
      {findings.map((finding, index) => (
        <article
          key={[finding.chapter, finding.line, finding.planField, index].join(
            ":",
          )}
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
                line:
                  finding.chapterLine > 0 ? finding.chapterLine : finding.line,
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
      {skippedWithoutEvidence > 0 && (
        <p className="edInfo">
          {t(labels.planAuditSkipped, { count: skippedWithoutEvidence })}
        </p>
      )}
      {uncertain.length > 0 && (
        <details className="pfPlanUncertain">
          <summary>
            {t(labels.planAuditUncertain, { count: uncertain.length })}
          </summary>
          <p className="edInfo">{t(labels.planAuditUncertainIntro)}</p>
          {uncertain.map(({ chapter, evidence, key }) => (
            <article key={key} className="pfPlanUncertainItem">
              <div className="pfEvidence">
                <span className="tag">{t(labels.planAuditActual)}</span>
                <p className="edInfo">
                  {t(labels.planAuditLocation, {
                    title: chapter.title,
                    line: chapterLocalLine(evidence.line, chapter.headingLine),
                  })}
                </p>
                <blockquote className="pfPlanExcerpt" dir="auto">
                  {evidence.actualQuote}
                </blockquote>
                <span className="tag">{t(labels.planAuditPlan)}</span>
                <p className="edInfo">
                  {evidence.planLine
                    ? t(labels.planAuditPlanLocation, {
                        field: evidence.planField,
                        line: evidence.planLine,
                      })
                    : t(labels.planAuditPlanField, {
                        field: evidence.planField,
                      })}
                </p>
                <blockquote className="pfPlanExcerpt" dir="auto">
                  {evidence.planQuote}
                </blockquote>
              </div>
            </article>
          ))}
        </details>
      )}
      {response.notice && (
        <p className="edInfo" dir="auto">
          {response.notice}
        </p>
      )}
      {response.localOnly && !response.uploaded && !response.stored && (
        <p className="edInfo">{t(labels.planAuditReadOnly)}</p>
      )}
    </div>
  );
}
