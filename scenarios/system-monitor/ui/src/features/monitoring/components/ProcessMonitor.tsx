import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { MetricValue, ProcessMonitorData, ProcessInfo } from '../../../types';
import { formatDurationSeconds, formatTimeLabel } from '../../../shared/utils/formatters';
import { ProcessAlertItem } from './ProcessAlertItem';
import { ActionButton } from '../../../shared/components/ActionButton';
import { measuredEvidenceIssue, measuredUnitEvidenceIssue, measuredValueInUnit } from '../../metrics/metricEvidence';
import { PROCESS_SCAN_MAX_AGE_MS } from '../processFreshness';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import './monitoring.css';


interface ProcessMonitorProps {
  data: ProcessMonitorData | null;
  error?: string;
  unavailableReason?: string | null;
  isLoading?: boolean;
  onRetry?: () => void;
}

function measuredCount(value?: MetricValue, expectedUnit = 'processes'): number | undefined {
  const state = value?.state;
  if (state?.case !== 'measured') return undefined;
  if (!Number.isSafeInteger(state.value) || state.value < 0 || measuredValueInUnit(value, expectedUnit) === undefined) return undefined;
  return state.value;
}

function countStateLabel(value?: MetricValue, expectedUnit = 'processes'): string {
  const state = value?.state;
  if (!state) return 'No count state was returned.';
  if (state.case === 'unsupportedReason') return `Unavailable: ${state.value}`;
  if (state.case === 'failedError') return `Collection failed: ${state.value}`;
  if (state.case === 'staleReason') return `Last count is stale: ${state.value}`;
  if (state.case === 'notYetSampledReason') return `Not sampled: ${state.value}`;
  if (state.case === 'measured') {
    if (measuredValueInUnit(value, expectedUnit) !== undefined) return 'Measured in the latest process scan.';
    return measuredUnitEvidenceIssue(value, expectedUnit) ?? measuredEvidenceIssue(value) ?? 'Process count is invalid.';
  }
  return 'Count state is invalid.';
}

function observedDate(data: ProcessMonitorData): Date | null {
  try {
    const timestamp = data.timestamp
      ?? data.processHealth?.totalProcessCount?.observedAt
      ?? data.processHealth?.zombieCount?.observedAt
      ?? data.processHealth?.highThreadProcessCount?.observedAt
      ?? data.processHealth?.leakCandidateCount?.observedAt;
    if (!timestamp) return null;
    const date = timestampDate(timestamp);
    return Number.isFinite(date.getTime()) ? date : null;
  } catch {
    return null;
  }
}

export const ProcessMonitor = ({
  data,
  error,
  unavailableReason,
  isLoading = false,
  onRetry,
}: ProcessMonitorProps) => {
  const measuredAt = data ? observedDate(data) : null;
  const ageMs = measuredAt ? Date.now() - measuredAt.getTime() : null;
  const countEvidence = [data?.processHealth?.totalProcessCount, data?.processHealth?.zombieCount, data?.processHealth?.highThreadProcessCount, data?.processHealth?.leakCandidateCount];
  const hasCountEvidence = countEvidence.some(value => measuredCount(value) !== undefined || Boolean(value?.observedAt));
  const hasProcessEvidence = Boolean(data && (data.processHealth?.zombieProcesses?.length
    || data.processHealth?.highThreadCount?.length || data.processHealth?.leakCandidates?.length || data.resourceMatrix?.length));
  const noObservation = Boolean(data && ageMs === null && !hasCountEvidence && !hasProcessEvidence);
  const invalidTime = Boolean(data && !noObservation && (ageMs === null || ageMs < 0));
  const stale = ageMs !== null && ageMs > PROCESS_SCAN_MAX_AGE_MS;
  const snapshotUsable = Boolean(data && (noObservation || (!invalidTime && !stale)));
  const totalMetric = data?.processHealth?.totalProcessCount;
  const zombieMetric = data?.processHealth?.zombieCount;
  const leakMetric = data?.processHealth?.leakCandidateCount;
  const totalCount = snapshotUsable ? measuredCount(totalMetric, 'processes') : undefined;
  const highThreadCount = snapshotUsable ? measuredCount(data?.processHealth?.highThreadProcessCount, 'processes') : undefined;
  const zombieCount = snapshotUsable ? measuredCount(zombieMetric, 'processes') : undefined;
  const leakCount = snapshotUsable ? measuredCount(leakMetric, 'processes') : undefined;
  const hasMeasuredSnapshot = [totalCount, highThreadCount, zombieCount, leakCount].some(value => value !== undefined);
  const zombieTone = zombieCount === undefined ? 'text-muted' : zombieCount > 0 ? 'text-error' : 'text-success';
  const zombieProcesses = snapshotUsable ? data?.processHealth?.zombieProcesses ?? [] : [];
  const highThreadProcesses = snapshotUsable && highThreadCount !== undefined ? data?.processHealth?.highThreadCount ?? [] : [];
  const leakCandidates = snapshotUsable ? data?.processHealth?.leakCandidates ?? [] : [];
  const provenance = totalMetric?.provenance || zombieMetric?.provenance || leakMetric?.provenance || 'source unavailable';
  const missingScanMessage = unavailableReason
    || (error && `Process scan unavailable: ${error}`)
    || (isLoading && 'Collecting a process scan…')
    || 'No process scan has been received.';

  return (
    <div className="process-monitor-content">
      {!data ? (
        <div className="process-empty-state" role={error ? 'alert' : 'status'}>
          <p>{missingScanMessage}</p>
          {error && onRetry && <ActionButton type="button" onClick={onRetry}>Retry process scan</ActionButton>}
        </div>
      ) : invalidTime ? (
        <div className="process-empty-state" role="alert">
          <p>Process data is withheld because its scan time is missing, invalid, or in the future.</p>
          {onRetry && <ActionButton type="button" onClick={onRetry}>Retry process scan</ActionButton>}
        </div>
      ) : stale ? (
        <div className="process-empty-state" role="status">
          <p>Process data is stale. The last scan was {formatDurationSeconds((ageMs ?? 0) / 1000)} ago; counts and process rows are hidden.</p>
          {error && <p>Refresh failed: {error}</p>}
          {onRetry && <ActionButton type="button" onClick={onRetry}>Retry process scan</ActionButton>}
        </div>
      ) : (
        <>
          <p className="process-termination-notice" role="note">
            Process termination controls are not available in this build.
          </p>
          {noObservation
            ? <p className="process-empty-state" role="status">No measured process snapshot is available. Counts below retain their collector state and reason.</p>
            : <p className="process-observation-context">
              Source · {provenance} · {hasMeasuredSnapshot ? 'Observed' : 'Checked'} {formatTimeLabel(measuredAt?.toISOString() ?? '')} · {formatDurationSeconds((ageMs ?? 0) / 1000)} ago
            </p>}
          {error && <Alert tone="warning" title="Refresh failed" description={`${error}. The last received scan remains visible.`} />}
          <div className="monitor-grid">
            <div className="monitor-section">
              <h3 className="monitor-section-heading">Process Health</h3>
              <div className="health-stats">
                <div className="stat-item">
                  <span className="stat-label">Total Processes</span>
                  <span className="stat-value text-accent">{totalCount?.toLocaleString() ?? '—'}</span>
                  {totalCount === undefined && <span className="stat-help" role="status">{countStateLabel(totalMetric, 'processes')}</span>}
                </div>
                <div className="stat-item process-health-stat">
                  <span className="stat-label">Zombie Processes</span>
                  <span className={`stat-value ${zombieTone}`} aria-label="Zombie process count">{zombieCount?.toLocaleString() ?? '—'}</span>
                  <span className="stat-help" role={zombieCount === undefined ? 'status' : undefined}>
                    {zombieCount === undefined ? countStateLabel(zombieMetric, 'processes')
                      : zombieCount > 0 && zombieProcesses.length === 0 ? 'Zombie details were not returned for this count.'
                        : zombieCount > 0 ? `Showing up to ${zombieProcesses.length} process names.`
                          : 'No zombie processes in this scan.'}
                  </span>
                </div>
              </div>
              {!data.processHealth && <p className="text-muted" role="status">Process health is unavailable; no health summary was returned.</p>}
              {zombieProcesses.slice(0, 5).map((process: ProcessInfo) => (
                <ProcessAlertItem key={process.pid} pid={process.pid} name={process.name} variant="zombie" />
              ))}
            </div>

            <div className="monitor-section">
              <h3 className="monitor-section-heading">High Thread Count</h3>
              {highThreadCount === undefined
                ? <p className="text-muted" role="status">{countStateLabel(data?.processHealth?.highThreadProcessCount, 'processes')}</p>
                : highThreadCount === 0
                  ? <p className="text-muted">No processes exceeded the 20-thread review threshold in this scan.</p>
                  : highThreadProcesses.length === 0
                    ? <p className="text-muted">{highThreadCount} process(es) exceeded the threshold; details were not returned.</p>
                    : <div className="thread-list">{highThreadProcesses.slice(0, 5).map((process: ProcessInfo) => (
                  <ProcessAlertItem key={process.pid} pid={process.pid} name={process.name} variant="high_thread" detail={`${process.threads} threads`} />
                ))}</div>}
            </div>

            <div className="monitor-section">
              <h3 className="monitor-section-heading">Resource Leak Candidates</h3>
              {leakCount === undefined
                ? <p className="text-muted" role="status">{countStateLabel(leakMetric, 'processes')}</p>
                : leakCount === 0
                  ? <p className="text-muted">No candidates were reported in this scan.</p>
                  : leakCandidates.length === 0
                    ? <p className="text-muted">{leakCount} candidate(s) reported; process details were not returned.</p>
                    : <div className="leak-list">{leakCandidates.slice(0, 5).map((process: ProcessInfo) => (
                      <ProcessAlertItem key={process.pid} pid={process.pid} name={process.name} variant="leak_candidate" detail={`${process.memoryMb.toFixed(0)} MB`} />
                    ))}</div>}
            </div>
          </div>
        </>
      )}
    </div>
  );
};
