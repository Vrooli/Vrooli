import { useSearchParams } from 'react-router-dom';
import { HourlyHistory } from '../components/HourlyHistory';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { ButtonGroup } from '@vrooli/react-component-library/ButtonGroup/1';
import { Button } from '@vrooli/react-component-library/Button/2';
import { ChevronRight, RefreshCw } from 'lucide-react';
import { useWorkloads, useUsageRecord } from '../hooks/useCapacityInsights';
import { ConsumersPanel } from '../components/ConsumersPanel';
import { AdmissionsPanel } from '../components/AdmissionsPanel';
import { ActionButton } from '../../../shared/components/ActionButton';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import type { PoolUsage } from '../types';
import { type HostClock, formatPoolAmount, poolShortLabel, formatWhen, hostClockNote, hostClockOf, orderPools, parseInstant } from '../capacityFormat';
import './CapacityPage.css';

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
