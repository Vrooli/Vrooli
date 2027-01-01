import { useMemo } from "react";
import type { TFunction } from "i18next";
import { useTranslation } from "../../i18n";
import { formatNumber } from "../../i18n/format";
import { strings } from "../../consts/strings";
import type { ParsedPlan } from "./planAudit";
import {
  comparePlanToManuscript,
  type ComparisonPiece,
  type PlanComparisonFinding,
  type PlanOccurrence,
} from "./planComparison";

const labels = strings.studioEditor;

const kindLabels = {
  missingChapter: labels.planLocalKindMissing,
  extraChapter: labels.planLocalKindExtra,
  ambiguousHeading: labels.planLocalKindAmbiguousHeading,
  ambiguousChapter: labels.planLocalKindAmbiguousChapter,
  reorderedChapters: labels.planLocalKindReordered,
  wordCount: labels.planLocalKindWordCount,
  missingAnchor: labels.planLocalKindMissingAnchor,
  repeatedPassage: labels.planLocalKindRepeated,
  recurringOpening: labels.planLocalKindOpening,
} as const;

function planChapterLabel(
  t: TFunction,
  chapter: number | undefined,
  title: string | undefined,
) {
  if (!chapter) return title ?? "";
  return t(labels.planAuditChapter, {
    chapter: formatNumber(chapter),
    title: title ?? "",
  });
}

function occurrenceLabel(t: TFunction, occurrence: PlanOccurrence) {
  if (!occurrence.chapter) {
    return t(labels.planLocalManuscriptChapter, {
      order: formatNumber(occurrence.pieceOrder),
      title: occurrence.pieceTitle,
    });
  }
  const planLabel = planChapterLabel(
    t,
    occurrence.chapter,
    occurrence.chapterTitle,
  );
  if (occurrence.chapterTitle === occurrence.pieceTitle) return planLabel;
  return `${planLabel} · ${t(labels.planLocalHeading, {
    title: occurrence.pieceTitle,
  })}`;
}

function summaryFor(t: TFunction, finding: PlanComparisonFinding) {
  switch (finding.kind) {
    case "missingChapter":
      return t(labels.planLocalMissing, {
        chapter: formatNumber(finding.chapter ?? 0),
        title: finding.chapterTitle ?? "",
      });
    case "extraChapter":
      return t(labels.planLocalExtra, {
        order: formatNumber(finding.pieceOrder ?? 0),
        title: finding.pieceTitle ?? "",
      });
    case "ambiguousHeading":
      return t(labels.planLocalAmbiguousHeading, {
        title: finding.pieceTitle ?? "",
      });
    case "ambiguousChapter":
      return t(labels.planLocalAmbiguousChapter, {
        chapter: formatNumber(finding.chapter ?? 0),
        title: finding.chapterTitle ?? "",
      });
    case "reorderedChapters":
      return t(labels.planLocalReordered);
    case "wordCount":
      return finding.minWords && (finding.words ?? 0) < finding.minWords
        ? t(labels.planLocalWordBelow, {
            chapter: formatNumber(finding.chapter ?? 0),
            words: formatNumber(finding.words ?? 0),
            minWords: formatNumber(finding.minWords),
          })
        : t(labels.planLocalWordAbove, {
            chapter: formatNumber(finding.chapter ?? 0),
            words: formatNumber(finding.words ?? 0),
            maxWords: formatNumber(finding.maxWords ?? 0),
          });
    case "missingAnchor":
      return t(labels.planLocalAnchorMissing, {
        chapter: formatNumber(finding.chapter ?? 0),
        anchor: finding.anchor ?? "",
      });
    case "repeatedPassage":
      return t(labels.planLocalRepeatedSummary, {
        count: finding.occurrences?.length ?? 0,
      });
    case "recurringOpening":
      return t(labels.planLocalOpeningSummary, {
        count: finding.occurrences?.length ?? 0,
      });
  }
}

function wordDetail(t: TFunction, finding: PlanComparisonFinding) {
  const words = formatNumber(finding.words ?? 0);
  if (finding.minWords && finding.maxWords) {
    return t(labels.planLocalWordRange, {
      words,
      min: formatNumber(finding.minWords),
      max: formatNumber(finding.maxWords),
    });
  }
  if (finding.minWords)
    return t(labels.planLocalWordMin, {
      words,
      min: formatNumber(finding.minWords),
    });
  return t(labels.planLocalWordMax, {
    words,
    max: formatNumber(finding.maxWords ?? 0),
  });
}

function Excerpt({ text, label }: { text?: string; label: string }) {
  if (!text) return null;
  return (
    <div className="pfPlanExcerptBlock">
      <span className="tag">{label}</span>
      <blockquote className="pfPlanExcerpt" dir="auto">
        {text}
      </blockquote>
    </div>
  );
}

function FindingBody({
  t,
  finding,
}: {
  t: TFunction;
  finding: PlanComparisonFinding;
}) {
  switch (finding.kind) {
    case "missingChapter":
      return <p className="edInfo">{t(labels.planLocalMissingDetail)}</p>;
    case "extraChapter":
      return (
        <>
          <p className="edInfo">{t(labels.planLocalExtraDetail)}</p>
          <Excerpt text={finding.excerpt} label={t(labels.planLocalActualExcerpt)} />
        </>
      );
    case "ambiguousHeading":
      return (
        <>
          <p className="edInfo">{t(labels.planLocalMatchedPlan)}</p>
          <ul className="pfPlanOccurrences">
            {(finding.occurrences ?? []).map((occurrence) => (
              <li key={`${occurrence.chapter}:${occurrence.pieceOrder}`}>
                <b dir="auto">
                  {planChapterLabel(
                    t,
                    occurrence.chapter,
                    occurrence.chapterTitle,
                  )}
                </b>
              </li>
            ))}
          </ul>
          <Excerpt text={finding.excerpt} label={t(labels.planLocalActualExcerpt)} />
        </>
      );
    case "ambiguousChapter":
      return (
        <>
          <p className="edInfo">{t(labels.planLocalAmbiguousChapterDetail)}</p>
          <OccurrenceList
            t={t}
            occurrences={finding.occurrences ?? []}
            withExcerpt
          />
        </>
      );
    case "reorderedChapters":
      return (
        <div className="pfPlanOrderGrid">
          <div>
            <span className="tag">{t(labels.planLocalPlannedOrder)}</span>
            <ol>
              {(finding.expected ?? []).map((item) => (
                <li key={item.chapter} dir="auto">
                  {planChapterLabel(t, item.chapter, item.title)}
                </li>
              ))}
            </ol>
          </div>
          <div>
            <span className="tag">{t(labels.planLocalManuscriptOrder)}</span>
            <ol>
              {(finding.actual ?? []).map((occurrence) => (
                <li key={occurrence.pieceOrder}>
                  <b dir="auto">{occurrenceLabel(t, occurrence)}</b>
                  <blockquote className="pfPlanExcerpt" dir="auto">
                    {occurrence.excerpt}
                  </blockquote>
                </li>
              ))}
            </ol>
          </div>
        </div>
      );
    case "wordCount":
      return (
        <>
          <p className="edInfo">{wordDetail(t, finding)}</p>
          <Excerpt text={finding.excerpt} label={t(labels.planLocalActualExcerpt)} />
        </>
      );
    case "missingAnchor":
      return (
        <>
          <p className="edInfo">{t(labels.planLocalAnchorNote)}</p>
          <Excerpt text={finding.excerpt} label={t(labels.planLocalActualExcerpt)} />
        </>
      );
    case "repeatedPassage":
      return (
        <>
          <p className="edInfo">
            {t(labels.planLocalRepeatedDetail, {
              count: finding.occurrences?.length ?? 0,
            })}
          </p>
          <OccurrenceList
            t={t}
            occurrences={finding.occurrences ?? []}
            withExcerpt
          />
        </>
      );
    case "recurringOpening":
      return (
        <>
          <p className="edInfo">
            {t(labels.planLocalOpeningDetail, {
              count: finding.occurrences?.length ?? 0,
              phrase: finding.phrase ?? "",
            })}
          </p>
          <OccurrenceList
            t={t}
            occurrences={finding.occurrences ?? []}
            withExcerpt
          />
        </>
      );
  }
}

function OccurrenceList({
  t,
  occurrences,
  withExcerpt,
}: {
  t: TFunction;
  occurrences: PlanOccurrence[];
  withExcerpt?: boolean;
}) {
  return (
    <ul className="pfPlanOccurrences">
      {occurrences.map((occurrence) => (
        <li key={`${occurrence.chapter ?? "x"}:${occurrence.pieceOrder}`}>
          <b dir="auto">{occurrenceLabel(t, occurrence)}</b>
          {withExcerpt && (
            <blockquote className="pfPlanExcerpt" dir="auto">
              {occurrence.excerpt}
            </blockquote>
          )}
        </li>
      ))}
    </ul>
  );
}

export function PlanLocalComparison({
  plan,
  pieces,
  loading,
  fetching,
  error,
  mismatch,
  onRefresh,
}: {
  plan: ParsedPlan;
  pieces: readonly ComparisonPiece[] | null;
  loading: boolean;
  fetching: boolean;
  error: string | null;
  mismatch: boolean;
  onRefresh: () => void;
}) {
  const { t } = useTranslation();
  const ready = !!pieces && !loading && !fetching && !error && !mismatch;
  const comparison = useMemo(
    () => (pieces && ready ? comparePlanToManuscript(plan, pieces) : null),
    [ready, plan, pieces],
  );
  const busy = loading || fetching;
  return (
    <section className="pfPlanLocal" aria-label={t(labels.planLocalTitle)}>
      <div className="pfPlanLocalHead">
        <div>
          <span className="tag">{t(labels.planLocalTag)}</span>
          <strong>{t(labels.planLocalTitle)}</strong>
        </div>
        <button
          className="outline pfPlanRefresh"
          disabled={busy}
          onClick={onRefresh}
        >
          {t(labels.planLocalRefresh)}
        </button>
      </div>
      <p className="edInfo">{t(labels.planLocalAdvisory)}</p>
      {error ? (
        <div className="pfPlanLocalError" role="alert">
          <p>
            {t(labels.planLocalLoadFailed)} {error}
          </p>
        </div>
      ) : loading ? (
        <p role="status">{t(labels.planLocalLoading)}</p>
      ) : fetching ? (
        <p role="status">{t(labels.planLocalRefreshing)}</p>
      ) : mismatch || !pieces ? (
        <div className="pfPlanLocalError" role="alert">
          <p>{t(labels.planLocalMismatch)}</p>
        </div>
      ) : comparison ? (
        <>
          <div className="pfPlanLocalSummary">
            <span>
              {t(labels.planLocalCounts, {
                planned: formatNumber(comparison.plannedChapters),
                found: formatNumber(comparison.manuscriptChapters),
              })}
            </span>
            {comparison.findings.length > 0 && (
              <span className="tag">
                {t(labels.planLocalIssues, {
                  count: comparison.findings.length,
                })}
              </span>
            )}
          </div>
          {comparison.findings.length === 0 ? (
            <p className="pfPlanLocalClean" role="status">
              {t(labels.planLocalNoIssues)}
            </p>
          ) : (
            <div className="pfPlanFindings">
              {comparison.findings.map((finding) => (
                <details key={finding.id} className="pfPlanFinding">
                  <summary>
                    <span className="tag pfPlanKind">
                      {t(kindLabels[finding.kind])}
                    </span>
                    <span className="pfPlanSummaryText" dir="auto">
                      {summaryFor(t, finding)}
                    </span>
                  </summary>
                  <div className="pfPlanFindingBody">
                    <FindingBody t={t} finding={finding} />
                  </div>
                </details>
              ))}
            </div>
          )}
        </>
      ) : (
        <div className="pfPlanLocalError" role="alert">
          <p>{t(labels.planLocalMismatch)}</p>
        </div>
      )}
      {comparison && (
        <details className="pfPlanHelp">
          <summary>{t(labels.planLocalHelp)}</summary>
          <p className="edInfo">{t(labels.planLocalMatchingNote)}</p>
          <p className="edInfo pfPlanLocalLimits">
            {t(labels.planLocalLimits)}
          </p>
        </details>
      )}
    </section>
  );
}
