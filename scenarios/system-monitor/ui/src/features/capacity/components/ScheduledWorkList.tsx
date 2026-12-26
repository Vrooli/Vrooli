import {
  describeNeeds,
  formatRunTime,
  formatWhen,
  holdLabel,
  parseInstant,
  type HostClock,
} from '../capacityFormat';
import type { CapacityQueue, DeferredJob } from '../types';
import './ScheduledWorkList.css';

interface ScheduledWorkListProps {
  queue: CapacityQueue | null;
  error: string | null;
  loading: boolean;
  clock?: HostClock;
}

const jobName = (job: { owner: string; command: string[] }): string => {
  const owner = job.owner.trim();
  if (owner) return owner;
  const command = job.command.join(' ').trim();
  if (!command) return 'unnamed job';
  return command.length > 38 ? `${command.slice(0, 37)}…` : command;
};

const waitWhen = (job: DeferredJob, clock?: HostClock): string => {
  const due = parseInstant(job.due);
  return due && due.getTime() > Date.now() ? ` · not before ${formatWhen(job.due, clock)}` : '';
};

/**
 * The work that is actually in the host queue right now, in one compact list.
 * Running jobs come first, then waiting jobs with the reason they are held.
 */
export const ScheduledWorkList = ({ queue, error, loading, clock }: ScheduledWorkListProps) => {
  const running = queue?.running ?? [];
  const waiting = queue?.waiting ?? [];
  const total = running.length + waiting.length;

  return (
    <section className="scheduled-work" aria-label="Scheduled work">
      <div className="scheduled-work__head">
        <h3>Scheduled work</h3>
        {queue && total > 0 && <span className="scheduled-work__count">{String(total)}</span>}
      </div>

      {error && (
        <p className="scheduled-work__error">
          {error} {queue ? 'Showing the last known queue.' : 'Queue status is unavailable.'}
        </p>
      )}

      {queue && total === 0 && <p className="scheduled-work__empty">Nothing queued right now.</p>}

      {total > 0 && (
        <ul className="scheduled-work__rows">
          {running.map(job => {
            const since = formatWhen(job.startedAt, clock);
            const expected = job.runSeconds > 0 ? ` · about ${formatRunTime(job.runSeconds)}` : '';
            return (
              <li key={job.id} className="scheduled-work__row" data-state="running">
                <span className="scheduled-work__dot" aria-hidden="true" />
                <div className="scheduled-work__main">
                  <strong title={job.command.join(' ') || job.owner}>{jobName(job)}</strong>
                  <span>
                    Running{since ? ` since ${since}` : ' now'} · {describeNeeds(job)}{expected}
                  </span>
                </div>
                <span className="scheduled-work__badge" data-state="running">Running</span>
              </li>
            );
          })}
          {waiting.map(job => (
            <li key={job.id} className="scheduled-work__row" data-state="waiting">
              <span className="scheduled-work__dot" aria-hidden="true" />
              <div className="scheduled-work__main">
                <strong title={job.command.join(' ') || job.owner}>{jobName(job)}</strong>
                <span>
                  {holdLabel(job.hold, job.state)}{waitWhen(job, clock)} · {describeNeeds(job)}
                </span>
              </div>
              <span className="scheduled-work__badge" data-state="waiting">Waiting</span>
            </li>
          ))}
        </ul>
      )}

      {!queue && loading && <p className="scheduled-work__empty">Reading the queue…</p>}
    </section>
  );
};
