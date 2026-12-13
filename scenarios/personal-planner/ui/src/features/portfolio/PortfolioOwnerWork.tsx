import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "react-router-dom";
import { Button } from "@vrooli/react-component-library/Button/2";
import { submitContentDeskIntent, type ContentDeskWorkIntent } from "../../api/sourceIntake";
import type { PortfolioOwnerWork as OwnerWorkProjection, PortfolioOwnerWorkItem } from "../../api/portfolioRead";
import { approvedOwnerPrivacyClass, portfolioOwnerLink } from "./portfolioOwnerDetails";
import { PortfolioOwnerDetails } from "./PortfolioOwnerDetails";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";

type Props = { projection?: OwnerWorkProjection };

function ownerContext(item: PortfolioOwnerWorkItem): string | undefined {
  if (item.sourceId === "content-desk" && item.ownerMetadata?.privacyClass === approvedOwnerPrivacyClass) {
    const context = item.ownerMetadata.completionMeaning;
    return typeof context === "string" && context.trim() ? context.trim() : undefined;
  }
  if (item.sourceId === "seo-optimizer" && item.privacyClass === approvedOwnerPrivacyClass) {
    const context = item.ownerContext;
    return typeof context === "string" && context.trim() ? context.trim() : undefined;
  }
  return undefined;
}

function projectedContentDeskIntent(item: PortfolioOwnerWorkItem, projection: OwnerWorkProjection): ContentDeskWorkIntent | undefined {
  const source = projection.sourceStates.find((state) => state.sourceId === "content-desk");
  const semanticType = item.workIntent.semanticType;
  const observedAt = item.ownerMetadata?.observedAt;
  const route = portfolioOwnerLink(item);
  const wantedByDate = item.eventTime.meaning === "wanted-by" && item.eventTime.precision === "date"
    ? item.eventTime.value
    : undefined;
  if (item.sourceId !== "content-desk" || projection.contract !== "portfolio.owner-work" || projection.version !== 1 ||
    projection.availability !== "available" || projection.completeness !== "complete" ||
    source?.availability !== "available" || source.completeness !== "complete" || source.freshness !== "fresh" ||
    item.sourceFreshness !== "fresh" || item.sourceCompleteness !== "complete" || item.ownerLifecycle !== "open" ||
    item.workIntent.status !== "open" || !["prepare", "review", "approve", "prepare-assets"].includes(semanticType ?? "") ||
    item.ownerMetadata?.privacyClass !== approvedOwnerPrivacyClass || !item.sourceItemId || !Number.isInteger(item.revision) || item.revision < 1 ||
    !item.sourceRevisionId || !route || !observedAt || !item.ownerMetadata.completionMeaning || !item.eventTime.timeZone ||
    (item.eventTime.value !== null && !wantedByDate)) return undefined;
  return {
    id: item.sourceItemId,
    revision: item.revision,
    source_revision_id: item.sourceRevisionId,
    semantic_type: semanticType!,
    status: item.workIntent.status,
    ...(wantedByDate ? { wanted_by_date: wantedByDate } : {}),
    time_zone: item.eventTime.timeZone,
    observed_at: observedAt,
    owner_route: `/content?workIntentId=${encodeURIComponent(item.sourceItemId)}`,
    completion_meaning: item.ownerMetadata.completionMeaning,
  };
}

function commandKey() {
  return `portfolio-owner-work:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`;
}

export function PortfolioOwnerWork({ projection, intakeEnabled = false }: Props & { intakeEnabled?: boolean }) {
  const { t, i18n } = useTranslation();
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const copy = strings.portfolioOwnerWork;
  const intake = useMutation({
    mutationFn: ({ intent, key }: { intent: ContentDeskWorkIntent; key: string }) => submitContentDeskIntent(intent, key),
    onSuccess: async (entry) => {
      await queryClient.invalidateQueries({ queryKey: ["source-intents", "content-desk"] });
      const params = new URLSearchParams({ source: "content-desk", intent: entry.id });
      await navigate(`/plan/source-intents?${params}`);
    },
  });
  const compatible = !!projection && projection.contract === "portfolio.owner-work" && projection.version === 1 &&
    Array.isArray(projection.sourceStates) && Array.isArray(projection.items);

  return <section className="portfolio-owner-work" aria-labelledby="portfolio-owner-work-heading">
    <h3 id="portfolio-owner-work-heading">{t(copy.title)}</h3>
    <p>{t(copy.description)}</p>
    {!projection ? <p role="note">{t(copy.notProvided)}</p> : !compatible ? <p role="status">{t(copy.unsupported, { contract: projection.contract, version: projection.version })}</p> : <>
      <p role={projection.availability === "available" ? "status" : "alert"}>
        {t(copy.projectionState, { availability: projection.availability })}
        {projection.completeness && <> · {t(copy.completeness, { completeness: projection.completeness })}</>}
        {projection.observedAt && <> · {t(copy.observedAt, { at: new Date(projection.observedAt).toLocaleString(i18n.resolvedLanguage) })}</>}
        {projection.revision && <> · {t(copy.revision, { revision: projection.revision })}</>}
      </p>
      <h4>{t(copy.sourcesHeading)}</h4>
      {projection.sourceStates.length > 0 ? <ul>
        {projection.sourceStates.map((source, index) => <li key={`${source.sourceId}:${index}`}>
          <strong>{source.sourceId}</strong>
          <span> · {t(copy.availability, { availability: source.availability })}</span>
          <span> · {t(copy.freshness, { freshness: source.freshness })}</span>
          <span> · {t(copy.completeness, { completeness: source.completeness })}</span>
          {source.sourceRevision && <span> · {t(copy.sourceRevision, { revision: source.sourceRevision })}</span>}
          {source.observedAt && <span> · {t(copy.observedAt, { at: new Date(source.observedAt).toLocaleString(i18n.resolvedLanguage) })}</span>}
          {source.readiness && <p>{t(copy.readiness, { readiness: source.readiness })}</p>}
        </li>)}
      </ul> : <p role="note">{t(copy.noSourceStates)}</p>}

      <h4>{t(copy.itemsHeading)}</h4>
      {projection.items.length > 0 ? <ul>
        {projection.items.map((item, index) => <li className="portfolio-change" key={item.id || `${item.sourceId}:${item.sourceItemId}:${index}`}>
          <strong>{item.workIntent.semanticType || t(copy.unknownSemanticType)}</strong>
          <p>{t(copy.ownerItem, { source: item.sourceId, id: item.sourceItemId, revision: item.revision })}</p>
          <p>{t(copy.categoryIdentity, { source: item.sourceId, category: item.workIntent.semanticType || t(copy.unknownSemanticType) })}</p>
          {item.sourceRevision && <p>{t(copy.sourceRevision, { revision: item.sourceRevision })}</p>}
          {item.sourceRevisionId && <p>{t(copy.sourceRevisionId, { revision: item.sourceRevisionId })}</p>}
          {item.sourceObservedAt && <p>{t(copy.observedAt, { at: new Date(item.sourceObservedAt).toLocaleString(i18n.resolvedLanguage) })}</p>}
          {item.sourceId === "seo-optimizer" && item.privacyClass === approvedOwnerPrivacyClass && item.ownerUpdatedAt &&
            <p>{t(copy.ownerItemUpdatedAt, { at: new Date(item.ownerUpdatedAt).toLocaleString(i18n.resolvedLanguage) })}</p>}
          {item.sourceId === "content-desk" && item.ownerMetadata?.privacyClass === approvedOwnerPrivacyClass && item.ownerMetadata.observedAt &&
            <p>{t(copy.ownerItemUpdatedAt, { at: new Date(item.ownerMetadata.observedAt).toLocaleString(i18n.resolvedLanguage) })}</p>}
          <p>{t(copy.lifecycle, { lifecycle: item.ownerLifecycle })}</p>
          <p>{t(copy.sourceFreshness, { freshness: item.sourceFreshness, completeness: item.sourceCompleteness })}</p>
          <p>{t(copy.eventTime, {
            value: item.eventTime.value ?? t(copy.noEventTime),
            meaning: item.eventTime.meaning,
            precision: item.eventTime.precision,
            timeZone: item.eventTime.timeZone ?? t(copy.noTimeZone),
          })}</p>
          {ownerContext(item) && <p>{t(copy.ownerContext, { context: ownerContext(item) })}</p>}
          <PortfolioOwnerDetails item={item} />
          {intakeEnabled && projection && projectedContentDeskIntent(item, projection) && <Button
            type="button"
            variant="secondary"
            pending={intake.isPending}
            disabled={intake.isPending}
            onClick={() => intake.mutate({ intent: projectedContentDeskIntent(item, projection)!, key: commandKey() })}
          >{t(copy.addToPlannerIntake)}</Button>}
          <p>{t(copy.effort, { effort: item.effort?.state === "known" && Number.isFinite(item.effort.minutes) && item.effort.minutes >= 0 ? t(copy.effortMinutes, { minutes: item.effort.minutes }) : t(copy.unknown) })}</p>
          <p>{t(copy.dependencies, { dependencies: item.dependencies?.state === "known" ? item.dependencies.items.join(", ") || t(copy.none) : t(copy.unknown) })}</p>
          <dl>
            <dt>{t(copy.provider)}</dt><dd>{item.provider.state}</dd>
            <dt>{t(copy.acceptedAllocation)}</dt><dd>{item.acceptedAllocation.state}</dd>
            <dt>{t(copy.outcome)}</dt><dd>{item.outcome.state}</dd>
          </dl>
        </li>)}
      </ul> : <p role="note">{t(copy.noItems)}</p>}
      {intake.error && <p role="alert">{t(copy.intakeError)}</p>}
    </>}
  </section>;
}
