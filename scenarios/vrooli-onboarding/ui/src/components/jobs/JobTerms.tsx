import { t } from "../../i18n";
import { sentence } from "../../lib/words";
import type { jobTerms } from "../../lib/jobs";
import { Note } from "../pieces/words";

export function JobTerms({ terms, repeat }: { terms: ReturnType<typeof jobTerms>; repeat?: boolean }) {
  const { blockers, chooseAgent, cost, metered, report } = terms;
  if (blockers.length) return <>{blockers.map((reason) => <Note key={reason} tone="bad" icon="mind">{sentence(reason)}</Note>)}</>;
  if (repeat && !cost && !report && !chooseAgent) return null;
  return (
    <div aria-live="polite">
      {chooseAgent ? <Note icon="mind">{t("job.pickAgent")}</Note>
        : <Note icon={metered && !report ? "mind" : "tick"}>
          {report ? t("job.reportOnly") : repeat ? null : t("job.onACopy")}
          {cost ? <> {repeat ? <b className="cost">{t("job.eachTime")}</b> : null}{sentence(cost)}</> : null}
        </Note>}
    </div>
  );
}
