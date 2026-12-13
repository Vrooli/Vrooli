import { useEffect, useId, useMemo, useRef, useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Button } from "@vrooli/react-component-library/Button/2";
import { EmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/1";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { applyAllocationMove, fetchAllocations, previewAllocationMove, undoAllocationMove, type AllocationMoveProposal } from "../../api/calendar";
import { fetchPortfolioProjection, refreshPortfolio, setPortfolioAccepted, type PortfolioResult } from "../../api/portfolioRead";

function uncertaintyKey(value: string | undefined) {
  switch (value) {
    case "known": return strings.portfolioPlanning.uncertaintyKnown;
    case "range": return strings.portfolioPlanning.uncertaintyRange;
    case "unknown": return strings.portfolioPlanning.uncertaintyUnknown;
    case "unverified": return strings.portfolioPlanning.uncertaintyUnverified;
    default: return strings.portfolioPlanning.uncertaintyNotReported;
  }
}

function changeKindKey(kind: string) {
  switch (kind) {
    case "added": return strings.portfolioPlanning.changeAdded;
    case "changed": return strings.portfolioPlanning.changeChanged;
    case "restored": return strings.portfolioPlanning.changeRestored;
    case "withdrawn": return strings.portfolioPlanning.changeWithdrawn;
    case "omitted": return strings.portfolioPlanning.changeOmitted;
    case "unchanged": return strings.portfolioPlanning.changeUnchanged;
    default: return undefined;
  }
}

function dependencyStatusKey(status: string) {
  switch (status) {
    case "active": return strings.portfolioPlanning.statusActive;
    case "next": return strings.portfolioPlanning.statusNext;
    case "later": return strings.portfolioPlanning.statusLater;
    case "blocked": return strings.portfolioPlanning.statusBlocked;
    case "done": return strings.portfolioPlanning.statusDone;
    case "dropped": return strings.portfolioPlanning.statusDropped;
    default: return strings.portfolioPlanning.notSupplied;
  }
}

export function PortfolioPlanning() {
  const { t } = useTranslation();
  const latestQuery = useQueryClient();
  const [line, setLine] = useState("");
  const [, setFreshnessRevision] = useState(0);
  const latest = useQuery({ queryKey: ["portfolio-projection"], queryFn: fetchPortfolioProjection, retry: false });
  const result: PortfolioResult | undefined = latest.data;
  const freshUntil = result ? Date.parse(result.snapshot.freshUntil) : Number.NaN;

  useEffect(() => {
    if (!Number.isFinite(freshUntil)) return;
    const delay = freshUntil - Date.now();
    if (delay <= 0) return;
    const timer = window.setTimeout(() => setFreshnessRevision((value) => value + 1), delay + 1);
    return () => window.clearTimeout(timer);
  }, [freshUntil]);

  const fresh = Boolean(result?.fresh && Number.isFinite(freshUntil) && Date.now() < freshUntil);
  const refresh = useMutation({
    mutationFn: () => refreshPortfolio(line.trim()),
    onSuccess: (value) => latestQuery.setQueryData(["portfolio-projection"], value),
  });
  const acceptance = useMutation({
    mutationFn: ({ ref, accepted }: { ref: string; accepted: boolean }) => setPortfolioAccepted(ref, accepted),
    onSuccess: (value) => latestQuery.setQueryData(["portfolio-projection"], value),
  });
  const busy = refresh.isPending || acceptance.isPending;
  const error = refresh.error ?? acceptance.error ?? latest.error;
  const rowByRef = new Map(result?.snapshot.items?.map((row) => [row.item.ref, row]) ?? []);
  const dependencyLabel = (ref: string) => {
    const row = rowByRef.get(ref);
    const title = row?.item.title || ref;
    const status = !row
      ? t(strings.portfolioPlanning.notSupplied)
      : !row.present
        ? t(strings.portfolioPlanning.omitted)
        : row.item.change === "withdrawn"
          ? t(strings.portfolioPlanning.withdrawn)
          : t(dependencyStatusKey(row.item.status));
    return t(strings.portfolioPlanning.dependencyState, { title, status });
  };

  return <section className="portfolio-planning" aria-labelledby="portfolio-planning-heading">
    <header>
      <span className="card-kicker">{t(strings.portfolioPlanning.kicker)}</span>
      <h2 id="portfolio-planning-heading">{t(strings.portfolioPlanning.title)}</h2>
      <p>{t(strings.portfolioPlanning.intro)}</p>
    </header>
    <form onSubmit={(event) => { event.preventDefault(); refresh.mutate(); }}>
      <label htmlFor="portfolio-line">{t(strings.portfolioPlanning.lineLabel)}</label>
      <Input id="portfolio-line" value={line} onChange={(event) => setLine(event.target.value)} placeholder={t(strings.portfolioPlanning.linePlaceholder)} autoCapitalize="characters" />
      <Button type="submit" disabled={busy || !line.trim()}>
        {refresh.isPending ? t(strings.portfolioPlanning.refreshing) : t(strings.portfolioPlanning.refresh)}
      </Button>
    </form>
    {refresh.isPending && <p role="status">{t(strings.portfolioPlanning.reading)}</p>}
    {latest.isLoading && <p role="status">{t(strings.portfolioPlanning.loadingSaved)}</p>}
    {error && <p role="alert">{t(strings.portfolioPlanning.refreshError, { error: error.message })}</p>}
    {result?.snapshot.revision && <>
      <div className="portfolio-provenance" aria-live="polite">
        <span>{t(strings.portfolioPlanning.observed, {
          freshness: t(fresh ? strings.portfolioPlanning.fresh : strings.portfolioPlanning.stale),
          version: result.snapshot.version,
          observed: new Date(result.snapshot.observedAt).toLocaleString(),
        })}</span>
        <span>{t(strings.portfolioPlanning.freshUntil, {
          date: new Date(result.snapshot.freshUntil).toLocaleString(),
          revision: result.snapshot.revision,
        })}</span>
      </div>
      <p className="portfolio-date-semantics">{t(strings.portfolioPlanning.dateSemantics)}</p>
      {!result.changes.length && <p>{t(strings.portfolioPlanning.emptyChanges)}</p>}
      <ul>{result.changes.map((change) => {
        const item = change.after ?? change.before;
        if (!item) return null;
        const kindKey = changeKindKey(change.kind);
        const noLongerPresent = change.kind === "withdrawn"
          ? t(strings.portfolioPlanning.withdrawn)
          : change.kind === "omitted"
            ? t(strings.portfolioPlanning.omitted)
            : t(strings.portfolioPlanning.notSupplied);
        const beforeUncertainty = change.before
          ? t(uncertaintyKey(change.before.uncertainty))
          : t(strings.portfolioPlanning.notSupplied);
        const afterUncertainty = change.kind === "withdrawn"
          ? t(strings.portfolioPlanning.withdrawn)
          : change.after
            ? t(uncertaintyKey(change.after.uncertainty))
            : noLongerPresent;
        const uncertainty = t(uncertaintyKey(item.uncertainty));
        const history = item.targetHistory;
        const historyDetails = history && [
          history.first && t(strings.portfolioPlanning.targetFirst, { date: history.first }),
          history.current && t(strings.portfolioPlanning.targetCurrent, { date: history.current }),
          t(history.moves === 1 ? strings.portfolioPlanning.targetMove : strings.portfolioPlanning.targetMoves, { count: history.moves }),
        ].filter(Boolean).join(" · ");

        return <li key={change.ref} className="portfolio-change">
          <div>
            <strong>{item.title || change.ref}</strong>
            <span>{(kindKey ? t(kindKey) : change.kind)} · {change.scheduleImpact === "review_required"
              ? t(strings.portfolioPlanning.reviewRequired)
              : t(strings.portfolioPlanning.noScheduleImpact)}</span>
            {change.before?.targetDate !== change.after?.targetDate && <p>{t(strings.portfolioPlanning.targetChange, {
              before: change.before?.targetDate || t(strings.portfolioPlanning.notSupplied),
              after: change.after?.targetDate || noLongerPresent,
            })}</p>}
            {change.before?.status !== change.after?.status && <p>{t(strings.portfolioPlanning.statusChange, {
              before: change.before?.status || t(strings.portfolioPlanning.notSupplied),
              after: change.after?.status || noLongerPresent,
            })}</p>}
            {change.before?.uncertainty !== change.after?.uncertainty
              ? <p>{t(strings.portfolioPlanning.uncertaintyChange, { before: beforeUncertainty, after: afterUncertainty })}</p>
              : <p>{t(strings.portfolioPlanning.uncertaintyCurrent, { value: uncertainty })}</p>}
            {item.forecast && <p>{t(strings.portfolioPlanning.forecast, {
              low: item.forecast.low,
              high: item.forecast.high,
              basis: item.forecast.basis ? t(strings.portfolioPlanning.forecastBasis, { basis: item.forecast.basis }) : "",
            })}</p>}
            {historyDetails && <p>{t(strings.portfolioPlanning.targetHistory, { details: `${historyDetails}${history.reason ? ` · ${history.reason}` : ""}` })}</p>}
            {!!item.dependsOn?.length && <p>{t(strings.portfolioPlanning.dependsOn, {
              items: item.dependsOn.map(dependencyLabel).join(", "),
            })}</p>}
            {change.before?.title !== change.after?.title && change.before?.title && <p>{t(strings.portfolioPlanning.previousTitle, { title: change.before.title })}</p>}
          </div>
          {change.scheduleImpact === "review_required" && <AllocationMoveReview
            changeRef={change.ref}
            affectedDate={change.after?.targetDate ?? change.before?.targetDate ?? ""}
          />}
          {change.accepted
            ? <Button type="button" variant="secondary" disabled={busy} onClick={() => acceptance.mutate({ ref: change.ref, accepted: false })}>
              {t(strings.portfolioPlanning.undoBaseline)}
            </Button>
            : <Button type="button" variant="secondary" disabled={busy || !change.after || change.kind === "withdrawn" || change.kind === "omitted"} onClick={() => acceptance.mutate({ ref: change.ref, accepted: true })}>
              {t(strings.portfolioPlanning.acceptBaseline)}
            </Button>}
        </li>;
      })}</ul>
    </>}
  </section>;
}

function AllocationMoveReview({ changeRef, affectedDate }: { changeRef: string; affectedDate: string }) {
  const { t } = useTranslation();
  const client = useQueryClient();
  const id = useId();
  const [open, setOpen] = useState(false);
  const [allocationId, setAllocationId] = useState("");
  const [scheduleDate, setScheduleDate] = useState(affectedDate);
  const [targetDate, setTargetDate] = useState(affectedDate);
  const previousSourceDate = useRef(affectedDate);
  const [startMinutes, setStartMinutes] = useState(540);
  const [proposal, setProposal] = useState<AllocationMoveProposal>();
  const [appliedId, setAppliedId] = useState("");
  const [applyKey, setApplyKey] = useState("");
  const [undoKey, setUndoKey] = useState("");
  const day = useQuery({
    queryKey: ["portfolio-impact-allocations", changeRef, scheduleDate],
    queryFn: () => fetchAllocations(scheduleDate, scheduleDate),
    enabled: open && !!scheduleDate,
    retry: false,
  });
  const candidates = useMemo(() => day.data?.allocations ?? [], [day.data?.allocations]);
  const selected = useMemo(() => candidates.find((allocation) => allocation.id === allocationId), [candidates, allocationId]);
  const preview = useMutation({
    mutationFn: () => {
      if (!selected) throw new Error(t(strings.portfolioPlanning.chooseAllocation));
      return previewAllocationMove({ allocationId, expectedRevision: Number(selected.revision), targetLocalDate: targetDate, startMinutes });
    },
    onSuccess: (value) => { setProposal(value); setAppliedId(""); setApplyKey(crypto.randomUUID()); setUndoKey(crypto.randomUUID()); },
  });
  useEffect(() => {
    if (previousSourceDate.current === affectedDate) return;
    const previous = previousSourceDate.current;
    // Follow a slipped source date while these fields still carry their
    // source-derived defaults. Keep dates the person deliberately chose.
    if (scheduleDate === previous) {
      setScheduleDate(affectedDate);
      setAllocationId("");
    }
    if (targetDate === previous) setTargetDate(affectedDate);
    // A preview is tied to the old source context, even when the person had
    // selected a different day. Require a fresh availability check.
    setProposal(undefined);
    preview.reset();
    previousSourceDate.current = affectedDate;
  }, [affectedDate, preview, scheduleDate, targetDate]);
  const apply = useMutation({
    mutationFn: () => {
      if (!proposal) throw new Error(t(strings.portfolioPlanning.previewFirst));
      return applyAllocationMove({ proposalId: proposal.id, expectedScheduleRevision: proposal.baseRevision, idempotencyKey: applyKey });
    },
    onSuccess: async () => {
      setAppliedId(proposal?.id ?? "");
      await Promise.all([
        client.invalidateQueries({ queryKey: ["today-allocations"] }),
        client.invalidateQueries({ queryKey: ["calendar-range"] }),
        client.invalidateQueries({ queryKey: ["portfolio-impact-allocations"] }),
      ]);
    },
  });
  const undo = useMutation({
    mutationFn: () => undoAllocationMove({ proposalId: appliedId, idempotencyKey: undoKey }),
    onSuccess: async (value) => {
      if (!value.restored) return;
      setAppliedId("");
      setProposal(undefined);
      await Promise.all([
        client.invalidateQueries({ queryKey: ["today-allocations"] }),
        client.invalidateQueries({ queryKey: ["calendar-range"] }),
        client.invalidateQueries({ queryKey: ["portfolio-impact-allocations"] }),
      ]);
    },
  });
  const time = (minutes: number) => `${Math.floor(minutes / 60)}:${String(minutes % 60).padStart(2, "0")}`;
  const startTime = `${String(Math.floor(startMinutes / 60)).padStart(2, "0")}:${String(startMinutes % 60).padStart(2, "0")}`;

  return <div className="portfolio-move-review">
    <Button type="button" variant="secondary" aria-expanded={open} onClick={() => setOpen((value) => !value)}>
      {t(open ? strings.portfolioPlanning.closeReview : strings.portfolioPlanning.reviewDay)}
    </Button>
    {open && <section aria-label={t(strings.portfolioPlanning.moveDialog)}>
      {!affectedDate && <p role="note">{t(strings.portfolioPlanning.missingTarget)}</p>}
      <label htmlFor={`${id}-schedule-date`}>{t(strings.portfolioPlanning.inspectDate)}</label>
      <Input id={`${id}-schedule-date`} type="date" value={scheduleDate} onChange={(event) => {
        setScheduleDate(event.target.value);
        setAllocationId("");
        setProposal(undefined);
      }} />
      {scheduleDate && <p>{t(strings.portfolioPlanning.chooseScheduled, { date: scheduleDate })}</p>}
      {day.isLoading && <p role="status">{t(strings.portfolioPlanning.loadingSchedule)}</p>}
      {day.isError && <p role="alert">{t(strings.portfolioPlanning.scheduleLoadFailed)}</p>}
      {!!candidates.length && <>
        <label htmlFor={`${id}-allocation`}>{t(strings.portfolioPlanning.scheduledCommitment)}</label>
        <Select id={`${id}-allocation`} value={allocationId} onChange={(event) => {
          setAllocationId(event.target.value);
          setProposal(undefined);
        }} options={[
          { value: "", label: t(strings.portfolioPlanning.chooseWork) },
          ...candidates.map((allocation) => ({ value: allocation.id, label: `${allocation.title} · ${time(allocation.startMinutes)}` })),
        ]} />
      </>}
      {day.data && candidates.length === 0 && <EmptyState title={t(strings.portfolioPlanning.emptySchedule)} />}
      <label htmlFor={`${id}-target-date`}>{t(strings.portfolioPlanning.moveDate)}</label>
      <Input id={`${id}-target-date`} type="date" value={targetDate} onChange={(event) => {
        setTargetDate(event.target.value);
        setProposal(undefined);
      }} />
      <label htmlFor={`${id}-start-time`}>{t(strings.portfolioPlanning.startTime)}</label>
      <Input id={`${id}-start-time`} type="time" value={startTime} onChange={(event) => {
        const [hours = 9, minutes = 0] = event.target.value.split(":").map(Number);
        setStartMinutes(hours * 60 + minutes);
        setProposal(undefined);
      }} />
      <Button type="button" variant="secondary" disabled={!selected || !targetDate || preview.isPending || !!appliedId} onClick={() => preview.mutate()}>
        {preview.isPending ? t(strings.portfolioPlanning.checkingAvailability) : t(strings.portfolioPlanning.previewMove)}
      </Button>
      {preview.error && <p role="alert">{preview.error.message}</p>}
      {proposal && <div role="status">
        <strong>{t(proposal.state === "feasible" ? strings.portfolioPlanning.moveFeasible : strings.portfolioPlanning.moveBlocked)}</strong>
        <p>{t(strings.portfolioPlanning.moveSummary, {
          title: proposal.before.title,
          beforeDate: proposal.before.localDate,
          beforeTime: time(proposal.before.startMinutes),
          afterDate: proposal.after.localDate,
          afterTime: time(proposal.after.startMinutes),
        })}</p>
        {proposal.reason && <p>{proposal.reason}</p>}
        {proposal.state === "feasible" && <Button type="button" disabled={apply.isPending} onClick={() => apply.mutate()}>
          {apply.isPending ? t(strings.portfolioPlanning.applying) : t(strings.portfolioPlanning.applyMove)}
        </Button>}
      </div>}
      {apply.error && <p role="alert">{apply.error.message} {t(strings.portfolioPlanning.applyFailed)}</p>}
      {!!appliedId && <div>
        <p role="status">{t(strings.portfolioPlanning.moveApplied)}</p>
        <Button type="button" variant="secondary" disabled={undo.isPending} onClick={() => undo.mutate()}>
          {undo.isPending ? t(strings.portfolioPlanning.checkingOriginal) : t(strings.portfolioPlanning.undoMove)}
        </Button>
      </div>}
      {undo.error && <p role="alert">{undo.error.message}</p>}
      {undo.data && !undo.data.restored && <p role="alert">{undo.data.reason ?? t(strings.portfolioPlanning.undoUnavailable)}</p>}
    </section>}
  </div>;
}
