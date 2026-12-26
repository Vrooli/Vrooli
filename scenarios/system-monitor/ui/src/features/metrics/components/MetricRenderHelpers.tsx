import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import type { DiskInfo, MetricValue } from '../../../types';
import { DetailRow } from '../../../shared/components/DetailRow';
import { formatBytes } from '../../../shared/utils/formatters';
import { diskUsageEvidenceIssue } from '../metricEvidence';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import './DiskProgress.css';
import './MetricRenderHelpers.css';

// ── Render Helpers ─────────────────────────────────────────────────────────

export const buildDiskUsageCard = (
  diskUsage?: DiskInfo,
  options?: { title?: string; subtitle?: string }
) => {
  const evidenceIssue = diskUsageEvidenceIssue(diskUsage);
  if (!diskUsage || diskUsage.status !== 'measured' || evidenceIssue) {
    return (
      <SurfaceCard className="p-lg">
        <h3 className="section-heading">{options?.title ?? 'Disk Utilization'}</h3>
        <div className="text-muted">
          {diskUsage?.reason ? `Disk usage unavailable: ${diskUsage.reason}` : evidenceIssue ?? 'Disk usage metrics are unavailable.'}
        </div>
      </SurfaceCard>
    );
  }

  return (
    <SurfaceCard className="flex-col-gap-md p-lg">
      <div>
        <h3 className="section-heading">{options?.title ?? 'Disk Utilization'}</h3>
        {options?.subtitle && <div className="card-subtitle">{options.subtitle}</div>}
      </div>
      <Progress
        className="disk-usage-meter"
        label="Disk utilization"
        value={diskUsage.percent}
        showValue={false}
        size="md"
      />
      <div className="detail-grid detail-grid-md">
        <DetailRow label="Used" value={formatBytes(Number(diskUsage.used))} />
        <DetailRow label="Available to write" value={diskUsage.available === undefined ? 'Unavailable' : formatBytes(Number(diskUsage.available))} />
        <DetailRow label="Capacity" value={formatBytes(Number(diskUsage.total))} />
        <DetailRow label="Utilization" value={`${diskUsage.percent.toFixed(1)}%`} />
      </div>
    </SurfaceCard>
  );
};

type ProcessRow = { name: string; pid: number; cpuPercent?: number; memoryMb?: number; majorFaultsPerSecond?: number; cpuSeconds?: number; cpuSecondsState?: MetricValue };

export const hasMeasuredProcessCpu = (process: ProcessRow): boolean => process.cpuSecondsState?.state?.case === 'measured';

const nonnegativeFinite = (value?: number): number | undefined =>
  typeof value === 'number' && Number.isFinite(value) && value >= 0 ? value : undefined;

export const processCpuPercent = (process: ProcessRow): number | undefined =>
  hasMeasuredProcessCpu(process) ? nonnegativeFinite(process.cpuPercent) : undefined;

export const processCpuSeconds = (process: ProcessRow): number | undefined =>
  hasMeasuredProcessCpu(process) ? nonnegativeFinite(process.cpuSeconds) : undefined;

export const ProcessEvidenceList = ({
  processes, valueLabel, valueAccessor, emptyMessage = 'No process data available yet.',
}: {
  processes: ProcessRow[] | undefined;
  valueLabel: string;
  valueAccessor: (process: ProcessRow) => number | undefined;
  emptyMessage?: string;
}) => {
  if (!processes || processes.length === 0) {
    return (
      <div className="text-muted" role="status">{emptyMessage}</div>
    );
  }

  return <div className="process-evidence">
    <div className="process-evidence__header text-muted text-xs" aria-hidden="true"><span>Process</span><span>{valueLabel}</span></div>
    <ol className="process-evidence-list" aria-label={`Top processes by ${valueLabel}`}>
      {processes.slice(0, 10).map((process, index) => {
      const value = valueAccessor(process);
      return <li className="process-evidence-list__row items-center gap-md" key={`${process.name}-${process.pid}`}>
        <span className="process-evidence-list__rank text-muted numeric-tabular" aria-hidden="true">{index + 1}</span>
        <span className="process-evidence-list__identity min-w-0"><strong className="truncate">{process.name}</strong><span className="text-muted text-xs">PID {process.pid}</span></span>
        <span className="process-evidence-list__value numeric-tabular">{value !== undefined ? value.toFixed(1) : '—'}</span>
      </li>;
      })}
    </ol>
  </div>;
};
