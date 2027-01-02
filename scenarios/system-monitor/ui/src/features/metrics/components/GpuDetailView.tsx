import { DetailInstrument } from './DetailInstrument';
import { useMemo } from 'react';
import { CircuitBoard } from 'lucide-react';
import { timestampDate } from '@bufbuild/protobuf/wkt';

import { formatPercentage } from '../../../shared/utils/formatters';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import type {
  DetailedMetrics,
  MetricHistory,
  GPUMetrics,
  APIError
} from '../../../types';
import { DetailSection, MetricDetailLayout, MetricLineChart } from './MetricDetailViews';
import { buildSingleSeriesData } from '../../../shared/utils/chartData';
import { GpuDeviceCard } from './GpuDeviceCard';
import { measuredUnitEvidenceIssue, measuredValueInUnit } from '../metricEvidence';
import { formatProtoTimestamp } from '../../../shared/utils/formatters';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { metricHistoryChartStatus } from '../metricLineChartModel';

function gpuMetricIssue(metric: GPUMetrics['utilizationState'], unit: string, min: number, max = Number.MAX_VALUE): string | undefined {
  if (metric?.state?.case !== 'measured') return undefined;
  const evidenceIssue = measuredUnitEvidenceIssue(metric, unit);
  if (evidenceIssue === 'Measurement is stale') return `GPU observation is older than its ${metric.freshnessBudgetSeconds}-second freshness window`;
  if (evidenceIssue) return evidenceIssue;
  const value = metric.state.value;
  if (value < min || value > max) return `GPU value is outside the valid ${min}–${max} ${unit} range`;
  const observedAt = metric.observedAt ? timestampDate(metric.observedAt).getTime() : Number.NaN;
  const observedAge = (Date.now() - observedAt) / 1000;
  if (Math.abs(observedAge - metric.freshnessSeconds) > metric.freshnessBudgetSeconds / 2) {
    return 'GPU observation age conflicts with its timestamp';
  }
  return undefined;
}

export interface GpuDetailViewProps {
  detailedMetrics: DetailedMetrics | null;
  metricHistory: MetricHistory | null;
  historyError?: APIError | null;
  onBack: () => void;
}

export const GpuDetailView = ({ detailedMetrics, metricHistory, historyError, onBack }: GpuDetailViewProps) => {
  const { range } = useTimeRange();
  const historyStatus = metricHistoryChartStatus(metricHistory, Boolean(historyError), range.seconds);
  const gpuMetrics: GPUMetrics | null = detailedMetrics?.gpuDetails ?? null;
  const gpuHistory = useMemo(() => buildSingleSeriesData(metricHistory?.gpu), [metricHistory?.gpu]);
  const chartSeries = useMemo(() => [gpuHistory], [gpuHistory]);

  const utilizationIssue = gpuMetricIssue(gpuMetrics?.utilizationState, 'percent', 0, 100);
  const temperatureIssue = gpuMetricIssue(gpuMetrics?.temperatureState, 'celsius', 0);
  const memoryUsedIssue = gpuMetricIssue(gpuMetrics?.memoryUsedState, 'megabytes', 0);
  const memoryTotalIssue = gpuMetricIssue(gpuMetrics?.memoryTotalState, 'megabytes', 1);
  const deviceCount = gpuMetrics?.summary?.deviceCount ?? gpuMetrics?.devices.length;
  const inventoryIssue = gpuMetrics?.utilizationState?.state?.case === 'measured'
    && (deviceCount === undefined || deviceCount <= 0 || gpuMetrics.devices.length !== deviceCount)
    ? 'GPU device inventory does not match the aggregate utilization reading'
    : undefined;
  const currentUtilizationIssue = utilizationIssue || inventoryIssue;
  const utilization = currentUtilizationIssue ? undefined : measuredValueInUnit(gpuMetrics?.utilizationState, 'percent');
  const temperature = temperatureIssue ? undefined : measuredValueInUnit(gpuMetrics?.temperatureState, 'celsius');
  const memoryUsed = memoryUsedIssue ? undefined : measuredValueInUnit(gpuMetrics?.memoryUsedState, 'megabytes');
  const memoryTotal = memoryTotalIssue ? undefined : measuredValueInUnit(gpuMetrics?.memoryTotalState, 'megabytes');
  const memoryCapacityIssue = memoryUsed !== undefined && memoryTotal !== undefined && memoryUsed > memoryTotal
    ? 'GPU memory used exceeds the reported dedicated capacity'
    : undefined;
  const headline = utilization !== undefined
    ? `${utilization.toFixed(1)}% average${deviceCount === undefined ? '' : ` across ${deviceCount} ${deviceCount === 1 ? 'device' : 'devices'}`}`
    : gpuMetrics?.utilizationState?.state?.case === 'staleReason'
      ? 'GPU telemetry stale'
      : gpuMetrics?.utilizationState?.state?.case === 'unsupportedReason'
        ? 'GPU telemetry unsupported'
        : gpuMetrics?.utilizationState?.state?.case === 'failedError'
          ? 'GPU telemetry unavailable'
          : currentUtilizationIssue?.includes('freshness window')
            ? 'GPU telemetry stale'
            : currentUtilizationIssue
              ? 'GPU telemetry invalid'
              : 'Awaiting telemetry';

  const subheadParts: string[] = [];
  if (gpuMetrics?.driverVersion) {
    subheadParts.push(`Driver ${gpuMetrics.driverVersion}`);
  }
  if (gpuMetrics?.primaryModel) {
    subheadParts.push(gpuMetrics.primaryModel);
  }
  const utilizationEvidence = gpuMetrics?.utilizationState;

  return (
    <MetricDetailLayout
      layoutId="gpu"
      title="GPU"
      icon={<CircuitBoard size={18} />}
      chartSeries={chartSeries}
      historyStatus={historyStatus}
      headline={headline}
      subhead={subheadParts.length > 0 ? subheadParts.join(' \u2022 ') : undefined}
      onBack={onBack}
    >
      <DetailSection key="gpu-overview" id="gpu-overview" placement="trend" initiallyOpen title="GPU overview"><div className="flex-col-gap-lg">
        <DetailInstrument label="GPU" value={utilization}>
          <MetricLineChart
        status={historyStatus}
        seriesLabel="GPU"
          data={gpuHistory}
          lines={[{ dataKey: 'value', name: 'Utilization', color: 'var(--color-info)', strokeWidth: 2 }]}
          unit="%"
          yDomain={[0, 100]}
          valueDomains={{ value: [0, 100] }}
          valueFormatter={formatPercentage}
        />
        </DetailInstrument>

        <div className="card-subtitle" role="status">
          {utilization !== undefined
            ? `Average${deviceCount === undefined ? '' : ` across ${deviceCount} detected ${deviceCount === 1 ? 'device' : 'devices'}`} · ${utilizationEvidence?.provenance} · observed ${utilizationEvidence?.observedAt ? formatProtoTimestamp(utilizationEvidence.observedAt) : 'time unavailable'} · observation age ${utilizationEvidence?.freshnessSeconds.toFixed(1)}s`
            : currentUtilizationIssue || utilizationEvidence?.state?.value || 'GPU utilization source and freshness are unavailable.'}
        </div>
      </div></DetailSection>
      <DetailSection key="gpu-summary" id="gpu-summary" placement="summary" initiallyOpen title="Device readings"><div>
        {gpuMetrics ? (
          <div className="flex-col-gap-lg">
            {gpuMetrics.summary && (
            <div className="metric-grid-auto">
              {[{
                label: 'Devices',
                value: String(gpuMetrics.summary.deviceCount)
              }, {
                label: 'Average Utilization',
                value: utilization === undefined ? '—' : `${utilization.toFixed(1)}%`
              }, {
                label: 'Memory Used',
                value: memoryCapacityIssue || memoryUsed === undefined || memoryTotal === undefined
                  ? 'Unavailable'
                  : `${memoryUsed.toFixed(0)} / ${memoryTotal.toFixed(0)} MB`
              }, {
                label: 'Average Temperature',
                value: temperature === undefined ? 'Unavailable' : `${temperature.toFixed(1)}\u00B0C`
              }].map(stat => (
                <SurfaceCard key={stat.label} variant="inset" padding="compact" data-testid={`gpu-summary-${stat.label.toLowerCase().replaceAll(' ', '-')}`}>
                  <div className="detail-row-label mb-sm">
                    {stat.label}
                  </div>
                  <div className="text-bright text-lg font-semibold">
                    {stat.value}
                  </div>
                </SurfaceCard>
              ))}
            </div>
            )}

            {memoryCapacityIssue && <div className="warning-box" role="status">{memoryCapacityIssue}</div>}

            {gpuMetrics.errors && gpuMetrics.errors.length > 0 && (
              <div className="warning-box">
                {gpuMetrics.errors.join(' \u2022 ')}
              </div>
            )}

          </div>
        ) : (
          <div className="text-dim-sm">
            GPU metrics unavailable on this host.
          </div>
        )}
      </div></DetailSection>

      <DetailSection key="gpu-devices" id="gpu-devices" title="Per-device diagnostics"><div className="flex-col-gap-md">
        {gpuMetrics ? (
            <div className="flex-col-gap-md">
              {gpuMetrics.devices.length > 0 ? (
                gpuMetrics.devices.map(device => (
                  <GpuDeviceCard key={device.uuid || device.index} device={device} />
                ))
              ) : (
                <div className="text-dim-sm">
                  {gpuMetrics.utilizationState?.state?.case === 'measured'
                    ? 'GPU inventory is inconsistent with measured utilization.'
                    : 'No current per-device GPU readings are available.'}
                </div>
              )}
            </div>
        ) : (
          <div className="text-dim-sm">
            GPU metrics unavailable on this host.
          </div>
        )}
      </div></DetailSection>
    </MetricDetailLayout>
  );
};
