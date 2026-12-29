import { useTranslation } from "../../i18n";
import { strings } from "../../consts/strings";
import type { ResumeParse, ResumeMatch } from "./client";
export function ResumeReport({
  resumeParse,
  resumeMatch,
}: {
  resumeParse: ResumeParse | null;
  resumeMatch: ResumeMatch | null;
}) {
  const { t } = useTranslation();
  return (
    <>
      {resumeParse && (
        <div className="text-sm">
          <h3 className="font-medium">
            {t(strings.workspace.parsedResumeSignals)}
          </h3>
          <p>
            {resumeParse.name || t(strings.workspace.nameNotFound)}
            {resumeParse.phone ? ` · ${resumeParse.phone}` : ""}
            {resumeParse.email ? ` · ${resumeParse.email}` : ""}
          </p>
          <p>
            {t(strings.workspace.sections)}{" "}
            {resumeParse.sections.join(", ") ||
              t(strings.workspace.noneDetected)}{" "}
            {t(strings.workspace.skills)}{" "}
            {resumeParse.skills.join(", ") || t(strings.workspace.noneDetected)}
          </p>
          {!!resumeParse.dates?.length && (
            <p>
              {t(strings.workspace.dateRanges)} ·{" "}
              {resumeParse.dates.join(" · ")}
            </p>
          )}
          {resumeParse.warnings?.map((item) => (
            <p key={item} className="my-2 rounded border border-amber-300 p-2">
              {item}
            </p>
          ))}
          {resumeParse.limitations.map((item) => (
            <p key={item} className="text-muted-foreground">
              {item}
            </p>
          ))}
        </div>
      )}
      {resumeMatch && (
        <div className="text-sm">
          <h3 className="font-medium">
            {t(strings.workspace.recognizedJobSkillsMentioned)}{" "}
            {resumeMatch.matched.length + resumeMatch.missing.length > 0
              ? `${resumeMatch.score}%`
              : t(strings.workspace.scoreUnknown)}
          </h3>
          {!resumeMatch.matched.length && !resumeMatch.missing.length && (
            <p>{t(strings.workspace.noRecognizedJobSkills)}</p>
          )}
          <p>
            {t(strings.workspace.matched)}{" "}
            {resumeMatch.matched.join(", ") || t(strings.workspace.noMatches)}{" "}
            {t(strings.workspace.missing)}{" "}
            {resumeMatch.missing.join(", ") || t(strings.workspace.noMatches)}
          </p>
          {!!resumeMatch.evidence?.length && (
            <details className="my-3">
              <summary>{t(strings.workspace.matchLines)}</summary>
              {resumeMatch.evidence.map((item) => (
                <div className="my-2 border-l-2 pl-3" key={item.line}>
                  <strong>
                    {item.line} · {item.terms.join(", ")}
                  </strong>
                  <p>{item.text}</p>
                </div>
              ))}
            </details>
          )}
          {resumeMatch.limitations
            .filter(
              (item) =>
                item !==
                "No recognized skills were found in the job description; the zero score does not indicate a lack of fit.",
            )
            .map((item) => (
              <p key={item} className="text-muted-foreground">
                {item}
              </p>
            ))}
        </div>
      )}
    </>
  );
}
