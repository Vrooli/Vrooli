import { useId } from "react";
import type { Forecast } from "../api/forecasts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { scheduleDateLabel } from "../lib/scheduleRange";
import "./InitiativeOutlook.css";

type Initiative = Forecast["initiativeOutlooks"][number];
const copy = strings.forecastInitiatives;

export function InitiativeOutlook({ forecast }: { forecast: Forecast }) {
  const { t, i18n } = useTranslation();
  const heading = useId();
  if (!forecast.initiativeOutlooks.length) return null;

  const locale = i18n.resolvedLanguage ?? i18n.language;
  const dateFormat = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" });
  const number = new Intl.NumberFormat(locale);
  const minutes = (value: bigint) => t(strings.forecastWhatIf.minutes, { value: number.format(value) });
  return (
    <section className="initiative-outlook" aria-labelledby={heading}>
      <h3 id={heading}>{t(copy.title)}</h3>
      <p>{t(copy.priority)}</p>
      <p>{t(copy.workspaceShortfall, { date: scheduleDateLabel(forecast.horizonEnd, dateFormat), minutes: minutes(forecast.unplacedWorkMinutes) })}</p>
      <ul>
        {forecast.initiativeOutlooks.map((initiative) => (
          <li key={initiative.id}>
            <div>
              <strong>{initiative.title}</strong>
              <p>{t(copy.through, { date: scheduleDateLabel(initiative.throughDate, dateFormat) })}</p>
            </div>
            <dl>
              <dt>{t(copy.known)}</dt><dd>{minutes(initiative.knownMinutes)}</dd>
              <dt>{t(copy.covered)}</dt><dd>{minutes(initiative.coveredMinutes)}</dd>
              <dt>{t(copy.shortfall)}</dt><dd>{minutes(initiative.shortfallMinutes)}</dd>
              {initiative.unknownWorkCount > 0n && <>
                <dt>{t(strings.forecastWhatIf.unknownWork)}</dt><dd>{number.format(initiative.unknownWorkCount)}</dd>
              </>}
            </dl>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function AffectedInitiatives({ baseline, scenario, day, minutes, number }: {
  baseline: readonly Initiative[];
  scenario: readonly Initiative[];
  day: (value: string) => string;
  minutes: (value: bigint) => string;
  number: (value: bigint) => string;
}) {
  const { t } = useTranslation();
  const results = new Map(scenario.map((initiative) => [initiative.id, initiative]));
  const originals = new Map(baseline.map((initiative) => [initiative.id, initiative]));
  const ids = new Set([...originals.keys(), ...results.keys()]);
  if (ids.size === 0) return null;

  const changes = Array.from(ids, (id) => ({ id, before: originals.get(id), after: results.get(id) })).filter(({ before, after }) =>
    before?.throughDate !== after?.throughDate || before?.knownMinutes !== after?.knownMinutes
    || before?.coveredMinutes !== after?.coveredMinutes || before?.shortfallMinutes !== after?.shortfallMinutes
    || before?.unknownWorkCount !== after?.unknownWorkCount);
  const effort = (value?: bigint) => value === undefined ? t(strings.forecastWhatIf.unknown) : minutes(value);
  const count = (value?: bigint) => value === undefined ? t(strings.forecastWhatIf.unknown) : number(value);

  return (
    <div className="what-if-impacts">
      <h5>{t(copy.affected)}</h5>
      {changes.length === 0 ? <p>{t(copy.unchanged)}</p> : (
        <ul>{changes.map(({ id, before, after }) => (
          <li key={id}>
            <strong>{after?.title ?? before?.title}</strong>
            <p>{before?.throughDate === after?.throughDate
              ? t(copy.through, { date: day(after?.throughDate ?? "") })
              : t(copy.throughChange, { before: day(before?.throughDate ?? ""), after: day(after?.throughDate ?? "") })}</p>
            <p>{t(copy.coveredChange, { before: effort(before?.coveredMinutes), after: effort(after?.coveredMinutes) })}</p>
            <p>{t(copy.shortfallChange, { before: effort(before?.shortfallMinutes), after: effort(after?.shortfallMinutes) })}</p>
            {before?.knownMinutes !== after?.knownMinutes && <p>{t(copy.knownChange, { before: effort(before?.knownMinutes), after: effort(after?.knownMinutes) })}</p>}
            {before?.unknownWorkCount !== after?.unknownWorkCount && <p>{t(copy.unknownChange, { before: count(before?.unknownWorkCount), after: count(after?.unknownWorkCount) })}</p>}
          </li>
        ))}</ul>
      )}
    </div>
  );
}
