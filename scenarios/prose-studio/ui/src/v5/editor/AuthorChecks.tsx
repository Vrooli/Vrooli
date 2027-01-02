import { useQuery } from "@tanstack/react-query";
import {
  studioApi,
  type AuthorCheck,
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

function checkKey(check: AuthorCheck) {
  return JSON.stringify([
    check.kind,
    check.message,
    check.advice ?? "",
    check.literal ?? "",
    check.actual ?? null,
    check.min ?? null,
    check.max ?? null,
  ]);
}

function mergedChecks(entries: CandidateAuthorChecks[]) {
  const seen = new Set<string>();
  const out: AuthorCheck[] = [];
  for (const entry of entries) {
    for (const check of entry.checks) {
      const key = checkKey(check);
      if (seen.has(key)) continue;
      seen.add(key);
      out.push(check);
    }
  }
  return out;
}

// Author checks belong to the exact text that was inspected. Never attach old
// checks to an edited or different text, and never present an empty list as
// approval.
export function AuthorChecks({
  text,
  checks,
  savedChecks,
  savedText,
  runId,
}: {
  text: string;
  checks?: CandidateAuthorChecks[];
  savedChecks?: CandidateAuthorChecks[];
  savedText?: string;
  runId?: string;
}) {
  const { t } = useTranslation();
  const run = useQuery({
    queryKey: ["studio", "run", runId],
    queryFn: () => studioApi.run(runId ?? ""),
    enabled: !checks && !!runId,
  });
  const entries =
    checks ?? [...(savedChecks ?? []), ...(run.data?.authorChecks ?? [])];
  const matching = entries.filter((entry) => entry.text === text);
  if (matching.length) {
    const unique = mergedChecks(matching);
    if (!unique.length) return null;
    return (
      <section
        className="edSource pfAuthorChecks"
        aria-label={t(strings.studioEditor.authorChecks)}
      >
        <strong>{t(strings.studioEditor.authorChecks)}</strong>
        <p className="quiet">{t(strings.studioEditor.authorChecksAdvisory)}</p>
        <ul>
          {unique.map((check, index) => (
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
  const relevant =
    savedText === undefined
      ? entries
      : entries.filter((entry) => entry.text === savedText);
  if (!relevant.length) {
    if (!checks && run.error && !savedChecks?.length)
      return <p role="alert">{run.error.message}</p>;
    return null;
  }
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
