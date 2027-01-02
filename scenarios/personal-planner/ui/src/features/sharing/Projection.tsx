import type { ViewerProjection } from "@vrooli/proto-types/personal-planner/v1/sharing/sharing_pb";

import { useTranslation } from "../../i18n";
import { copy, localTimestamp } from "./shareLabels";
import "./sharing.css";

export function Projection({ projection }: { projection: ViewerProjection }) {
  const { t } = useTranslation();
  const states: Record<string, string> = {
    proposed: t(copy.proposed), active: t(copy.active), fulfilled: t(copy.fulfilled), cancelled: t(copy.cancelled),
  };
  return <div className="sharing-projection">
    {projection.commitments.map((record, index) => <article key={index} className="sharing-commitment">
      <h3>{record.result ?? t(copy.commitment)}</h3>
      <dl>
        {record.promisedBoundary && <><dt>{t(copy.promisedBoundary)}</dt><dd>{record.promisedBoundary.value} · {record.promisedBoundary.timezone}</dd></>}
        {record.status !== undefined && <><dt>{t(copy.status)}</dt><dd>{states[record.status] ?? record.status}</dd></>}
        {record.forecastDate !== undefined && <><dt>{t(copy.forecast)}</dt><dd>{record.forecastDate || t(copy.forecastUnavailable)}</dd></>}
        {record.updatedAtUnixSeconds !== undefined && <><dt>{t(copy.updatedAt)}</dt><dd>{localTimestamp(record.updatedAtUnixSeconds)}</dd></>}
        {record.completionCriteria !== undefined && <><dt>{t(copy.criteria)}</dt><dd>{record.completionCriteria}</dd></>}
        {record.reason !== undefined && <><dt>{t(copy.reason)}</dt><dd>{record.reason}</dd></>}
        {record.note !== undefined && <><dt>{t(copy.note)}</dt><dd>{record.note}</dd></>}
        {record.history && <><dt>{t(copy.history)}</dt><dd>
          {record.history.revisions.length ? <ul>{record.history.revisions.map((revision, revisionIndex) => (
            <li key={revisionIndex}>{revision.promisedBoundary?.value} · {localTimestamp(revision.recordedAtUnixSeconds)}</li>
          ))}</ul> : t(copy.noHistory)}
        </dd></>}
      </dl>
    </article>)}
  </div>;
}
