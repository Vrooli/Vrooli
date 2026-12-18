import { WorkItemStatus } from "@vrooli/proto-types/personal-planner/v1/work/work_pb";
import { useEffect, useId, useRef, useState, type FormEvent } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";

import {
  previewForecastWhatIf,
  type Forecast,
  type ForecastWhatIfChange,
  type ForecastWhatIfComparison,
  type ForecastWhatIfInput,
} from "../api/forecasts";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { scheduleDateLabel, scheduleEndDate } from "../lib/scheduleRange";
import { AffectedInitiatives } from "./InitiativeOutlook";
import "./ForecastWhatIf.css";

const copy = strings.forecastWhatIf;
const changes = ["addWork", "remainingEffort", "moveTarget", "protectDay", "availableHours", "prioritizeInitiative"] as const;
type Change = (typeof changes)[number];

type Props = Omit<ForecastWhatIfInput, "change"> & {
  workItems?: readonly { id: string; title: string; status?: WorkItemStatus }[];
  commitments?: readonly { id: string; result: string; state: string }[];
  currentForecast?: Forecast;
};

type PreviewState =
  | { phase: "idle" | "loading" }
  | { phase: "error"; reason: typeof copy.invalidHours | typeof copy.failed }
  | { phase: "ready"; result: ForecastWhatIfComparison; previousFingerprint?: string };

function clockMinutes(value: string) {
  const [hour = NaN, minute = NaN] = value.split(":").map(Number);
  return hour * 60 + minute;
}

function readDraft(mode: Change, fields: FormData): ForecastWhatIfChange | undefined {
  const value = (name: string) => {
    const field = fields.get(name);
    return typeof field === "string" ? field : "";
  };
  switch (mode) {
    case "addWork":
      return { case: "addWork", value: { effortMinutes: Number(value("minutes")) } };
    case "remainingEffort":
      return { case: "remainingEffort", value: { workItemId: value("subject"), remainingMinutes: Number(value("minutes")) } };
    case "moveTarget":
      return { case: "moveTarget", value: { commitmentId: value("subject"), boundary: value("date") } };
    case "prioritizeInitiative":
      return { case: "prioritizeInitiative", value: { initiativeId: value("subject") } };
    case "protectDay":
      return { case: "protectDay", value: { localDate: value("date") } };
    case "availableHours": {
      const startMinute = clockMinutes(value("start"));
      const endMinute = fields.has("midnight") ? 1440 : clockMinutes(value("end"));
      if (!(startMinute < endMinute)) return undefined;
      return { case: "availableHours", value: { localDate: value("date"), startMinute, endMinute } };
    }
  }
}

export function ForecastWhatIf(props: Props) {
  return <WhatIfForm key={`${props.localDate}|${props.timezone}|${props.horizonDays}`} {...props} />;
}

function WhatIfForm({ localDate, timezone, horizonDays, workItems, commitments, currentForecast }: Props) {
  const { t, i18n } = useTranslation();
  const titleId = useId();
  const [mode, setMode] = useState<Change>("addWork");
  const [subject, setSubject] = useState("");
  const [midnight, setMidnight] = useState(false);
  const [preview, setPreview] = useState<PreviewState>({ phase: "idle" });
  const activeRequest = useRef<AbortController>();
  useEffect(() => () => activeRequest.current?.abort(), []);

  const isHours = mode === "availableHours";
  const isCapacityDate = isHours || mode === "protectDay";
  const isRemainingEffort = mode === "remainingEffort";
  const isTarget = mode === "moveTarget";
  const isInitiative = mode === "prioritizeInitiative";
  const subjects = isRemainingEffort
    ? workItems?.filter((item) => ![WorkItemStatus.COMPLETE, WorkItemStatus.CANCELLED, WorkItemStatus.ARCHIVED, WorkItemStatus.SOURCE_RELEASED].includes(item.status ?? WorkItemStatus.UNSPECIFIED))
      .map((item) => ({ value: item.id, label: item.title }))
    : isInitiative ? currentForecast?.initiativeOutlooks.map((initiative) => ({ value: initiative.id, label: initiative.title }))
      : commitments?.filter((item) => item.state === "active" || item.state === "proposed")
      .map((item) => ({ value: item.id, label: item.result }));
  const subjectCopy = isRemainingEffort ? { label: copy.workItem, choose: copy.chooseWork, empty: copy.workUnavailable }
    : isInitiative ? { label: copy.initiative, choose: copy.chooseInitiative, empty: copy.initiativesUnavailable }
      : { label: copy.commitment, choose: copy.chooseCommitment, empty: copy.commitmentsUnavailable };
  const needsSubject = isRemainingEffort || isTarget || isInitiative;
  const unavailable = needsSubject && !subjects?.length;
  const canSubmit = !needsSubject || subjects?.some((option) => option.value === subject);
  const end = scheduleEndDate(localDate, horizonDays);
  const locale = i18n.resolvedLanguage ?? i18n.language;
  const dateFormatter = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" });
  const range = (start: string, finish: string) => (
    t(copy.scope, { start: scheduleDateLabel(start, dateFormatter), end: scheduleDateLabel(finish, dateFormatter), timezone })
  );

  function clearPreview() {
    activeRequest.current?.abort();
    activeRequest.current = undefined;
    setPreview({ phase: "idle" });
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (activeRequest.current || !canSubmit) return;
    const change = readDraft(mode, new FormData(event.currentTarget));
    if (!change) {
      setPreview({ phase: "error", reason: copy.invalidHours });
      return;
    }
    const request = new AbortController();
    activeRequest.current = request;
    setPreview({ phase: "loading" });
    try {
      const result = await previewForecastWhatIf({ localDate, timezone, horizonDays, change }, request.signal);
      if (!request.signal.aborted) {
        setPreview({ phase: "ready", result, previousFingerprint: currentForecast?.inputFingerprint });
      }
    } catch {
      if (!request.signal.aborted) setPreview({ phase: "error", reason: copy.failed });
    } finally {
      if (activeRequest.current === request) activeRequest.current = undefined;
    }
  }

  return (
    <section className="what-if" aria-labelledby={titleId}>
      <div className="what-if-intro">
        <h3 id={titleId}>{t(copy.title)}</h3>
        <p>{t(copy.intro)}</p>
        <p className="what-if-scope">{preview.phase === "ready" ? range(preview.result.baseline.horizonStart, preview.result.baseline.horizonEnd) : range(localDate, end)}</p>
      </div>
      <form className="what-if-form" onChange={clearPreview} onSubmit={(event) => void submit(event)}>
        <div className="what-if-fields">
          <FormField label={t(copy.change)} optionalLabel={null} control={<Select
            value={mode}
            options={changes.map((value) => ({ value, label: t(copy.changes[value]) }))}
            onValueChange={(value) => {
              const next = changes.find((change) => change === value);
              if (next) setMode(next);
              setSubject("");
              setMidnight(false);
              clearPreview();
            }}
          />} />
          {needsSubject && (
            <FormField key={`subject-${mode}`} label={t(subjectCopy.label)} required control={<Select
              name="subject"
              value={subject}
              disabled={unavailable}
              onValueChange={(value) => {
                setSubject(value);
                clearPreview();
              }}
              options={[{ value: "", label: t(subjectCopy.choose), disabled: true }, ...(subjects ?? [])]}
            />} />
          )}
          {(mode === "addWork" || isRemainingEffort) && (
            <FormField key={`effort-${mode}`} label={t(isRemainingEffort ? copy.remainingMinutes : copy.workMinutes)} required control={<Input
              name="minutes" type="number" min={isRemainingEffort ? 0 : 1} max={2147483647} step={1} required
            />} />
          )}
          {(isTarget || isCapacityDate) && (
            <FormField key={`date-${mode}`} label={t(isTarget ? copy.targetDate : copy.day)} required control={<Input
              name="date" type="date" min={isCapacityDate ? localDate : undefined} max={isCapacityDate ? end : undefined}
              defaultValue={isCapacityDate ? localDate : undefined} required
            />} />
          )}
          {isHours && (
            <>
              <FormField label={t(copy.start)} required control={<Input type="time" name="start" defaultValue="09:00" required />} />
              <FormField label={t(copy.end)} optionalLabel={null} required={!midnight} control={<Input type="time" name="end" defaultValue="17:00" required={!midnight} disabled={midnight} />} />
              <div className="what-if-midnight">
                <Checkbox label={t(copy.midnight)} labelPlacement="end" name="midnight" checked={midnight} onCheckedChange={(checked) => {
                  setMidnight(checked);
                  clearPreview();
                }} />
              </div>
            </>
          )}
        </div>
        {unavailable && <p role="status">{t(subjectCopy.empty)}</p>}
        <div className="what-if-actions">
          <Button type="submit" variant="primary" disabled={!canSubmit || preview.phase === "loading"}>{t(copy.preview)}</Button>
          <p className={preview.phase === "loading" ? undefined : "sr-only"} role="status">
            {preview.phase === "loading" && t(copy.loading)}
            {preview.phase === "ready" && t(copy.ready)}
          </p>
          {preview.phase === "error" && <p role="alert">{t(preview.reason)}</p>}
        </div>
      </form>
      {preview.phase === "ready" && (
        <Comparison result={preview.result} inputsChanged={Boolean(
          currentForecast?.inputFingerprint
          && preview.previousFingerprint !== currentForecast.inputFingerprint
          && preview.result.baseline.inputFingerprint !== currentForecast.inputFingerprint,
        )} />
      )}
    </section>
  );
}

function Comparison({ result, inputsChanged }: { result: ForecastWhatIfComparison; inputsChanged: boolean }) {
  const { t, i18n } = useTranslation();
  const titleId = useId();
  const locale = i18n.resolvedLanguage ?? i18n.language;
  const dateFormatter = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" });
  const day = (value: string) => value ? scheduleDateLabel(value, dateFormatter) : t(copy.unknown);
  const number = new Intl.NumberFormat(locale);
  const minutes = (value: bigint) => t(copy.minutes, { value: number.format(value) });
  const { baseline, scenario, workImpacts } = result;
  const originalCommitments = new Map(baseline.commitmentOutlooks.map((commitment) => [commitment.id, commitment]));
  const commitments = scenario.commitmentOutlooks.filter((commitment) => {
    const original = originalCommitments.get(commitment.id);
    return !original || commitment.scenarioBoundary || commitment.riskState !== original.riskState || commitment.forecastFinish !== original.forecastFinish;
  });
  const risk = (value: string) => {
    switch (value) {
      case "on_track": return t(copy.risk.onTrack);
      case "at_risk": return t(copy.risk.atRisk);
      case "elevated": return t(copy.risk.elevated);
      default: return t(copy.unknown);
    }
  };

  return (
    <section className="what-if-results" aria-labelledby={titleId}>
      <h4 id={titleId}>{t(copy.comparison)}</h4>
      {inputsChanged && <p className="what-if-limitation" role="status">{t(copy.inputsChanged)}</p>}
      {(baseline.freshness === "stale_inputs" || scenario.freshness === "stale_inputs") && <p className="what-if-limitation">{t(copy.staleCalendar)}</p>}
      <div className="what-if-outlooks">
        {([{ title: copy.baseline, forecast: baseline }, { title: copy.scenario, forecast: scenario }]).map(({ title, forecast }) => (
          <div key={title} className="what-if-outlook" data-draft={title === copy.scenario}>
            <h5>{t(title)}</h5>
            <dl>
              <dt>{t(copy.centralFinish)}</dt><dd>{day(forecast.centralFinish)}</dd>
              <dt>{t(copy.cautiousFinish)}</dt><dd>{day(forecast.cautiousFinish)}</dd>
              <dt>{t(copy.availableTime)}</dt><dd>{minutes(forecast.availableMinutes)}</dd>
              <dt>{t(copy.unassignedWork)}</dt><dd>{minutes(forecast.unassignedWorkMinutes)}</dd>
              <dt>{t(copy.sharedShortfall)}</dt><dd>{minutes(forecast.unplacedWorkMinutes)}</dd>
              <dt>{t(copy.unknownWork)}</dt><dd>{number.format(forecast.unresolvedWorkCount)}</dd>
            </dl>
            {forecast.unresolvedWorkCount > 0n && <p>{t(copy.unknownCoverage)}</p>}
            {forecast.blockedWorkCount > 0n && <p>{t(strings.workPrerequisites.blockedCount, { count: Number(forecast.blockedWorkCount) })}</p>}
            {forecast.resultState === "beyond_horizon" && <p>{t(copy.beyondHorizon)}</p>}
            {forecast.resultState === "no_known_work" && <p>{t(copy.noKnownWork)}</p>}
          </div>
        ))}
      </div>
      <AffectedInitiatives baseline={baseline.initiativeOutlooks} scenario={scenario.initiativeOutlooks}
        day={day} minutes={minutes} number={(value) => number.format(value)} />
      <div className="what-if-impacts">
        <h5>{t(copy.affectedWork)}</h5>
        {workImpacts.length === 0 ? <p>{t(copy.noAffectedWork)}</p> : (
          <ul>{workImpacts.map((impact) => impact.workItemId ? (
            <li key={impact.workItemId}>
              <strong>{impact.title}</strong>
              {impact.baselineFinish !== impact.scenarioFinish && <p>{t(copy.finishChange, { before: day(impact.baselineFinish), after: day(impact.scenarioFinish) })}</p>}
              {(impact.baselineEffortKnown !== impact.scenarioEffortKnown || impact.baselineRemainingMinutes !== impact.scenarioRemainingMinutes) && (
                <p>{t(copy.effortChange, {
                  before: impact.baselineEffortKnown ? minutes(impact.baselineRemainingMinutes) : t(copy.unknown),
                  after: impact.scenarioEffortKnown ? minutes(impact.scenarioRemainingMinutes) : t(copy.unknown),
                })}</p>
              )}
              {impact.baselineUnplacedMinutes !== impact.scenarioUnplacedMinutes && (
                <p>{t(copy.unplacedChange, { before: minutes(impact.baselineUnplacedMinutes), after: minutes(impact.scenarioUnplacedMinutes) })}</p>
              )}
            </li>
          ) : (
            <li key="new-draft-work">
              <strong>{t(copy.addedWork)}</strong>
              <p>{t(copy.addedFinish, { date: day(impact.scenarioFinish) })}</p>
              <p>{t(copy.addedEffort, { value: minutes(impact.scenarioRemainingMinutes) })}</p>
              {impact.scenarioUnplacedMinutes > 0n && <p>{t(copy.addedUnplaced, { value: minutes(impact.scenarioUnplacedMinutes) })}</p>}
            </li>
          ))}</ul>
        )}
      </div>
      <div className="what-if-impacts">
        <h5>{t(copy.affectedCommitments)}</h5>
        {commitments.length === 0 ? <p>{t(copy.noAffectedCommitments)}</p> : (
          <ul>{commitments.map((commitment) => {
            const original = originalCommitments.get(commitment.id);
            return (
              <li key={commitment.id}>
                <strong>{commitment.result}</strong>
                <p>{t(copy.promise, { date: day(commitment.promisedBoundary) })}</p>
                {commitment.scenarioBoundary && <p>{t(copy.draftTarget, { date: day(commitment.scenarioBoundary) })}</p>}
                {original?.forecastFinish !== commitment.forecastFinish && (
                  <p>{t(copy.finishChange, { before: day(original?.forecastFinish ?? ""), after: day(commitment.forecastFinish) })}</p>
                )}
                <p>{t(copy.riskChange, { before: risk(original?.riskState ?? ""), after: risk(commitment.riskState) })}</p>
              </li>
            );
          })}</ul>
        )}
      </div>
    </section>
  );
}
