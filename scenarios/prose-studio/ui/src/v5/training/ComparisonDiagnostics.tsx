import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import {
  type DiagnosticIssueCode,
  normalizeComparisonDiagnostics,
} from "./comparisonDiagnostics";

const issueCopy = {
  facts: {
    label: strings.studioTraining.comparisonChecks.factsLabel,
    detail: strings.studioTraining.comparisonChecks.factsDetail,
    step: strings.studioTraining.comparisonChecks.factsStep,
  },
  consent: {
    label: strings.studioTraining.comparisonChecks.consentLabel,
    detail: strings.studioTraining.comparisonChecks.consentDetail,
    step: strings.studioTraining.comparisonChecks.consentStep,
  },
  vocabulary: {
    label: strings.studioTraining.comparisonChecks.vocabularyLabel,
    detail: strings.studioTraining.comparisonChecks.vocabularyDetail,
    step: strings.studioTraining.comparisonChecks.vocabularyStep,
  },
  format: {
    label: strings.studioTraining.comparisonChecks.formatLabel,
    detail: strings.studioTraining.comparisonChecks.formatDetail,
    step: strings.studioTraining.comparisonChecks.formatStep,
  },
  other: {
    label: strings.studioTraining.comparisonChecks.otherLabel,
    detail: strings.studioTraining.comparisonChecks.otherDetail,
    step: strings.studioTraining.comparisonChecks.otherStep,
  },
} satisfies Record<
  DiagnosticIssueCode,
  { label: string; detail: string; step: string }
>;

export function ComparisonDiagnosticsPanel({ value }: { value: unknown }) {
  const { t } = useTranslation();
  const copy = strings.studioTraining.comparisonChecks;
  const heading = t(copy.heading);
  const diagnostics = normalizeComparisonDiagnostics(value);
  if (!diagnostics) {
    return (
      <section className="tr-diagnostics" aria-label={heading}>
        <h3>{heading}</h3>
        <p className="quiet">{t(copy.unavailable)}</p>
      </section>
    );
  }
  const interpretation =
    diagnostics.bothPassed === diagnostics.evaluated
      ? copy.allPassed
      : diagnostics.neitherPassed === diagnostics.evaluated
        ? null
        : copy.mixed;
  const topIssue = diagnostics.issues[0];
  return (
    <section className="tr-diagnostics" aria-label={heading}>
      <h3>{heading}</h3>
      <p className="tr-summary">
        {t(copy.summary, {
          evaluated: diagnostics.evaluated,
          bothPassed: diagnostics.bothPassed,
          neitherPassed: diagnostics.neitherPassed,
          split: diagnostics.split,
        })}
      </p>
      {interpretation && (
        <p className="quiet tr-note">{t(interpretation)}</p>
      )}
      <p className="quiet tr-note">{t(copy.blindNote)}</p>
      {topIssue ? (
        <>
          <p className="tr-topflag">
            <strong>{t(copy.topFlag)}</strong>{" "}
            {t(issueCopy[topIssue.code].label)}{" "}
            <span className="tag">
              {t(copy.issueCount, {
                count: topIssue.count,
                evaluated: diagnostics.evaluated,
              })}
            </span>
          </p>
          <p className="quiet tr-note">{t(copy.flagsNote)}</p>
          <details className="tr-details">
            <summary>
              {t(copy.allFlags, { count: diagnostics.issues.length })}
            </summary>
            <ol className="tr-checklist">
              {diagnostics.issues.map((issue) => (
                <li className="tr-checkitem" key={issue.code}>
                  <div className="tr-checkhead">
                    <strong>{t(issueCopy[issue.code].label)}</strong>
                    <span className="tag">
                      {t(copy.issueCount, {
                        count: issue.count,
                        evaluated: diagnostics.evaluated,
                      })}
                    </span>
                  </div>
                  <p className="tr-detail">{t(issueCopy[issue.code].detail)}</p>
                  <p>
                    <strong>{t(copy.nextStep)}</strong>{" "}
                    {t(issueCopy[issue.code].step)}
                  </p>
                </li>
              ))}
            </ol>
          </details>
        </>
      ) : (
        <p className="quiet">{t(copy.noIssues)}</p>
      )}
    </section>
  );
}
