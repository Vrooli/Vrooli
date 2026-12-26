import { ArrowRight, ChevronRight } from 'lucide-react';
import { Alert } from '@vrooli/react-component-library/Alert/1';
import { StatusBadge, type StatusTone } from '@vrooli/react-component-library/StatusBadge/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { ActionButton } from '../../../shared/components/ActionButton';
import {
  describeNeeds,
  formatRunTime,
  formatWhen,
  holdLabel,
  type HostClock,
} from '../capacityFormat';
import type { CapacityQueue, FinishedJob } from '../types';
import './RunHistoryPanel.css';

interface RunHistoryPanelProps {
  queue?: CapacityQueue;
  error?: string | null;
  clock?: HostClock;
  loading?: boolean;
  onRetry?: () => void;
  onShowWindow?: () => void;
}

const stateTone: Record<string, StatusTone> = { completed: 'success', failed: 'danger', canceled: 'neutral' };
const stateLabel: Record<string, string> = { completed: 'Completed', failed: 'Failed', canceled: 'Canceled' };

const jobName = (job: { owner: string; series: string; id: string }) => job.series || job.owner || job.id || 'unnamed work';

function isComparable(job: FinishedJob): boolean {
  return job.ran && job.estimatedSeconds > 0 && job.actualSeconds > 0;
}

function durationText(seconds: number): string {
  return seconds > 0 ? formatRunTime(seconds) : '0s';
}

function deltaText(job: FinishedJob): string {
  if (!isComparable(job)) return '';
  const delta = Math.round(job.actualSeconds - job.estimatedSeconds);
  if (delta === 0) return 'On estimate';
  return `${delta > 0 ? '+' : '−'}${durationText(Math.abs(delta))} ${delta > 0 ? 'over' : 'under'}`;
}

function durationMinutes(seconds: number): string {
  if (!(seconds > 0)) return '0 min';
  return seconds >= 60 ? `${String(Math.round(seconds / 60))} min` : formatRunTime(seconds);
}

/**
 * "How good were our estimates?" Completed jobs compared with their planned
 * duration. Early finishes and late ones are both shown; a job with no plan is
 * called unplanned rather than counted as an accurate estimate.
 */
export function RunHistoryPanel({ queue, error, clock, loading, onRetry, onShowWindow }: RunHistoryPanelProps) {
  if (error && !queue) {
    return <Alert
      tone="danger"
      title="Queue unavailable"
      description={`${error} This page cannot compare estimates with completed runs.`}
      actions={onRetry ? <ActionButton type="button" onClick={onRetry}>Retry queue read</ActionButton> : undefined}
    />;
  }
  if (!queue && loading) {
    return <SurfaceCard className="run-history"><p className="run-history__empty" role="status">Loading run history…</p></SurfaceCard>;
  }
  if (!queue) {
    return <SurfaceCard className="run-history"><p className="run-history__empty">No queue record is available yet.</p></SurfaceCard>;
  }

  const finished = queue.finished ?? [];
  const comparable = finished.filter(isComparable);
  const unplanned = finished.filter(job => job.ran && job.estimatedSeconds <= 0);
  const estimatedTotal = comparable.reduce((sum, job) => sum + job.estimatedSeconds, 0);
  const actualTotal = comparable.reduce((sum, job) => sum + job.actualSeconds, 0);
  const missTotal = comparable.reduce((sum, job) => sum + Math.abs(job.actualSeconds - job.estimatedSeconds), 0);
  const worst = Math.max(1, ...finished.map(job => Math.max(job.estimatedSeconds, job.actualSeconds)));
  const waiting = queue.waiting ?? [];
  const running = queue.running ?? [];
  const firstWaiting = waiting[0];

  return <>
    <SurfaceCard className="run-history">
      <div className="run-history__head">
        <h2>Estimate accuracy</h2>
        <span className="text-dim-sm">{finished.length ? `${String(finished.length)} finished ${finished.length === 1 ? 'run' : 'runs'}` : 'No finished runs'}</span>
      </div>
      {finished.length > 0 ? <>
        <div className="run-history__summary" aria-label="Estimate totals">
          <span><i data-kind="estimate" />Estimated <b>{durationText(estimatedTotal)}</b></span>
          <span><i data-kind="actual" />Actual <b>{durationText(actualTotal)}</b></span>
          <span><i data-kind="unplanned" />Unplanned <b>{String(unplanned.length)} {unplanned.length === 1 ? 'run' : 'runs'}</b></span>
        </div>
        <p className="run-history__note">
          {comparable.length > 0
            ? `Across ${String(comparable.length)} planned ${comparable.length === 1 ? 'job' : 'jobs'}, individual misses total ${durationText(missTotal)}. Early finishes can hide late ones in the total.`
            : 'No finished run has both an estimate and a recorded duration yet.'}
        </p>
        <ul className="run-history__list">
          {finished.map(job => {
            const comparableJob = isComparable(job);
            const estimated = Math.max(0, job.estimatedSeconds);
            const actual = Math.max(0, job.actualSeconds);
            const name = jobName(job);
            const estimateWidth = comparableJob ? `${String((estimated / worst) * 100)}%` : '0%';
            const actualWidth = job.ran && actual > 0 ? `${String((actual / worst) * 100)}%` : '0%';
            const deltas = deltaText(job);
            return <li key={job.id} className="run-history__row">
              <div className="run-history__identity">
                <strong>{name}</strong>
                <small>
                  {job.owner && job.owner !== name ? `${job.owner} · ` : ''}
                  {formatWhen(job.completedAt, clock) ? `Finished ${formatWhen(job.completedAt, clock)}` : 'Finish time not recorded'}
                  {estimated > 0 ? ` · ${durationMinutes(estimated)} planned` : ' · No estimate'}
                </small>
                {job.reason && job.state !== 'completed' && <small>{job.reason}</small>}
              </div>
              <div className="run-history__bars" role="img" aria-label={
                comparableJob
                  ? `${name}: planned ${formatRunTime(estimated)}, took ${formatRunTime(actual)}`
                  : estimated > 0
                    ? `${name}: planned ${formatRunTime(estimated)}, actual duration not recorded`
                    : `${name}: ran without an estimate for ${formatRunTime(actual)}`
              }>
                {comparableJob || estimated > 0 ? <>
                  <span className="run-history__bar run-history__bar--estimate"><i style={{ inlineSize: estimateWidth }} /></span>
                  <span className="run-history__bar run-history__bar--actual"><i style={{ inlineSize: actualWidth }} /></span>
                </> : <span className="run-history__unplanned-dot" aria-hidden="true" />}
              </div>
              <div className="run-history__values">
                <strong>{job.ran ? durationText(actual) : 'Never ran'}</strong>
                <small>{comparableJob ? deltas : estimated <= 0 && job.ran ? 'Unplanned' : job.ran ? 'Actual not recorded' : 'No run'}</small>
              </div>
              <div className="run-history__side">
                <StatusBadge tone={stateTone[job.state] ?? 'neutral'}>{stateLabel[job.state] ?? job.state}</StatusBadge>
                <ChevronRight size={16} aria-hidden="true" />
              </div>
            </li>;
          })}
        </ul>
      </> : <p className="run-history__empty">
        No finished jobs are recorded yet. Completed deferred work and its planned duration will appear here.
      </p>}
    </SurfaceCard>

    <SurfaceCard className="run-history run-history--deferred">
      <div className="run-history__head">
        <h2>Deferred work</h2>
        <span className="text-dim-sm">{waiting.length} waiting · {running.length} running</span>
      </div>
      {firstWaiting ? <>
        <div className="run-history__waiting">
          <span className="cap-swatch" data-meaning="yields" aria-hidden="true" />
          <strong>{jobName(firstWaiting)}</strong>
          <span>· {holdLabel(firstWaiting.hold, firstWaiting.state)}</span>
        </div>
        {firstWaiting.reason && <p className="run-history__note">{firstWaiting.reason}</p>}
        <p className="run-history__note">
          Needs {describeNeeds(firstWaiting)}. The broker sets the start time from the forecast; nothing is reserved until admission.
        </p>
        {onShowWindow && <ActionButton type="button" variant="secondary" onClick={onShowWindow}>
          Show window <ArrowRight size={15} aria-hidden="true" />
        </ActionButton>}
      </> : <>
        <p className="run-history__empty">
          Nothing is waiting. Heavy work that is not urgent lands here and starts when the machine is quiet.
        </p>
        {onShowWindow && <ActionButton type="button" variant="secondary" onClick={onShowWindow}>
          Plan a job <ArrowRight size={15} aria-hidden="true" />
        </ActionButton>}
      </>}
    </SurfaceCard>
  </>;
}
