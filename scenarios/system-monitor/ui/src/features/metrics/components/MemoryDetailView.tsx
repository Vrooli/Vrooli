import { DetailInstrument } from './DetailInstrument';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useMemo } from 'react';
import { MemoryStick } from 'lucide-react';

import { DetailRow } from '../../../shared/components/DetailRow';
import { formatBytes, formatProtoTimestamp } from '../../../shared/utils/formatters';
import type {
  MetricsResponse,
  DetailedMetrics,
  MetricHistory,
  MetricValue
} from '../../../types';
import { DetailSection, MetricDetailLayout, MetricLineChart } from './MetricDetailViews';
import { buildSingleSeriesData, combineFlowSeries, combineMemorySeries } from '../../../shared/utils/chartData';
import { ProcessEvidenceList } from './MetricRenderHelpers';
import { measuredValueInUnit, measuredUnitEvidenceIssue, measuredEvidenceIssue, memoryPressureEvidenceIssue, platformInapplicableState } from '../metricEvidence';
import { resolveMetricCardMeasurement } from '../metricCardModel';
import type { APIError } from '../../../types';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { metricHistoryChartStatus } from '../metricLineChartModel';
import { parseBuddyInfoDistribution } from '../buddyInfoModel';
import './MemoryDetailView.css';

export interface MemoryDetailViewProps {
  metrics: MetricsResponse | null;
  detailedMetrics: DetailedMetrics | null;
  metricHistory: MetricHistory | null;
  historyError?: APIError | null;
  onBack: () => void;
}

export const MemoryDetailView = ({ metrics, detailedMetrics, metricHistory, historyError, onBack }: MemoryDetailViewProps) => {
  const { range } = useTimeRange();
  const historyStatus = metricHistoryChartStatus(metricHistory, Boolean(historyError), range.seconds);
  const detailUsage = resolveMetricCardMeasurement({ type: 'memory', metric: detailedMetrics?.memoryDetails?.usageState });
  const overviewUsage = resolveMetricCardMeasurement({ type: 'memory', metric: metrics?.memory });
  const memoryUsage = detailUsage.resolvedValue ?? overviewUsage.resolvedValue;
  const memoryUsageIssue = memoryUsage === null
    ? [detailUsage.reason, overviewUsage.reason].find(reason => reason && reason !== 'No current reading available')
    : undefined;
  const memoryData = useMemo(
    () => combineMemorySeries(metricHistory?.memory, metricHistory?.swap),
    [metricHistory?.memory, metricHistory?.swap]
  );
  const swapFlowData = useMemo(() => combineFlowSeries([
    { key: 'swapLevel', points: metricHistory?.swap },
    { key: 'swapTraffic', points: metricHistory?.swapTraffic }
  ]), [metricHistory?.swap, metricHistory?.swapTraffic]);
  const memoryDetails = detailedMetrics?.memoryDetails;
  const majorFaultData = useMemo(
    () => buildSingleSeriesData(metricHistory?.majorFaults),
    [metricHistory?.majorFaults]
  );
  const fragmentationData = useMemo(() => combineFlowSeries([
    { key: 'fragmentation', points: metricHistory?.fragmentation }
  ]), [metricHistory?.fragmentation]);

  const kernel = memoryDetails?.kernelMemory;
  const kernelData = useMemo(() => combineFlowSeries([
    { key: 'slab', points: metricHistory?.kernelSlab },
    { key: 'reclaimable', points: metricHistory?.kernelReclaimable },
    { key: 'unreclaimable', points: metricHistory?.kernelUnreclaimable }
  ]), [metricHistory?.kernelSlab, metricHistory?.kernelReclaimable, metricHistory?.kernelUnreclaimable]);
  const hostTotal = measuredValueInUnit(kernel?.hostTotalBytes, 'bytes');
  const unreclaimable = measuredValueInUnit(kernel?.unreclaimableBytes, 'bytes');
  const unreclaimableShare = hostTotal !== undefined && hostTotal > 0 && unreclaimable !== undefined
    ? `${(unreclaimable / hostTotal * 100).toFixed(1)}% of physical RAM` : undefined;

  const swapUsage = memoryDetails?.swapUsage;
  const topProcesses = memoryDetails?.topProcesses;
  const topPagingProcesses = memoryDetails?.topPagingProcesses;
  const paging = memoryDetails?.paging;
  const fragmentation = memoryDetails?.fragmentation;
  const buddyInfoRows = parseBuddyInfoDistribution(fragmentation?.buddyinfo);
  const showFragmentation = measuredValueInUnit(fragmentation?.maxFreeOrder, 'order') !== undefined;
  const fragmentationUnavailableOnPlatform = platformInapplicableState(fragmentation?.maxFreeOrder?.state);
  const kernelSignals = [kernel?.slabBytes, kernel?.reclaimableBytes, kernel?.unreclaimableBytes, kernel?.hostTotalBytes];
  const showKernelMemory = kernelSignals.some(signal => signal && (
    signal.state?.case === 'measured'
    || signal.state?.case === 'notYetSampledReason'
    || signal.state?.case === 'failedError'
    || (signal.state?.case === 'unsupportedReason' && !platformInapplicableState(signal.state))
  ));
  const majorFaultsUnavailableOnPlatform = platformInapplicableState(paging?.majorFaultsPerSecond?.state);
  const chartSeries = useMemo(
    () => [memoryData, swapFlowData, ...(majorFaultsUnavailableOnPlatform ? [] : [majorFaultData]), ...(showKernelMemory ? [kernelData] : []), ...(showFragmentation ? [fragmentationData] : [])],
    [memoryData, swapFlowData, majorFaultData, majorFaultsUnavailableOnPlatform, kernelData, fragmentationData, showFragmentation, showKernelMemory],
  );
  const swapTraffic = measuredValueInUnit(paging?.swapTrafficPagesPerSecond, 'pages per second');
  const swapTrafficState = paging?.swapTrafficPagesPerSecond?.state;
  const pressure = memoryDetails?.memoryPressure;
  const pageFaultsPerSecond = measuredValueInUnit(paging?.pageFaultsPerSecond, 'faults per second');
  const pageInsPerSecond = measuredValueInUnit(pressure?.signals?.page_ins_per_second, 'pages per second');
  const compressionsPerSecond = measuredValueInUnit(pressure?.signals?.compressions_per_second, 'per second');
  const decompressionsPerSecond = measuredValueInUnit(pressure?.signals?.decompressions_per_second, 'per second');
  const hasPageActivity = [pageFaultsPerSecond, pageInsPerSecond, compressionsPerSecond, decompressionsPerSecond]
    .some(value => value !== undefined);
  const validPressureLevel = pressure && ['normal', 'elevated', 'critical', 'unknown'].includes(pressure.level);
  const pressureIssue = pressure && !validPressureLevel
    ? 'Pressure level is invalid'
    : memoryPressureEvidenceIssue(pressure);
  const pressureLevel = pressureIssue ? 'unknown' : pressure?.level || 'not measured';
  const pressureColor = pressureIssue ? undefined : pressure?.level === 'critical' ? 'var(--color-danger)'
    : pressure?.level === 'elevated' ? 'var(--color-warning)' : undefined;

  // Only the detail reading shares the collector snapshot with physical RAM.
  const gib = 1024 ** 3;
  const ramAmount = detailUsage.resolvedValue !== null && hostTotal !== undefined && hostTotal > 0
    ? `${(hostTotal / gib * detailUsage.resolvedValue / 100).toFixed(1)} / ${(hostTotal / gib).toFixed(1)} GiB`
    : undefined;
  const subhead = detailedMetrics?.timestamp
    ? `Updated ${formatProtoTimestamp(detailedMetrics.timestamp)}`
    : undefined;

  return (
    <MetricDetailLayout
      layoutId="memory"
      title="Memory"
      icon={<MemoryStick size={22} />}
      headline={<div className="memory-reading">
        <span>{memoryUsage === null ? memoryUsageIssue ?? 'Utilization not measured' : ramAmount ?? `${memoryUsage.toFixed(1)}% used`}</span>
        <details className="pressure-sources">
          <summary>Pressure <strong style={{ color: pressureColor }}>{pressureLevel}</strong></summary>
          <div className="pressure-evidence">
            <div role="status">{pressureIssue || pressure?.levelReason || 'Memory pressure has not been measured.'}</div>
            {pressure?.levelSource && <DetailRow label="Pressure source" value={pressure.levelSource} />}
            {pressure?.observedAt && <DetailRow label="Observed" value={formatProtoTimestamp(pressure.observedAt)} />}
            <DetailRow label="Swap in" value={pressureSignalLabel(pressure?.signals?.swap_in_bytes_per_second, 'MiB/s')} />
            <DetailRow label="Swap out" value={pressureSignalLabel(pressure?.signals?.swap_out_bytes_per_second, 'MiB/s')} />
            {!platformInapplicableState(pressure?.signals?.psi_some_avg60?.state) && (
              <DetailRow label="Memory stalls, some (60s)" value={pressureSignalLabel(pressure?.signals?.psi_some_avg60, '%')} />
            )}
            {!platformInapplicableState(pressure?.signals?.psi_full_avg60?.state) && (
              <DetailRow label="Memory stalls, full (60s)" value={pressureSignalLabel(pressure?.signals?.psi_full_avg60, '%')} />
            )}
          </div>
        </details>
      </div>}
      subhead={subhead}
      onBack={onBack}
      chartSeries={chartSeries}
      historyStatus={historyStatus}
    >
      <DetailSection key="memory-history" id="memory-history" placement="trend" initiallyOpen title="Memory and swap history"><DetailInstrument label="Memory" value={memoryUsage}>
          <MetricLineChart
        status={historyStatus}
        seriesLabel="memory"
        data={memoryData}
        lines={[
          { dataKey: 'memory', name: 'Memory Usage', color: 'var(--color-warning)' },
          { dataKey: 'swap', name: 'Swap Usage', color: 'var(--color-info)' }
        ]}
        unit="%"
        yDomain={[0, 100]}
        valueDomains={{ memory: [0, 100], swap: [0, 100] }}
        valueFormatter={value => `${value.toFixed(1)}%`}
      />
        </DetailInstrument></DetailSection>

      <DetailSection key="memory-consumers" id="memory-consumers" placement="summary" initiallyOpen title="Top memory consumers">
        <ProcessEvidenceList processes={topProcesses} valueLabel="Resident (MiB)" valueAccessor={process => process.memoryMb} />
        {Boolean(topProcesses?.length) && <small className="text-muted">Shared pages can appear in more than one process.</small>}
      </DetailSection>

      <DetailSection key="swap-flow" id="swap-flow" title="Swap flow"><SurfaceCard><MetricLineChart
        status={historyStatus}
        seriesLabel="swap level and traffic"
        data={swapFlowData}
        lines={[
          { dataKey: 'swapLevel', name: 'Swap level', color: 'var(--color-info)' },
          { dataKey: 'swapTraffic', name: 'Swap traffic', color: 'var(--color-warning)', yAxisId: 'right', valueFormatter: value => `${value.toFixed(1)} pages/s` }
        ]}
        unit="%"
        yDomain={[0, 100]}
        rightYAxisUnit=" pages/s"
        rightYAxisDomain={[0, 'auto']}
        valueDomains={{ swapLevel: [0, 100], swapTraffic: [0, Number.MAX_VALUE] }}
        valueFormatter={value => `${value.toFixed(1)}%`}
      /></SurfaceCard></DetailSection>

      {!majorFaultsUnavailableOnPlatform && <DetailSection key="major-faults" id="major-faults" title="Major faults"><SurfaceCard><MetricLineChart
        status={historyStatus}
        seriesLabel="major faults"
        data={majorFaultData}
        lines={[
          { dataKey: 'value', name: 'Major faults', color: 'var(--color-danger)' }
        ]}
        unit="/sec"
        yDomain={[1, 'auto']}
        valueDomains={{ value: [0, Number.MAX_VALUE] }}
        yAxisScale="log"
        valueFormatter={value => `${value.toFixed(1)}/sec`}
      /></SurfaceCard></DetailSection>}

      <DetailSection key="swap-activity" id="swap-activity" title="Swap activity"><div className="detail-grid detail-grid-lg gap-lg">
        <SurfaceCard className="flex-col-gap-sm">
          {swapUsage ? (
            <div className="detail-grid detail-grid-md">
              <DetailRow label="Swap Used" value={formatBytes(Number(swapUsage.used))} />
              <DetailRow label="Swap Total" value={formatBytes(Number(swapUsage.total))} />
              <DetailRow label="Utilization" value={`${swapUsage.percent.toFixed(1)}%`} valueColor="var(--color-warning)" />
            </div>
          ) : (
            <div className="text-muted">
              Swap metrics unavailable.
            </div>
          )}
          <div className="card-subtitle">
            Swap traffic: {swapTraffic === undefined
              ? (swapTrafficState?.case === 'measured'
                ? measuredUnitEvidenceIssue(paging?.swapTrafficPagesPerSecond, 'pages per second') ?? measuredEvidenceIssue(paging?.swapTrafficPagesPerSecond) ?? 'unavailable'
                : metricStateReason(swapTrafficState) ?? 'not yet sampled')
              : `${Number(swapTraffic).toFixed(1)} pages/sec`}
          </div>
          <details>
            <summary className="card-subtitle">How to read swap</summary>
            <p className="text-muted">Occupancy is memory held in swap. Traffic alone does not prove pressure or thrashing.</p>
          </details>
        </SurfaceCard>

        {hasPageActivity && <SurfaceCard className="flex-col-gap-sm">
          <h3 className="section-heading">Page activity</h3>
          <div className="detail-grid detail-grid-md">
            {pageFaultsPerSecond !== undefined && <DetailRow label="Page faults" value={`${pageFaultsPerSecond.toFixed(1)} /sec`} />}
            {pageInsPerSecond !== undefined && <DetailRow label="Page ins" value={`${pageInsPerSecond.toFixed(1)} pages/sec`} />}
            {compressionsPerSecond !== undefined && <DetailRow label="Pages compressed" value={`${compressionsPerSecond.toFixed(1)} /sec`} />}
            {decompressionsPerSecond !== undefined && <DetailRow label="Pages decompressed" value={`${decompressionsPerSecond.toFixed(1)} /sec`} />}
          </div>
          <div className="card-subtitle">Counters come from each host's native memory API. Page-ins count pages read from storage, which can include mapped-file reads.</div>
        </SurfaceCard>}

      </div></DetailSection>

      {showKernelMemory && <DetailSection key="kernel-memory" id="kernel-memory" title="Kernel memory"><SurfaceCard className="flex-col-gap-sm">
        <DetailRow label="Slab total" value={kernelBytesLabel(kernel?.slabBytes)} />
        <DetailRow label="Reclaimable slab" value={kernelBytesLabel(kernel?.reclaimableBytes)} />
        <DetailRow label="Unreclaimable slab" value={kernelBytesLabel(kernel?.unreclaimableBytes)} />
        {unreclaimableShare && <div className="card-subtitle">{unreclaimableShare}</div>}
        {kernel?.slabBytes?.observedAt && <DetailRow label="Kernel accounting observed" value={formatProtoTimestamp(kernel.slabBytes.observedAt)} />}
        <details>
          <summary className="card-subtitle">How to read slab</summary>
          <p className="text-muted">Slab growth alone is not a leak. Compare it with workload and pressure. Unreclaimable slab cannot be freed by dropping file caches.</p>
        </details>
        <MetricLineChart status={historyStatus}
          seriesLabel="kernel slab bytes" data={kernelData}
          lines={[
            { dataKey: 'slab', name: 'Slab total', color: 'var(--color-info)' },
            { dataKey: 'reclaimable', name: 'Reclaimable', color: 'var(--color-success)' },
            { dataKey: 'unreclaimable', name: 'Unreclaimable', color: 'var(--color-warning)' }
          ]}
          unit="bytes" valueDomains={{ slab: [0, Number.MAX_VALUE], reclaimable: [0, Number.MAX_VALUE], unreclaimable: [0, Number.MAX_VALUE] }} valueFormatter={value => formatBytes(value)}
        />
      </SurfaceCard></DetailSection>}

      {!fragmentationUnavailableOnPlatform && <DetailSection key="fragmentation" id="fragmentation" title="Memory fragmentation">
        {fragmentation && showFragmentation ? <SurfaceCard className="flex-col-gap-sm">
            <MetricLineChart
              status={historyStatus}
              seriesLabel="fragmentation"
              data={fragmentationData}
              lines={[{ dataKey: 'fragmentation', name: 'Max free order', color: 'var(--color-warning)' }]}
              unit="order"
              valueDomains={{ fragmentation: [0, Number.MAX_VALUE] }}
              valueFormatter={value => value.toFixed(0)}
            />
            <DetailRow label="Highest free order" value={String(measuredValueInUnit(fragmentation.maxFreeOrder, 'order'))} />
            {fragmentation.compactionFailureRatio?.state?.case && (
              <DetailRow label="Compaction failure ratio" value={compactionRatioLabel(fragmentation.compactionFailureRatio)} />
            )}
            {fragmentation.buddyinfo && (
              <details className="memory-buddyinfo min-w-0 text-secondary text-xs">
                <summary className="flex-row-center text-muted">Free blocks by order</summary>
                {buddyInfoRows ? (
                  <div className="memory-buddyinfo__table-wrap overflow-x-auto">
                    <table className="memory-buddyinfo__table data-table numeric-tabular">
                      <caption className="rcl-visually-hidden">Free block counts by NUMA node, memory zone, and allocation order</caption>
                      <thead><tr><th scope="col">Node · zone</th><th scope="col">Order</th><th scope="col">Block size</th><th scope="col">Free blocks</th></tr></thead>
                      <tbody>{buddyInfoRows.map(row => (
                        <tr key={`${row.zone}:${row.order}`}>
                          <th scope="row">{row.zone}</th>
                          <td>{row.order}</td>
                          <td>{row.blockSizeBytes <= BigInt(Number.MAX_SAFE_INTEGER)
                            ? formatBytes(Number(row.blockSizeBytes))
                            : `4 KiB × 2^${String(row.order)}`}</td>
                          <td>{row.freeBlocks.toLocaleString()}</td>
                        </tr>
                      ))}</tbody>
                    </table>
                  </div>
                ) : (
                  <p className="memory-buddyinfo__unavailable" role="status">Kernel block data unavailable.</p>
                )}
              </details>
            )}
        </SurfaceCard> : <div className="text-muted" role="status">
          {fragmentation?.maxFreeOrder?.state?.case === 'measured'
            ? measuredUnitEvidenceIssue(fragmentation.maxFreeOrder, 'order') ?? 'Fragmentation measurement is unavailable.'
            : metricStateReason(fragmentation?.maxFreeOrder?.state) ?? 'Fragmentation is not yet measured.'}
        </div>}
      </DetailSection>}

      <DetailSection key="paging-consumers" id="paging-consumers" title="Top paging consumers"><SurfaceCard className="flex-col-gap-md">
        <ProcessEvidenceList processes={topPagingProcesses} valueLabel="Major faults/sec" valueAccessor={process => process.majorFaultsPerSecond} />
      </SurfaceCard></DetailSection>
    </MetricDetailLayout>
  );
};

function kernelBytesLabel(signal: MetricValue | undefined): string {
  const value = measuredValueInUnit(signal, 'bytes');
  return value !== undefined ? formatBytes(value)
    : signal?.state?.case === 'measured' ? measuredUnitEvidenceIssue(signal, 'bytes') ?? measuredEvidenceIssue(signal) ?? 'unavailable'
    : metricStateReason(signal?.state) ?? 'not yet measured';
}

function pressureSignalLabel(signal: MetricValue | undefined, unit: 'MiB/s' | '%'): string {
  if (signal?.state?.case !== 'measured') {
    return metricStateReason(signal?.state) ?? 'not yet measured';
  }
  const expectedUnit = unit === 'MiB/s' ? 'bytes per second' : 'percent';
  const value = measuredValueInUnit(signal, expectedUnit);
  if (value === undefined) return measuredUnitEvidenceIssue(signal, expectedUnit) ?? measuredEvidenceIssue(signal) ?? 'unavailable';
  return unit === 'MiB/s' ? `${(value / (1024 * 1024)).toFixed(1)} MiB/s` : `${value.toFixed(2)}%`;
}

function compactionRatioLabel(signal: MetricValue): string {
  const value = measuredValueInUnit(signal, 'ratio');
  if (value !== undefined) return `${(value * 100).toFixed(1)}%`;
  if (signal.state?.case === 'measured') {
    return measuredUnitEvidenceIssue(signal, 'ratio') ?? measuredEvidenceIssue(signal) ?? 'unavailable';
  }
  return metricStateReason(signal.state) ?? 'not yet sampled';
}

function metricStateReason(state: MetricValue['state'] | undefined): string | undefined {
	if (!state) return undefined;
	if (state.case === 'unsupportedReason' || state.case === 'failedError' || state.case === 'staleReason' || state.case === 'notYetSampledReason') {
		return String(state.value ?? 'Metric unavailable.');
  }
  return undefined;
}
