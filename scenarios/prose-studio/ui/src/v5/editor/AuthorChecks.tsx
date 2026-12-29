import { useQuery } from "@tanstack/react-query";
import {
  studioApi,
  type CandidateAuthorChecks,
} from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

const kindKeys = {
  "script-timing": strings.studioEditor.authorCheckScriptTiming,
  length: strings.studioEditor.authorCheckLength,
  literal: strings.studioEditor.authorCheckLiteral,
  structure: strings.studioEditor.authorCheckStructure,
  "script-format": strings.studioEditor.authorCheckScriptFormat,
  "script-structure": strings.studioEditor.authorCheckScriptStructure,
} as const;

function kindKey(kind: string) {
  return kind in kindKeys
    ? kindKeys[kind as keyof typeof kindKeys]
    : strings.studioEditor.authorCheckOther;
}

// Author checks belong to the exact text that was inspected. Never attach old
// checks to an edited or different text, and never present an empty list as
// approval.
export function AuthorChecks({
  text,
  checks,
  runId,
}: {
  text: string;
  checks?: CandidateAuthorChecks[];
  runId?: string;
}) {
  const { t } = useTranslation();
  const run = useQuery({
    queryKey: ["studio", "run", runId],
    queryFn: () => studioApi.run(runId ?? ""),
    enabled: !checks && !!runId,
  });
  if (!checks && run.error) return <p role="alert">{run.error.message}</p>;
  const entries = checks ?? run.data?.authorChecks;
  if (!entries?.length) return null;
  const matched = entries.find((entry) => entry.text === text);
  if (!matched) {
    return (
      <section
        className="edSource pfAuthorChecks"
        aria-label={t(strings.studioEditor.authorChecks)}
      >
        <strong>{t(strings.studioEditor.authorChecks)}</strong>
        <p role="status" className="quiet">
          {t(strings.studioEditor.authorChecksStale)}
        </p>
      </section>
    );
  }
  if (!matched.checks.length) return null;
  return (
    <section
      className="edSource pfAuthorChecks"
      aria-label={t(strings.studioEditor.authorChecks)}
    >
      <strong>{t(strings.studioEditor.authorChecks)}</strong>
      <p className="quiet">{t(strings.studioEditor.authorChecksAdvisory)}</p>
      <ul>
        {matched.checks.map((check, index) => (
          <li key={`${check.kind}-${index}`}>
            <span className="tag">{t(kindKey(check.kind))}</span>
            <p>{check.message}</p>
            {check.advice && <p className="quiet">{check.advice}</p>}
          </li>
        ))}
      </ul>
    </section>
  );
}
