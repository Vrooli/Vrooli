import { useQuery } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ExperienceSurface, type ExperienceSurfaceState } from "@vrooli/react-component-library/ExperienceSurface/1";
import { refreshPortfolioSchedule } from "../../api/portfolioRead";
import type { PortfolioScheduleRejection } from "../../api/portfolioRead";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { PortfolioOwnerWork } from "./PortfolioOwnerWork";

const knownEventKinds = new Set(["publication", "seo", "review", "commerce", "jobs", "production"]);
const rejectionFields = new Set<PortfolioScheduleRejection["field"]>(["draft", "channel-or-timezone", "line-or-milestone", "id", "event"]);
const rejectionReasons = new Set<PortfolioScheduleRejection["reason"]>([
  "invalid-draft-path", "missing-draft", "invalid-channel-or-timezone", "invalid-plan-reference", "invalid-event-id", "invalid-event",
]);
const stableRejectionID = /^[a-z0-9-]+$/;

function isDisplayableRejection(value: unknown): value is PortfolioScheduleRejection {
  if (typeof value !== "object" || value === null || Array.isArray(value)) return false;
  const rejection = value as Partial<PortfolioScheduleRejection>;
  return rejection.sourceId === "portfolio.operator-schedule" && rejection.status === "rejected" &&
    typeof rejection.field === "string" && rejectionFields.has(rejection.field as PortfolioScheduleRejection["field"]) &&
    typeof rejection.reason === "string" && rejectionReasons.has(rejection.reason as PortfolioScheduleRejection["reason"]) &&
    (rejection.id === null || (typeof rejection.id === "string" && stableRejectionID.test(rejection.id)));
}

export function PortfolioSchedule() {
  const { t, i18n } = useTranslation();
  const copy = strings.portfolioSchedule;
  const query = useQuery({
    queryKey: ["portfolio-schedule"],
    queryFn: refreshPortfolioSchedule,
    retry: false,
    refetchInterval: 60_000,
  });
  const queryUnavailable = query.isError || query.isRefetchError;
  const view = query.data;
  const feed = view?.lastGood ?? view?.current;
  const currentRejections: unknown = view?.current?.rejections ?? feed?.rejections;
  const rejections = Array.isArray(currentRejections) ? currentRejections.filter(isDisplayableRejection) : [];
  const ownerWork = view?.current?.ownerWork ?? feed?.ownerWork;
  const sourceObservation = view?.observation;
  // React Query retains the last successful data after a background refetch
  // fails. Do not present that cached observation as fresh/current while the
  // query is known to be unavailable.
  const observation = queryUnavailable && sourceObservation?.state === "fresh"
    ? { ...sourceObservation, state: "unavailable" as const, freshness: "stale" as const, availability: "unavailable" as const }
    : sourceObservation;
  const stateCopy = observation ? copy.states[observation.state] : undefined;
  const showingPartialWithoutComplete = !view?.lastGood && feed?.version === 2 && feed.completeness === "partial";
  const savedFreshness = queryUnavailable
    ? "stale"
    : view?.lastGood
      ? view.lastGoodFreshness ?? "unknown"
      : observation?.freshness ?? "unknown";
  const emptyCopy = observation?.state === "partial"
    ? copy.emptyPartial
    : queryUnavailable || observation?.state === "stale" || observation?.state === "unavailable" || observation?.state === "incompatible" || observation?.state === "legacy"
      ? copy.emptySaved
      : copy.empty;
  const surfaceState: ExperienceSurfaceState = query.isLoading
    ? "loading"
    : queryUnavailable || observation?.state === "unavailable" || !feed
      ? "error"
      : showingPartialWithoutComplete || observation?.state === "partial"
        ? "partial"
        : feed.events.length === 0 && feed.roadmap.length === 0
          ? "empty"
          : "ready";
  return <ExperienceSurface
    surfaceId="portfolio-schedule"
    state={surfaceState}
    data-testid="portfolio-schedule-surface"
  >
  <section className="portfolio-planning" aria-labelledby="portfolio-schedule-heading">
    <h2 id="portfolio-schedule-heading">{t(copy.title)}</h2>
    {query.isLoading && <p role="status">{t(copy.loading)}</p>}
    {queryUnavailable && <p role="status">{t(copy.unavailable)}</p>}
    {observation && <div role={observation.state === "fresh" ? "status" : "alert"}>
      <p>{t(stateCopy ?? copy.states.unavailable)}</p>
      {observation.checkedAt && <small>{t(copy.checkedAt, { at: new Date(observation.checkedAt).toLocaleString(i18n.resolvedLanguage) })}</small>}
      {observation.observedAt && <small> · {t(copy.observedAt, { at: new Date(observation.observedAt).toLocaleString(i18n.resolvedLanguage) })}</small>}
      {observation.freshUntil && <small> · {t(copy.freshUntil, { at: new Date(observation.freshUntil).toLocaleString(i18n.resolvedLanguage) })}</small>}
      {observation.sourceRevision && <small> · {t(copy.revision, { revision: observation.sourceRevision })}</small>}
      {feed && <small> · {t(copy.savedCopy, {
        at: feed.observedAt ? new Date(feed.observedAt).toLocaleString(i18n.resolvedLanguage) : t(copy.unknownTime),
        revision: feed.revision ?? t(copy.unknownRevision),
        freshness: savedFreshness,
      })}</small>}
    </div>}
    {(queryUnavailable || (observation && observation.state !== "fresh")) && <Button
      type="button"
      variant="secondary"
      disabled={query.isFetching}
      onClick={() => void query.refetch()}
    >{query.isFetching ? t(copy.checkingAgain) : t(copy.checkAgain)}</Button>}
    {showingPartialWithoutComplete && <p role="note">{t(copy.noCompleteSnapshot)}</p>}
    {rejections.length > 0 && <section aria-labelledby="portfolio-schedule-rejections-heading" aria-live="polite">
      <h3 id="portfolio-schedule-rejections-heading">{t(copy.rejectionsTitle)}</h3>
      <ul aria-label={t(copy.rejectionsTitle)}>
        {rejections.map((rejection, index) => <li key={`${rejection.id ?? "unknown"}:${rejection.reason}:${index}`}>
          <strong>{t(copy.rejectedRecord)}</strong>
          <span> · {t(copy.rejectionSource, { source: rejection.sourceId })}</span>
          <span> · {t(copy.rejectionField, { field: t(copy.rejectionFields[rejection.field]) })}</span>
          <span> · {t(copy.rejectionStatus)}</span>
          <span> · {t(copy.rejectionReason, { reason: t(copy.rejectionReasons[rejection.reason]) })}</span>
          {rejection.id && <small> · {t(copy.rejectionId, { id: rejection.id })}</small>}
        </li>)}
      </ul>
    </section>}
    {feed && <>
      <p>{t(copy.timezone, { zone: feed.timezone })}</p>
      {feed.events.length > 0 && <ul>
        {feed.events.map((event) => <li className="portfolio-change portfolio-schedule-event" key={event.id}>
          <strong>{event.title}</strong>
          <div className="portfolio-schedule-meta">
            <span className={`portfolio-schedule-label is-${knownEventKinds.has(event.kind) ? event.kind : "unclassified"}`}>{event.channel}</span>
            {!knownEventKinds.has(event.kind) && <small>{t(copy.unclassifiedKind, { kind: event.kind })}</small>}
            <time dateTime={event.at}>{new Intl.DateTimeFormat(i18n.resolvedLanguage, {
              dateStyle: "medium", timeZone: feed.timezone,
            }).format(new Date(event.at))}</time>
            <small>{t(copy.unscheduledTimeNotice)}</small>
            <small>{event.status}</small>
          </div>
          {(event.source || event.portfolioRef || event.timeMeaning) && <small className="portfolio-schedule-provenance">
            {event.source && <span>{t(copy.source, { id: event.source.id })}</span>}
            {event.portfolioRef && <span> · {t(copy.portfolioRef, { line: event.portfolioRef.line, milestone: event.portfolioRef.milestone })}</span>}
            {event.timeMeaning && <span> · {t(copy.timeMeaning, { meaning: event.timeMeaning })}</span>}
          </small>}
          {(event.operator_action || event.agent_action || event.done_when || event.milestone_title) &&
            <details className="portfolio-schedule-details">
              <summary>{t(copy.actions)}</summary>
              <div className="portfolio-schedule-actions">
                {event.operator_action && <p><strong>{t(copy.operator)}</strong> · {event.operator_action}</p>}
                {event.agent_action && <p><strong>{t(copy.agents)}</strong> · {event.agent_action}</p>}
                {event.done_when && <p><strong>{t(copy.doneWhen)}</strong> · {event.done_when}</p>}
                {event.milestone_title && <p><strong>{t(copy.milestone)}</strong> · {event.milestone_title}</p>}
              </div>
            </details>
          }
        </li>)}
      </ul>}
      {feed.roadmap.length > 0 && <details>
        <summary>{t(copy.roadmap)}</summary>
        <ul>{feed.roadmap.map((item) => <li className="portfolio-change" key={`${item.id}:${item.start}:${item.end}`}>
          <strong>{item.title}</strong>
          <span><time dateTime={item.start}>{item.start}</time>
            {item.end && <> – <time dateTime={item.end}>{item.end}</time></>}
          </span>
          <small>{item.status}</small>
          {(item.source || item.timeMeaning) && <small className="portfolio-schedule-provenance">
            {item.source && <span>{t(copy.source, { id: item.source.id })}</span>}
            {item.timeMeaning && <span> · {t(copy.timeMeaning, { meaning: item.timeMeaning })}</span>}
          </small>}
        </li>)}</ul>
      </details>}
      {!feed.events.length && !feed.roadmap.length && <p>{t(emptyCopy)}</p>}
    </>}
    {!feed && !query.isLoading && <p role="status">{t(copy.noLastGood)}</p>}
    {feed && <PortfolioOwnerWork projection={ownerWork} intakeEnabled={!queryUnavailable && observation?.state === "fresh" && observation.completeness === "complete" && !!view?.current?.ownerWork} />}
  </section>
  </ExperienceSurface>;
}
