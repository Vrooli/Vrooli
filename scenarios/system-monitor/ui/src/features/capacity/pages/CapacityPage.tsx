import { useState } from 'react';
import { SavedForecast } from '../components/SavedForecast';
import { useSearchParams } from 'react-router-dom';
import { HourlyHistory } from '../components/HourlyHistory';
import { JobFitCheck, type MachineOptions } from "../components/JobFitCheck";
import type { ReactNode } from 'react';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { ButtonGroup } from '@vrooli/react-component-library/ButtonGroup/1';
import { Button } from '@vrooli/react-component-library/Button/2';
import { ChevronRight, Layers, RefreshCw } from 'lucide-react';
import { useCapacity } from '../hooks/useCapacity';
import { useCapacityInsights, useWorkloads, useUsageRecord } from '../hooks/useCapacityInsights';
import { PoolNowList } from '../components/PoolNowList';
import { ConsumersPanel } from '../components/ConsumersPanel';
import { UsageHeatmap } from '../components/UsageHeatmap';
import { DeferredQueuePanel } from '../components/DeferredQueuePanel';
import { AdmissionsPanel } from '../components/AdmissionsPanel';
import { ClaimsTable } from '../components/ClaimsTable';
import { FootprintEvidence } from '../components/FootprintEvidence';
import { FindingsPanel } from '../components/FindingsPanel';
import { PolicyPanel } from '../components/PolicyPanel';
import { CapacityTimeline, type PlanDemand } from '../components/CapacityTimeline';
import { RunHistoryPanel } from '../components/RunHistoryPanel';
import { ActionButton } from '../../../shared/components/ActionButton';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import type { PoolUsage } from '../types';
import { type HostClock, formatPoolAmount, poolShortLabel, formatWhen, formatClock, hostClockNote, hostClockOf, orderPools, parseInstant } from '../capacityFormat';
import './CapacityPage.css';

const Section = ({ id, title, children }: { id: string; title: string; children: ReactNode }) => (
  <section className="capacity-page__section" aria-labelledby={`capacity-${id}`}>
    <h3 id={`capacity-${id}`} className="capacity-page__section-heading">{title}</h3>
    {children}
  </section>
);

export const CapacityPage = (options: MachineOptions) => {
  const {
    overview,
    reconciliation,
    policy,
    isLoading,
    isPolicyLoading,
    error,
    reconciliationError,
    policyLoadError,
    policyError,
    policyOutcomeUnknown,
    isSavingPolicy,
    refresh,
    refreshPolicy,
    savePolicy,
    acknowledgePolicyReadback,
  } = useCapacity();
  const insights = useCapacityInsights();

  const sensingAvailable = overview?.sensingAvailable ?? false;
  const usage = insights.usage;
  const pools = usage ? orderPools(usage.pools) : [];
  const busy = isLoading || isPolicyLoading || insights.isLoading;
  // Every time on the page is the machine's: the week grid and quiet hours
  // are its local hours, so the queue and the readings follow the same clock.
  const clock = hostClockOf(usage);
  const readAt = usage?.observedAt ? formatClock(usage.observedAt, clock) : '';
  const clockNote = hostClockNote(clock, (usage && parseInstant(usage.observedAt)) ?? new Date());
  const [planView, setPlanView] = useState<'timeline' | 'run-history'>('timeline');
  const [planDemand, setPlanDemand] = useState<PlanDemand>();
  const [inspectedWindow, setInspectedWindow] = useState<{ start: string; end: string }>();
  const [compareRequested, setCompareRequested] = useState(0);

  return (
    <section className="capacity-page capacity-page--plan">
      <h1 className="rcl-visually-hidden" data-testid="system-monitor-capacity">Capacity plan</h1>
      <div className="capacity-page__plan-bar">
        <div className="capacity-page__view-switch" role="group" aria-label="Capacity plan views">
          <button type="button" aria-pressed={planView === 'timeline'} onClick={() => { setPlanView('timeline'); }}>Timeline</button>
          <button type="button" aria-pressed={planView === 'run-history'} onClick={() => { setPlanView('run-history'); }}>Run history</button>
        </div>
        {planView === 'timeline' && <div className="capacity-page__plan-actions">
          <ActionButton type="button" variant="secondary" icon={<Layers size={15} aria-hidden="true" />}
            onClick={() => { setCompareRequested(count => count + 1); }}>Compare machines</ActionButton>
          <ActionButton
            type="button"
            onClick={() => { void refresh(); void refreshPolicy(); void insights.refresh(); }}
            disabled={busy}
            variant="secondary"
          >
            {busy ? 'Refreshing…' : 'Refresh'}
          </ActionButton>
        </div>}
      </div>

      {(readAt || clockNote) && <p className="text-xs text-muted page-context capacity-page__plan-context">
        {readAt && <>Usage snapshot · {readAt}</>}
        {clockNote && <> <span className="capacity-page__clock-note">{clockNote}</span></>}
      </p>}

      {planView === 'timeline' ? <>
        <CapacityTimeline pools={insights.usageError ? [] : pools} observedAt={usage?.observedAt} clock={clock}
          demand={planDemand} selectedWindow={inspectedWindow} />
        <JobFitCheck observedAt={usage?.observedAt} pools={insights.usageError ? [] : pools} {...options}
          gpus={overview?.gpus ?? []} clock={clock} onDemandChange={setPlanDemand} onInspectWindow={setInspectedWindow}
          compareRequested={compareRequested} />
      </> : <RunHistoryPanel queue={insights.queue ?? undefined} error={insights.queueError} clock={clock}
        loading={insights.isLoading && !insights.queue} onRetry={() => { void insights.refresh(); }}
        onShowWindow={() => {
          setPlanView('timeline');
          window.requestAnimationFrame(() => { document.getElementById('job-fit')?.scrollIntoView({ block: 'start' }); });
        }} />}

      {error && (
        <Alert
          tone="danger"
          title="Capacity request failed"
          description={`${error} ${overview ? 'Showing the last successful capacity snapshot.' : 'No successful capacity snapshot is available yet.'}`}
        />
      )}
      {policyLoadError && !policyOutcomeUnknown && (
        <Alert
          tone="danger"
          title="Policy refresh failed"
          description={`${policyLoadError}${policy ? ' The last received policy values remain visible.' : ' No successful policy read is available.'}`}
          actions={<ActionButton type="button" onClick={() => { void refreshPolicy(); }} disabled={isPolicyLoading}>Retry policy read</ActionButton>}
        />
      )}

      {/*
        * Rendered only when sensing DID work. When it did not, the same
        * warnings are the reason text inside the blind panel below, and
        * showing them twice would read as two separate problems.
        */}
      {overview && sensingAvailable && overview.warnings.length > 0 && (
        <Alert tone="warning" title="Sensing warnings" descriptionAs="div" description={(
          <ul className="capacity-page__warning-list">
            {overview.warnings.map((warning) => (
              <li key={warning}>{warning}</li>
            ))}
          </ul>
        )} />
      )}

      {planView === 'timeline' && <>
      <Section id="now" title={insights.usageError ? (usage ? "Last known capacity" : "Capacity unavailable") : "Right now"}>
        {insights.usageError && (
          <Alert
            tone="danger"
            title="Usage record unavailable"
            description={`${insights.usageError} ${usage ? 'The last successful reading remains visible.' : 'Free capacity cannot be confirmed.'}`}
          />
        )}
        {!usage && insights.isLoading && <LoadingSkeleton variant="list" count={1} label="Loading GPU usage" />}
        {(pools.length > 0 || (overview?.gpus.length ?? 0) > 0) && (
          <PoolNowList pools={pools} gpus={overview?.gpus ?? []} />
        )}
        {overview && overview.gpus.length === 0 && (
          /*
           * An empty GPU list has two completely different causes and they
           * must never share a message. If sensing was available and returned
           * nothing, the host genuinely has no GPU. If sensing was NOT
           * available, we did not look — and "No GPUs detected on this host"
           * would be an assertion about the machine that this page has no
           * evidence for. The unavailable branch reports the blindness and
           * the reason for it, and never a count.
           */
          sensingAvailable ? (
            <SurfaceCard className="capacity-empty capacity-page__empty-card">
              No GPUs detected on this host.
            </SurfaceCard>
          ) : (
            <Alert tone="info" title="GPU contention unreadable" descriptionAs="div" description={(
              <>
                <p>
                  No GPU probe answered on this host, so this page cannot say whether a
                  GPU is present. This is a gap in what can be measured here — not a
                  report that the machine has none.
                </p>
                {overview.warnings.length > 0 && (
                  <ul className="capacity-page__warning-list">
                    {overview.warnings.map((warning) => (
                      <li key={warning}>{warning}</li>
                    ))}
                  </ul>
                )}
              </>
            )} />
          )
        )}
      </Section>

      {usage && (
        <Section id="busy" title="When it is busy">
          <UsageHeatmap pools={pools} quietHours={usage.quietHours} observedAt={usage.observedAt} clock={{ zone: usage.zone, offsetSeconds: usage.utcOffsetSeconds }} />
        </Section>
      )}

      <Section id="waiting" title="Waiting work">
        {insights.queueError && (
          <Alert
            tone="danger"
            title="Queue unavailable"
            description={`${insights.queueError} ${insights.queue ? 'The last successful read remains visible.' : 'This page cannot say what is waiting.'}`}
          />
        )}
        {insights.queue && <DeferredQueuePanel queue={insights.queue} clock={clock} />}
        {!insights.queue && insights.isLoading && <LoadingSkeleton variant="list" count={1} label="Loading waiting work" />}
      </Section>

      {!overview && isLoading && (
        <LoadingSkeleton variant="list" count={2} label="Loading capacity claims" />
      )}
      {overview && (
        <>
          <Section id="claims" title="Claims">
            <ClaimsTable claims={overview.claims} />
            {insights.footprintsError && (
              <Alert
                tone="danger"
                title="Sizing evidence unavailable"
                description={`${insights.footprintsError} ${insights.footprints ? 'The last successful read remains visible.' : 'The claims above still show how each was sized.'}`}
              />
            )}
            {insights.footprints && <FootprintEvidence footprints={insights.footprints} clock={clock} />}
          </Section>

          <Section id="unclaimed" title="GPU use against claims">
            <FindingsPanel
              findings={reconciliation?.findings ?? []}
              available={sensingAvailable}
              error={reconciliationError}
              hasPreviousRead={reconciliation !== null}
              onRetry={() => { void refresh(); }}
            />
          </Section>
        </>
      )}

      {!policy && isPolicyLoading && (
        <LoadingSkeleton variant="list" count={1} label="Loading capacity policy" />
      )}
      {policy && (
        <Section id="policy" title="Policy levers">
          <PolicyPanel
            levers={policy}
            isSaving={isSavingPolicy || isPolicyLoading}
            error={policyError}
            outcomeUnknown={policyOutcomeUnknown}
            onSave={(key, value) => { void savePolicy(key, value); }}
            onRefresh={() => { void refresh(); }}
            onAcknowledgeReadback={acknowledgePolicyReadback}
          />
        </Section>
      )}
      </>}
    </section>
  );
};

function RefreshReading({ refresh, loading }: { refresh: () => Promise<void>; loading: boolean }) {
  return <ActionButton variant="ghost" aria-label="Refresh" title="Refresh" onClick={() => { void refresh(); }} disabled={loading}>
    <RefreshCw size={17} aria-hidden="true" />
  </ActionButton>;
}

export function WorkloadsPage() {
  const insights = useWorkloads();
  const refresh = <RefreshReading refresh={insights.refresh} loading={insights.isConsumersLoading} />;
  return (
    <section className="capacity-page capacity-record">
      <h1 className="rcl-visually-hidden">Workloads</h1>
      {!insights.consumers && refresh}
      {insights.consumersError && (
        <Alert
          tone="danger"
          title="Who is using the machine could not be read"
          description={`${insights.consumersError} ${insights.consumers ? 'The last successful reading remains visible.' : 'This page cannot say who is using the machine.'}`}
        />
      )}
      {insights.consumers && (
        <ConsumersPanel
          refresh={refresh}
          consumers={insights.consumers}
          order={insights.consumersOrder}
          onOrderChange={insights.chooseConsumersOrder}
          isLoading={insights.isConsumersLoading}
        />
      )}
      {!insights.consumers && insights.isConsumersLoading && <LoadingSkeleton variant="list" count={1} label="Loading machine users" />}
    </section>
  );
}

export function HistoryPage() {
  const [params, setParams] = useSearchParams();
  const period = ['all', 'day'].includes(params.get('period') ?? '') ? params.get('period') : 'latest';
  const setPeriod = (value: string) => {
    const next = new URLSearchParams(params);
    if (value === 'latest') next.delete('period');
    else next.set('period', value);
    setParams(next, { replace: true });
  };
  const allHours = period === 'all';
  const { data: usage, loading, error, refresh } = useUsageRecord(60_000, true);
  const clock = hostClockOf(usage);
  return (
    <section className="capacity-page capacity-record">
      <div className="record-heading">
        <h1 className="rcl-visually-hidden">History</h1>
        <ButtonGroup label="Resource history" variant="segmented" collapse="never" className="record-tabs">
          <Button variant="ghost" size="sm" aria-label="Latest hour" aria-pressed={period === 'latest'} onClick={() => { setPeriod('latest'); }}>Latest</Button>
          <Button variant="ghost" size="sm" aria-pressed={period === 'day'} onClick={() => { setPeriod('day'); }}>24 hours</Button>
          <Button variant="ghost" size="sm" aria-label="All recorded hours" aria-pressed={allHours} onClick={() => { setPeriod('all'); }}>All</Button>
        </ButtonGroup>
        <RefreshReading refresh={refresh} loading={loading} />
      </div>
      {error && <Alert tone="danger" title="Usage record unavailable"
        description={error + (usage ? ' Showing the last successful reading.' : '')} />}
      {loading && !usage && <LoadingSkeleton variant="list" count={2} label="Loading usage history" />}
      {usage && <>
        <SavedForecast pool={usage.pools.find(p => p.resourceKind === 'ram')} observedAt={usage.observedAt} />
        {period === 'day' ? <HourlyHistory pools={usage.pools} observedAt={usage.observedAt} /> : (
        <SurfaceCard className="record-card record-card--lead">
          <div className="record-heading">
            <h2>Resource use</h2>
            <span>{allHours ? `Since ${formatWhen(usage.since, clock) || 'first sample'}` : 'Latest recorded hour'}</span>
          </div>
          <div className="record-key">
            <span className="capacity-hour__mean">Average</span>
            <span className="capacity-hour__peak">Peak</span>
          </div>
          <p>Each pair shows the share of that resource in use. Peaks can occur at different times.
            {' '}{hostClockNote(clock, parseInstant(usage.observedAt) ?? new Date())}</p>
          <div>
            {orderPools(usage.pools).map(pool =>
              <ResourceHistory key={pool.pool} pool={pool} clock={clock} allHours={allHours} />)}
          </div>
          {!usage.pools.length && <p>No resource history recorded yet.</p>}
        </SurfaceCard>
        )}
        <AdmissionsPanel admissions={usage.admissions} since={usage.since} clock={clock} />
      </>}
    </section>
  );
}

interface ResourceHistoryProps {
  pool: PoolUsage;
  clock: HostClock | undefined;
  allHours: boolean;
}

function ResourceHistory({ pool, clock, allHours }: ResourceHistoryProps) {
  const label = poolShortLabel(pool.pool, pool.gpuIndex);
  const hour = pool.lastHour;
  const amount = (value: bigint) => formatPoolAmount(pool.pool, value);
  const empty = <p>{label} · No samples recorded</p>;

  if (allHours) {
    if (pool.hours <= 0) return empty;
    return <div className="capacity-hour">
      <div className="record-row">
        <span>{label}<small>{pool.hours} recorded {pool.hours === 1 ? 'hour' : 'hours'}</small></span>
        <UsageComparison mean={pool.meanUsedPct} peak={pool.peakUsedPct} />
      </div>
    </div>;
  }
  if (!hour || hour.samples <= 0n) return empty;
  const percent = (value: bigint) => hour.total > 0n ? Number(value) / Number(hour.total) * 100 : 0;
  return <details className="capacity-hour">
    <summary className="record-row">
      <span>{label}<small><time dateTime={hour.hour}>{formatWhen(hour.hour, clock) || 'Time unavailable'}</time></small></span>
      <UsageComparison mean={percent(hour.usedMean)} peak={percent(hour.usedPeak)}
        meanLabel={amount(hour.usedMean)} peakLabel={amount(hour.usedPeak)} />
      <ChevronRight size={16} aria-hidden="true" />
    </summary>
    <dl>
      <dt>Samples</dt><dd>{String(hour.samples)}</dd>
      <dt>Capacity</dt><dd>{hour.total > 0n ? amount(hour.total) : 'Unavailable'}</dd>
      <dt>Peak reserved</dt><dd>{amount(hour.heldPeak)}</dd>
      <dt>Peak that cannot yield</dt><dd>{amount(hour.firmPeak)}</dd>
    </dl>
  </details>;
}

interface UsageComparisonProps {
  mean: number;
  peak: number;
  meanLabel?: string;
  peakLabel?: string;
}

function UsageComparison({ mean, peak, meanLabel, peakLabel }: UsageComparisonProps) {
  const width = (percent: number) => `${String(Math.min(100, percent))}%`;
  return <>
    <span className="capacity-hour__bars" aria-hidden="true">
      <span className="capacity-hour__mean" style={{ width: width(mean) }} />
      <span className="capacity-hour__peak" style={{ width: width(peak) }} />
    </span>
    <span className="capacity-hour__value capacity-hour__peak">{peakLabel ?? `${String(peak)}%`}<small>Peak</small></span>
    <span className="capacity-hour__value capacity-hour__mean">{meanLabel ?? `${String(mean)}%`}<small>Average</small></span>
  </>;
}
