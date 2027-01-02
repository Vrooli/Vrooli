import type { Ask } from "@vrooli/proto-types/notification-hub/v1/conversations/conversations_pb";

import { Time } from "../../components/Time";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { formatExact } from "../../lib/ago";
import { DecisionText } from "./DecisionText";
import type { TextLinks } from "./decisionLinks";
import { FIELD_LABEL, revisionChanges } from "./revisions";

const PRESENTATION_LABEL = new Map([
  ["decision_kind", strings.packet.revisions.presentation.kind],
  ["decision_family", strings.packet.revisions.presentation.family],
  ["explainer", strings.packet.revisions.presentation.explainer],
  ["questions", strings.packet.revisions.presentation.questions],
]);

/**
 * "Updated N times": for each update, what the decision said before and what
 * replaced it, so the operator can tell a refreshed decision from a new one and
 * see exactly what the agent changed after a question.
 */
export function Revisions({ ask, links, open, onToggle }: { ask: Ask; links: TextLinks; open: boolean; onToggle: (open: boolean) => void }) {
  const { t } = useTranslation();
  if (!ask.revisionCount) return null;
  return (
    <details id="packet-revisions" className="rounded-panel border border-app-border bg-app-surface px-3 open:pb-3" open={open} onToggle={(event) => onToggle(event.currentTarget.open)}>
      <summary className="min-h-11 cursor-pointer py-2.5 font-medium">{t(strings.packet.revisions.title, { count: ask.revisionCount })}</summary>
      <ol className="mt-2 flex flex-col gap-4">
        {ask.revisions.map((revision) => {
          const changes = revisionChanges(ask, revision);
          const presentation = revision.presentationChanges.flatMap((field) => {
            const label = PRESENTATION_LABEL.get(field);
            return label ? [label] : [];
          });
          return (
            <li key={revision.revision} data-revision={revision.revision} className="flex flex-col gap-2 border-t border-app-border pt-3 first:border-t-0 first:pt-0">
              <p className="text-xs text-app-muted-foreground">
                {t(strings.packet.revisions.replaced)} <Time value={revision.revisedAt} />
              </p>
              {presentation.length > 0 && (
                <ul className="list-disc ps-5 text-sm text-app-muted-foreground">
                  {presentation.map((label) => <li key={label}>{t(label)}</li>)}
                </ul>
              )}
              {changes.length === 0 && presentation.length === 0 ? (
                <DecisionText value={revision.question} links={links} className="text-app-muted-foreground" />
              ) : (
                changes.map((change) => (
                  <div key={change.field} className="flex flex-col gap-1 text-sm">
                    <p className="text-xs font-semibold uppercase tracking-wide text-app-muted-foreground">{t(FIELD_LABEL[change.field])}</p>
                    <div className="rounded-control border-s-4 border-app-border bg-app-surface-muted px-3 py-2">
                      <span className={change.field === "deadline" ? "text-xs font-medium text-app-muted-foreground" : "sr-only"}>{t(strings.packet.revisions.before)}: </span>
                      {change.field === "deadline"
                        ? <RevisionDeadline value={change.before} empty={t(strings.packet.revisions.empty)} />
                        : <DecisionText value={change.before || t(strings.packet.revisions.empty)} links={links} className="text-app-muted-foreground line-through decoration-app-muted-foreground/50" />}
                    </div>
                    <div className="rounded-control border-s-4 border-app-primary bg-app-primary/10 px-3 py-2">
                      <span className={change.field === "deadline" ? "text-xs font-medium text-app-muted-foreground" : "sr-only"}>{t(strings.packet.revisions.now)}: </span>
                      {change.field === "deadline"
                        ? <RevisionDeadline value={change.after} empty={t(strings.packet.revisions.empty)} />
                        : <DecisionText value={change.after || t(strings.packet.revisions.empty)} links={links} />}
                    </div>
                  </div>
                ))
              )}
            </li>
          );
        })}
      </ol>
    </details>
  );
}

function RevisionDeadline({ value, empty }: { value: string; empty: string }) {
  const formatted = formatExact(value);
  return formatted ? <time dateTime={value}>{formatted}</time> : <span>{value || empty}</span>;
}
