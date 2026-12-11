import { useRef, useState, type FormEvent } from "react";
import { Code, ConnectError } from "@connectrpc/connect";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";

import {
  decideLearningAdjustment,
  fetchLearningReview,
  recordLearningEvidence,
  type LearningAdjustmentInput,
  type LearningReview,
} from "../api/review";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatNumber } from "../i18n/format";
import "./ReviewLearning.css";

const copy = strings.reviewLearning;

type DecisionChoice = "accept" | "dismiss";
type Notice = "stale" | "uncertain" | "failed";

function civilDate(formatter: Intl.DateTimeFormat, value: string) {
  const date = new Date(`${value}T00:00:00Z`);
  return Number.isNaN(date.getTime()) ? value : formatter.format(date);
}

export function ReviewLearning() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  return (
    <details className="review-learning" onToggle={(event) => {
      if (event.currentTarget.open) setOpen(true);
    }}>
      <summary>{t(copy.title)}</summary>
      {open && <LearningContent />}
    </details>
  );
}

function LearningContent() {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const [windowDays, setWindowDays] = useState(30);
  const [notice, setNotice] = useState<Notice>();
  const [reloading, setReloading] = useState(false);
  const pending = useRef<LearningAdjustmentInput>();
  const sending = useRef(false);
  const queryKey = ["review-learning", windowDays];
  const report = useQuery({
    queryKey,
    queryFn: ({ signal }) => fetchLearningReview(windowDays, signal),
  });
  const decision = useMutation({
    mutationFn: decideLearningAdjustment,
    onSuccess: async (result) => {
      pending.current = undefined;
      setNotice(undefined);
      client.setQueryData<LearningReview>(queryKey, (current) => current && ({
        ...current, offer: undefined, lastDecision: result,
      }));
      await client.invalidateQueries({ queryKey: ["review-learning"] });
      if (result.choice === "accept") {
        await Promise.all([
          client.invalidateQueries({ queryKey: ["planning-profile"] }),
          client.invalidateQueries({ queryKey: ["today-allocations"] }),
          client.invalidateQueries({ queryKey: ["forecast"] }),
        ]);
      }
    },
    onError: (error) => {
      const failure = ConnectError.from(error);
      if (failure.code === Code.Aborted || failure.code === Code.AlreadyExists || failure.code === Code.NotFound) {
        pending.current = undefined;
        setNotice("stale");
      } else if (failure.code === Code.InvalidArgument || failure.code === Code.FailedPrecondition) {
        pending.current = undefined;
        setNotice("failed");
      } else {
        setNotice("uncertain");
      }
    },
    onSettled: () => { sending.current = false; },
  });

  const data = report.data;
  const offer = data?.offer;
  const applied = data?.lastDecision;
  const eligible = data?.groups.reduce((total, group) => total + group.evidence.length, 0);
  const locale = i18n.resolvedLanguage ?? i18n.language;
  const number = new Intl.NumberFormat(locale);
  const percentage = new Intl.NumberFormat(locale, { style: "percent", maximumFractionDigits: 0 });
  const dates = new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" });
  const date = (value: string) => civilDate(dates, value);
  const formatMinutes = (value: number | bigint) => t(copy.minutes, { value: number.format(value) });

  function choose(choice?: DecisionChoice) {
    if (sending.current || reloading || notice === "stale") return;
    if (!pending.current) {
      if (!offer || !choice) return;
      pending.current = {
        offerId: offer.id,
        choice,
        windowDays,
        expectedProfileRevision: offer.profileRevision,
        idempotencyKey: `learning:${crypto.getRandomValues(new Uint32Array(4)).join("-")}`,
      };
    }
    sending.current = true;
    decision.mutate(pending.current);
  }

  async function refresh() {
    setReloading(true);
    const current = await report.refetch();
    setNotice(current.isError ? "stale" : undefined);
    setReloading(false);
  }

  return (
    <div className="review-learning-content">
      <FormField label={t(copy.window)} optionalLabel={null} control={<Select
        value={String(windowDays)}
        disabled={decision.isPending || notice === "uncertain" || reloading}
        options={[30, 90].map((days) => ({ value: String(days), label: t(copy.days, { count: days }) }))}
        onValueChange={(value) => {
          setNotice(undefined);
          setWindowDays(Number(value));
        }}
      />} />
      {report.isPending && <p role="status">{t(copy.loading)}</p>}
      {report.isError && !notice && <div className="review-learning-actions"><p role="alert">{t(copy.unavailable)}</p>
        <Button type="button" variant="secondary" onClick={() => void refresh()} disabled={reloading}>{t(copy.reload)}</Button>
      </div>}
      {data && (
        <>
          <p>{t(copy.scope, { start: date(data.startDate), end: date(data.endDate) })}</p>
          <dl className="review-learning-coverage">
            <dt>{t(copy.comparable)}</dt><dd>{t(copy.denominator, { confirmed: number.format(eligible ?? 0), total: number.format(data.completed) })}</dd>
            <dt>{t(copy.missing)}</dt><dd>{number.format(data.missingCoverage)}</dd>
            <dt>{t(copy.changedScope)}</dt><dd>{number.format(data.changedScope)}</dd>
            <dt>{t(copy.noEstimate)}</dt><dd>{number.format(data.noEstimate)}</dd>
            <dt>{t(copy.unfinished)}</dt><dd>{number.format(data.unfinished)}</dd>
          </dl>
          <p>{t(copy.coverage)}</p>
          {data.groups.map((group) => (
            <details key={group.name} className="review-learning-group">
              <summary>{group.name}</summary>
              <p>{t(copy.groupCoverage, { items: number.format(group.evidence.length), days: number.format(group.distinctDays) })}</p>
              <p>{t(group.enoughEvidence ? copy.median : copy.limited, { ratio: percentage.format(group.medianRatio) })}</p>
              <ul>{group.evidence.map((item) => (
                <li key={item.workItemId}>
                  <strong>{item.title}</strong>
                  <p>{t(copy.comparison, { date: date(item.localDate), estimate: formatMinutes(item.originalMinutes), actual: formatMinutes(item.actualMinutes) })}</p>
                </li>
              ))}</ul>
            </details>
          ))}
          <LearningCandidates data={data} />
          {offer && (
            <section className="review-learning-offer" aria-label={t(copy.offer)}>
              <h3>{t(copy.offer)}</h3>
              <p>{t(copy.reserveChange, { before: formatMinutes(offer.previousReserve), after: formatMinutes(offer.offeredReserve) })}</p>
              <p>{t(copy.offerEvidence, { group: offer.cohort, items: number.format(offer.sampleCount), days: number.format(offer.coveredDates.length) })}</p>
              <p>{t(copy.supportingDates, { dates: new Intl.ListFormat(locale).format(offer.coveredDates.map(date)) })}</p>
              <p>{t(copy.futureOnly)}</p>
              <div className="review-learning-actions">
                {notice !== "uncertain" && <>
                  <Button type="button" variant="primary" onClick={() => choose("accept")} disabled={decision.isPending || notice === "stale" || reloading}>{t(copy.accept)}</Button>
                  <Button type="button" variant="secondary" onClick={() => choose("dismiss")} disabled={decision.isPending || notice === "stale" || reloading}>{t(copy.dismiss)}</Button>
                </>}
              </div>
            </section>
          )}
          {!offer && !applied && <p>{t(copy.noOffer)}</p>}
          {applied && <p role="status">{t(applied.choice === "accept" ? copy.accepted : copy.dismissed, {
            reserve: formatMinutes(applied.choice === "accept" ? applied.offeredReserve : applied.previousReserve),
          })}</p>}
        </>
      )}
      {notice && <div className="review-learning-actions">
        <p role="alert">{t(copy[notice])}</p>
        {notice === "stale" && <Button type="button" variant="secondary" onClick={() => void refresh()} disabled={reloading}>{t(copy.reload)}</Button>}
        {notice === "uncertain" && <Button type="button" variant="secondary" onClick={() => choose()} disabled={decision.isPending}>{t(copy.retry)}</Button>}
      </div>}
    </div>
  );
}

function LearningCandidates({ data }: { data: LearningReview }) {
  const { t } = useTranslation();
  if (!data.candidates.length) return null;
  return (
    <details className="review-learning-group">
      <summary>{t(copy.candidates)}</summary>
      <p>{t(copy.curation)}</p>
      {data.candidates.map((candidate) => <LearningCandidate
        key={`${candidate.workItemId}:${candidate.evidenceRevision}:${candidate.actuals.map((actual) => `${actual.id}:${actual.revision}`).join(",")}`}
        candidate={candidate}
      />)}
    </details>
  );
}

function LearningCandidate({ candidate }: { candidate: LearningReview["candidates"][number] }) {
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const [actualId, setActual] = useState(() => candidate.actuals.find((actual) => actual.id === candidate.selectedActualId)?.id
    ?? (candidate.actuals.length === 1 ? candidate.actuals[0]?.id ?? "" : ""));
  const [cohort, setCohort] = useState(candidate.cohort);
  const [stale, setStale] = useState(false);
  const dates = new Intl.DateTimeFormat(i18n.resolvedLanguage ?? i18n.language, { dateStyle: "medium", timeZone: "UTC" });
  const mutation = useMutation({
    mutationFn: recordLearningEvidence,
    onSuccess: async () => { await client.invalidateQueries({ queryKey: ["review-learning"] }); },
    onError: async (error) => {
      if (ConnectError.from(error).code === Code.Aborted) {
        setStale(true);
        await client.invalidateQueries({ queryKey: ["review-learning"] });
      }
    },
  });
  const selected = candidate.actuals.find((actual) => actual.id === actualId);

  function submit(event: FormEvent) {
    event.preventDefault();
    if (stale || mutation.isPending || !selected || !cohort.trim()) return;
    mutation.mutate({
      workItemId: candidate.workItemId,
      actualId: selected.id,
      expectedActualRevision: selected.revision,
      expectedEvidenceRevision: candidate.evidenceRevision,
      cohort: cohort.trim(),
    });
  }

  return (
    <form className="review-learning-candidate" aria-label={candidate.title} onSubmit={submit}>
      <strong>{candidate.title}</strong>
      <FormField label={t(copy.actual)} required control={<Select value={actualId} onValueChange={setActual}
        disabled={stale || mutation.isPending}
        options={[
          { value: "", label: t(copy.chooseActual), disabled: true },
          ...candidate.actuals.map((actual) => ({ value: actual.id, label: t(copy.actualOption, {
            date: civilDate(dates, actual.localDate), minutes: formatNumber(actual.reportedMinutes),
          }) })),
        ]} />} />
      <FormField label={t(copy.cohort)} required control={<Input required value={cohort} maxLength={80}
        disabled={stale || mutation.isPending} onChange={(event) => setCohort(event.target.value)} />} />
      <Button type="submit" variant="secondary" disabled={stale || mutation.isPending || !actualId || !cohort.trim()}>{t(copy.confirm)}</Button>
      {mutation.isSuccess && <p role="status">{t(copy.confirmed)}</p>}
      {mutation.isError && <p role="alert">{t(stale ? copy.candidateStale : copy.candidateFailed)}</p>}
    </form>
  );
}
