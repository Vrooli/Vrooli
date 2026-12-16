import { Link } from 'react-router-dom';
import { DetailInstrument } from './DetailInstrument';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useMemo } from 'react';
import { Cpu } from 'lucide-react';

import { ProcessMonitor } from '../../monitoring/components/ProcessMonitor';
import { DetailRow } from '../../../shared/components/DetailRow';
import type {
  MetricsResponse,
  DetailedMetrics,
  ProcessMonitorData,
  MetricHistory,
  MetricValue
} from '../../../types';
import { DetailSection, MetricDetailLayout, MetricLineChart } from './MetricDetailViews';
import { formatDurationSeconds, formatProtoTimestamp } from '../../../shared/utils/formatters';
import { buildSingleSeriesData } from '../../../shared/utils/chartData';
import { hasMeasuredProcessCpu, ProcessEvidenceList, processCpuPercent, processCpuSeconds } from './MetricRenderHelpers';
import type { APIError } from '../../../types';
import { formatMetricValueLabel, measuredValueInUnit, platformInapplicableState } from '../metricEvidence';
import { resolveMetricCardMeasurement } from '../metricCardModel';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { metricHistoryChartStatus } from '../metricLineChartModel';
import { Progress } from '@vrooli/react-component-library/Progress/1';


export interface CpuDetailViewProps {
  metrics: MetricsResponse | null;
  detailedMetrics: DetailedMetrics | null;
  detailedMetricsError?: APIError | null;
  processMonitorData: ProcessMonitorData | null;
  processError?: APIError | null;
  processUnavailableReason?: string | null;
  onRetryProcesses?: () => void;
  metricHistory: MetricHistory | null;
  historyError?: APIError | null;
  onBack: () => void;
}

export const CpuDetailView = ({ metrics, detailedMetrics, detailedMetricsError, processMonitorData, processError, processUnavailableReason, onRetryProcesses, metricHistory, historyError, onBack }: CpuDetailViewProps) => {
  const { range } = useTimeRange();
  const detailUsage = resolveMetricCardMeasurement({ type: 'cpu', metric: detailedMetrics?.cpuDetails?.usageState });
  const overviewUsage = resolveMetricCardMeasurement({ type: 'cpu', metric: metrics?.cpu });
  const cpuUsage = detailUsage.resolvedValue ?? overviewUsage.resolvedValue;
  const cpuUsageIssue = cpuUsage === null
    ? [detailUsage.reason, overviewUsage.reason].find(reason => reason && reason !== 'No current reading available')
    : undefined;
  const cpuChartData = useMemo(() => buildSingleSeriesData(metricHistory?.cpu), [metricHistory?.cpu]);
  const topProcesses = detailedMetrics?.cpuDetails?.topProcesses;
  const topCPUSecondsProcesses = detailedMetrics?.cpuDetails?.topCpuSecondsProcesses;
  const measuredCPUProcesses = topProcesses?.filter(hasMeasuredProcessCpu);
  const cpuDetails = detailedMetrics?.cpuDetails;
  const perCoreEntries = useMemo(
    () => Object.entries(cpuDetails?.perCoreUtilization ?? {}).sort(([a], [b]) => a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' })),
    [cpuDetails?.perCoreUtilization],
  );
  const historyStatus = metricHistoryChartStatus(metricHistory, Boolean(historyError), range.seconds);
  const thermalTemperature = cpuDetails?.thermalTemperatureCelsius;
  const thermalContext = thermalTemperature
    ? [
        thermalTemperature.provenance ? `Source · ${thermalTemperature.provenance}` : undefined,
        Number.isFinite(thermalTemperature.freshnessSeconds) && thermalTemperature.freshnessSeconds >= 0
          ? `Observed ${formatDurationSeconds(thermalTemperature.freshnessSeconds)} ago`
          : thermalTemperature.observedAt ? `Observed ${formatProtoTimestamp(thermalTemperature.observedAt)}` : undefined,
      ].filter((part): part is string => Boolean(part)).join(' · ')
    : '';
  const modeHistory = useMemo(() => mergeSeries(
    metricHistory?.cpuModeIowait, 'iowait', metricHistory?.cpuModeSteal, 'steal'
  ), [metricHistory?.cpuModeIowait, metricHistory?.cpuModeSteal]);
  const stallHistory = useMemo(() => mergeSeries(
    metricHistory?.cpuStallSome, 'some', metricHistory?.cpuStallFull, 'full'
  ), [metricHistory?.cpuStallSome, metricHistory?.cpuStallFull]);
  const processHistory = useMemo(() => mergeProcessHistory(
    metricHistory?.processTotalCount, metricHistory?.processZombieCount, metricHistory?.processHighThreadCount
  ), [metricHistory?.processTotalCount, metricHistory?.processZombieCount, metricHistory?.processHighThreadCount]);
  const showModeAndStallHistory = !platformInapplicableState(cpuDetails?.cpuPsiSomeAvg10?.state)
    || cpuDetails?.modeBreakdown?.steal !== undefined
    || cpuDetails?.modeBreakdown?.iowait !== undefined;
  const chartSeries = useMemo(
    () => [cpuChartData, ...(showModeAndStallHistory ? [modeHistory, stallHistory] : []), processHistory],
    [cpuChartData, modeHistory, stallHistory, processHistory, showModeAndStallHistory],
  );

  const subhead = detailedMetrics?.timestamp
    ? `Updated ${formatProtoTimestamp(detailedMetrics.timestamp)}`
    : undefined;

  return (
    <MetricDetailLayout
      layoutId="cpu"
      title="CPU"
      icon={<Cpu size={22} />}
      headline={cpuVerdict(cpuDetails, cpuUsage, cpuUsageIssue)}
      subhead={subhead}
      onBack={onBack}
      chartSeries={chartSeries}
      historyStatus={historyStatus}
    >
      <DetailSection key="usage-history" id="usage-history" placement="trend" initiallyOpen title="Usage history"><DetailInstrument label="CPU" value={cpuUsage}>
          <MetricLineChart
        status={historyStatus}

        seriesLabel="CPU"
        data={cpuChartData}
        lines={[{ dataKey: 'value', name: 'CPU Usage', color: 'var(--color-primary)' }]}
        unit="%"
        yDomain={[0, 100]}
        valueDomains={{ value: [0, 100] }}
        valueFormatter={value => `${value.toFixed(1)}%`}
      />
        </DetailInstrument></DetailSection>

      <DetailSection key="cpu-attribution" id="cpu-attribution" placement="summary" initiallyOpen title="Top CPU consumers"><div className="flex-col-gap-sm" data-testid="cpu-attribution-panel">
        <ProcessEvidenceList
          processes={measuredCPUProcesses}
          valueLabel="CPU %"
          valueAccessor={processCpuPercent}
          emptyMessage={detailedMetricsError && !detailedMetrics
            ? 'Process attribution unavailable.'
            : !detailedMetrics
              ? 'Loading process evidence…'
              : topProcesses?.length
                ? 'CPU ranking needs two process samples.'
                : 'No process readings in this snapshot.'}
        />
        <details>
          <summary className="card-subtitle">Cumulative CPU time</summary>
          <p className="card-subtitle">CPU-seconds accumulated during the sampling interval.</p>
          <ProcessEvidenceList processes={topCPUSecondsProcesses} valueLabel="CPU seconds" valueAccessor={processCpuSeconds} />
        </details>
        {!processUnavailableReason && <Link className="cpu-history-link" to="/history?period=day">Compare processes by hour →</Link>}
      </div></DetailSection>

      <DetailSection key="process-monitor" id="process-monitor" title="Process monitor"><SurfaceCard>
        <ProcessMonitor
          data={processMonitorData}
          error={processError?.error}
          unavailableReason={processUnavailableReason}
          isLoading={!processMonitorData && !processError && !processUnavailableReason}
          onRetry={onRetryProcesses}
        />
      </SurfaceCard></DetailSection>

      {showModeAndStallHistory && <DetailSection key="mode-history" id="mode-history" title="Mode and stall history"><div className="detail-grid detail-grid-lg">
        <SurfaceCard  data-testid="cpu-mode-chart">
          <h3 className="section-heading">Mode Breakdown History</h3>
          <MetricLineChart
            status={historyStatus}

            seriesLabel="CPU modes"
            data={modeHistory}
            lines={[
              { dataKey: 'iowait', name: 'I/O wait', color: 'var(--color-warning)' },
              { dataKey: 'steal', name: 'Steal', color: 'var(--color-danger)' }
            ]}
            unit="%"
            yDomain={[0, 100]}
            valueDomains={{ iowait: [0, 100], steal: [0, 100] }}
          />
        </SurfaceCard>
        <SurfaceCard  data-testid="cpu-stall-chart">
          <h3 className="section-heading">Stall History</h3>
          <MetricLineChart
            status={historyStatus}

            seriesLabel="CPU stall"
            data={stallHistory}
            lines={[
              { dataKey: 'some', name: 'Some', color: 'var(--color-warning)' },
              { dataKey: 'full', name: 'Full', color: 'var(--color-danger)' }
            ]}
            unit="%"
            yDomain={[0, 100]}
            valueDomains={{ some: [0, 100], full: [0, 100] }}
          />
        </SurfaceCard>
      </div></DetailSection>}

      <DetailSection key="process-count-history" id="process-count-history" title="Process count history"><SurfaceCard  data-testid="cpu-process-history">
        <h3 className="section-heading">Process snapshots</h3>
        <p className="card-subtitle">Counts per process snapshot. Gaps mark missing, unsupported, stale, or invalid observations.</p>
        <MetricLineChart
          status={historyStatus}

          seriesLabel="Process counts"
          data={processHistory}
          lines={[
            { dataKey: 'total', name: 'Total processes', color: 'var(--color-primary)' },
            { dataKey: 'zombies', name: 'Zombie processes', color: 'var(--color-danger)' },
            { dataKey: 'highThreads', name: 'High-thread processes', color: 'var(--color-warning)' }
          ]}
          unit=" processes"
          yDomain={[0, 'auto']}
          valueDomains={{ total: [0, Number.MAX_VALUE], zombies: [0, Number.MAX_VALUE], highThreads: [0, Number.MAX_VALUE] }}
          valueFormatter={value => `${Math.round(value)} processes`}
        />
      </SurfaceCard></DetailSection>

      <DetailSection key="mode-breakdown" id="mode-breakdown" title="Mode breakdown"><SurfaceCard className="flex-col-gap-md" data-testid="cpu-mode-breakdown">
        <div className="detail-grid detail-grid-md">
          {Object.entries(cpuDetails?.modeBreakdown ?? {}).map(([mode, value]) => (
            <DetailRow key={mode} label={mode} value={metricLabel(value, 'percent by mode')} />
          ))}
          {Object.keys(cpuDetails?.modeBreakdown ?? {}).length === 0 && <DetailRow label="Mode accounting" value="not yet sampled" />}
        </div>
      </SurfaceCard></DetailSection>

      <DetailSection key="stall-saturation" id="stall-saturation" title="Stall and saturation"><div className="detail-grid detail-grid-lg">
        <SurfaceCard className="flex-col-gap-sm" data-testid="cpu-stall-panel">
          <h3 className="section-heading">Stall Evidence</h3>
          {!platformInapplicableState(cpuDetails?.cpuPsiSomeAvg10?.state) && (
            <DetailRow label="CPU pressure some" value={metricLabel(cpuDetails?.cpuPsiSomeAvg10, 'percent')} />
          )}
          {!platformInapplicableState(cpuDetails?.cpuPsiFullAvg10?.state) && (
            <DetailRow label="CPU pressure full" value={metricLabel(cpuDetails?.cpuPsiFullAvg10, 'percent')} />
          )}
        </SurfaceCard>
        <SurfaceCard className="flex-col-gap-sm">
          <h3 className="section-heading">Saturation</h3>
          {!platformInapplicableState(cpuDetails?.runQueueDepth?.state) && (
            <DetailRow label="Run queue" value={metricLabel(cpuDetails?.runQueueDepth, 'processes')} />
          )}
          <DetailRow label="Normalized load 1m" value={metricLabel(cpuDetails?.normalizedLoad1, 'load/core')} />
          <DetailRow label="Normalized load 5m" value={metricLabel(cpuDetails?.normalizedLoad5, 'load/core')} />
        </SurfaceCard>
      </div></DetailSection>

      <DetailSection key="core-throttling" id="core-throttling" title="Core distribution and throttling"><div className="detail-grid detail-grid-lg">
        <SurfaceCard className="flex-col-gap-sm">
          <h3 className="section-heading">Per-Core Distribution</h3>
          {perCoreEntries.length > 0 ? (
            <div className="cpu-core-grid detail-grid detail-grid-sm" role="list" aria-label="Per-core CPU utilization">
              {perCoreEntries.map(([core, observation]) => {
                const observedPercent = measuredValueInUnit(observation, 'percent/core');
                const percent = observedPercent !== undefined && observedPercent >= 0 && observedPercent <= 100
                  ? observedPercent
                  : undefined;
                const invalidRange = observedPercent !== undefined && percent === undefined;
                const label = core.replace(/^cpu\s*/i, 'CPU ');
                return (
                  <div className="cpu-core-grid__cell card" key={core} role="listitem">
                    <div className="cpu-core-grid__reading"><span>{label}</span><strong title={invalidRange ? `Observed ${String(observedPercent)}%; expected 0–100%.` : undefined}>{invalidRange ? 'Invalid range' : percent === undefined ? metricLabel(observation, 'percent/core') : `${percent.toFixed(1)}%`}</strong></div>
                    {percent !== undefined && <Progress label={`${label} utilization`} value={percent} showValue={false} size="sm" />}
                  </div>
                );
              })}
            </div>
          ) : <DetailRow label="Per-core utilization" value="not yet sampled" />}
          <DetailRow label="Imbalance index" value={metricLabel(cpuDetails?.coreImbalanceIndex, 'percentage points')} />
        </SurfaceCard>
        <SurfaceCard className="flex-col-gap-sm">
          <h3 className="section-heading">Throttling & Derate</h3>
          <DetailRow label="Quota throttling" value={metricLabel(cpuDetails?.quotaThrottling, 'count and percent')} />
          <DetailRow label="Frequency derate" value={metricLabel(cpuDetails?.frequencyDerateRatio, 'ratio')} />
          <DetailRow label="Hottest host sensor" value={formatMetricValueLabel(thermalTemperature, { expectedUnit: 'celsius', suffix: ' °C' })} />
          {thermalContext && <div className="card-subtitle">{thermalContext}</div>}
          <DetailRow label="CPU throttle counter" value={metricLabel(cpuDetails?.thermalThrottleEvidence, 'count')} />
          <DetailRow label="Nearest thermal trip" value={metricLabel(cpuDetails?.thermalTripPointCelsius, 'celsius')} />
        </SurfaceCard>
      </div></DetailSection>


    </MetricDetailLayout>
  );
};

function mergeSeries<First extends string, Second extends string>(
  first: Array<{ timestamp: string; value: number }> | undefined,
  firstKey: First,
  second: Array<{ timestamp: string; value: number }> | undefined,
  secondKey: Second,
): Array<{ timestamp: string } & Partial<Record<First | Second, number>>> {
  type Point = { timestamp: string } & Partial<Record<First | Second, number>>;
  const merged = new Map<string, Point>();
  for (const point of first ?? []) {
    merged.set(point.timestamp, {
      ...merged.get(point.timestamp),
      timestamp: point.timestamp,
      [firstKey]: point.value,
    } as Point);
  }
  for (const point of second ?? []) {
    merged.set(point.timestamp, {
      ...merged.get(point.timestamp),
      timestamp: point.timestamp,
      [secondKey]: point.value,
    } as Point);
  }
  return [...merged.values()].sort((a, b) => a.timestamp.localeCompare(b.timestamp));
}

function mergeProcessHistory(
  total?: Array<{ timestamp: string; value: number | null; gapBefore?: boolean }>,
  zombies?: Array<{ timestamp: string; value: number | null; gapBefore?: boolean }>,
  highThreads?: Array<{ timestamp: string; value: number | null; gapBefore?: boolean }>
): Array<{ timestamp: string; total?: number | null; zombies?: number | null; highThreads?: number | null; gapBefore?: boolean }> {
  const merged = new Map<string, { timestamp: string; total?: number | null; zombies?: number | null; highThreads?: number | null; gapBefore?: boolean }>();
  const add = (points: typeof total, key: 'total' | 'zombies' | 'highThreads') => {
    for (const point of points ?? []) {
      const row = merged.get(point.timestamp) ?? { timestamp: point.timestamp };
      row[key] = point.value;
      row.gapBefore ||= point.gapBefore;
      merged.set(point.timestamp, row);
    }
  };
  add(total, 'total'); add(zombies, 'zombies'); add(highThreads, 'highThreads');
  return [...merged.values()].sort((a, b) => a.timestamp.localeCompare(b.timestamp));
}

const metricLabel = (metric: MetricValue | undefined, unit: string): string =>
  formatMetricValueLabel(metric, {
    expectedUnit: unit,
    decimals: 1,
    suffix: unit.includes('percent') ? '%' : unit === 'celsius' ? ' °C' : ` ${unit}`,
  });

const cpuVerdict = (details: DetailedMetrics['cpuDetails'] | undefined, usage: number | null, unavailableReason?: string): string => {
  const value = usage;
  if (value === null) return unavailableReason ?? 'Utilization not measured';
  const stealPercent = measuredValueInUnit(details?.modeBreakdown?.steal, 'percent by mode');
  if (stealPercent !== undefined && stealPercent > 5) return `${value.toFixed(1)}% utilization — hypervisor steal detected`;
  const cpuPsiSomeAvg10 = measuredValueInUnit(details?.cpuPsiSomeAvg10, 'percent');
  if (cpuPsiSomeAvg10 !== undefined && cpuPsiSomeAvg10 > 10) return `${value.toFixed(1)}% utilization — CPU work is stalled`;
  if (measuredValueInUnit(details?.quotaThrottling, 'count and percent') !== undefined) return `${value.toFixed(1)}% utilization — quota throttling observed`;
  const coreImbalanceIndex = measuredValueInUnit(details?.coreImbalanceIndex, 'percentage points');
  if (coreImbalanceIndex !== undefined && coreImbalanceIndex > 25) return `${value.toFixed(1)}% utilization — workload is imbalanced`;
  return `${value.toFixed(1)}% utilization`;
};
