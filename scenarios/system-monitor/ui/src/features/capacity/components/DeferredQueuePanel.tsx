import { DescriptionList } from '@vrooli/react-component-library/DescriptionList/1';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import { StatusBadge, type StatusTone } from '@vrooli/react-component-library/StatusBadge/1';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { describeNeeds, formatRunTime, formatWhen, holdLabel, parseInstant, type HostClock } from '../capacityFormat';
import type { CapacityQueue, DeferredJob, FinishedJob } from '../types';
import './capacityMeaning.css';
import './DeferredQueuePanel.css';

interface DeferredQueuePanelProps {
  queue: CapacityQueue;
  /** The machine's clock, so start times match the week grid; the reader's until the usage record is read. */
  clock?: HostClock;
}

const jobName = (job: { owner: string; series: string }) => job.owner || 'unnamed work';

/**
 * "What is waiting, and why?" Each waiting job in plain words — what it is,
 * what it needs, what holds it, when it may start and its deadline — then what
 * runs now, then recently finished work with estimated against actual time.
 */
export const DeferredQueuePanel = ({ queue, clock }: DeferredQueuePanelProps) => {
  const nothing = queue.waiting.length === 0 && queue.running.length === 0;
  return (
    <SurfaceCard className="deferred-queue cap-meaning">
      {nothing ? (
        <div className="deferred-queue__empty">
          <p>Nothing is waiting. Heavy work that is not urgent lands here and starts when the machine is quiet.</p>
          <p>
            Send work here with <code>vrooli capacity defer -- &lt;command&gt;</code>, or from Model Forge with{' '}
            <code>jobs run --defer</code>.
          </p>
        </div>
      ) : (
        <ul className="deferred-queue__jobs">
          {queue.running.map(job => <RunningJob key={job.id} job={job} clock={clock} />)}
          {queue.waiting.map(job => <WaitingJob key={job.id} job={job} clock={clock} />)}
        </ul>
      )}

      {queue.finished.length > 0 && (
        <section className="deferred-queue__finished" aria-label="Recently finished">
          <h4 className="deferred-queue__subheading">Recently finished</h4>
          <ul className="deferred-queue__finished-list">
            {queue.finished.map(job => <FinishedRow key={job.id} job={job} clock={clock} />)}
          </ul>
        </section>
      )}
    </SurfaceCard>
  );
};

const JobHead = ({ job, badge, tone }: { job: Pick<DeferredJob, 'owner' | 'series'>; badge: string; tone: StatusTone }) => (
  <div className="deferred-job__head">
    <span className="deferred-job__owner" title={job.owner}>{jobName(job)}</span>
    {job.series && <span className="deferred-job__series" title={job.series}>{job.series}</span>}
    <StatusBadge tone={tone}>{badge}</StatusBadge>
  </div>
);

const CommandLine = ({ command }: { command: string[] }) =>
  command.length > 0 ? <code className="deferred-job__command" title={command.join(' ')}>{command.join(' ')}</code> : null;

const runText = (job: DeferredJob) => {
  if (!(job.runSeconds > 0)) return job.selfAdmits ? 'not estimated; the command sizes itself' : 'not estimated yet';
  return `about ${formatRunTime(job.runSeconds)}${job.measured ? ' (measured from its past runs)' : ' (as submitted)'}`;
};

const WaitingJob = ({ job, clock }: { job: DeferredJob; clock?: HostClock }) => {
  const due = parseInstant(job.due);
  const deadline = formatWhen(job.deadline, clock);
  const startsText = due && due.getTime() > Date.now() ? `not before ${formatWhen(job.due, clock)}` : 'as soon as the machine allows';
  const entries = [
    { term: 'Needs', description: describeNeeds(job) },
    { term: 'Runs', description: runText(job) },
    { term: 'Starts', description: startsText },
    { term: 'Deadline', description: deadline ? `${deadline}; close to it, the forecast stops holding it back` : 'none; it waits for a quiet stretch as long as it needs' },
  ];
  if (job.attempts > 0) entries.push({ term: 'Attempts', description: `${String(job.attempts)} of ${String(job.maxAttempts)}` });
  return (
    <li className="deferred-job">
      <JobHead job={job} badge="Waiting" tone="info" />
      <p className="deferred-job__status">
        <span className="cap-swatch" data-meaning="yields" aria-hidden="true" />
        <span>
          <strong>{holdLabel(job.hold, job.state)}</strong>
          {job.reason && job.reason !== job.hold && <span className="deferred-job__reason">: {job.reason}</span>}
        </span>
      </p>
      <DescriptionList appearance="plain" density="compact" entries={entries} />
      <CommandLine command={job.command} />
    </li>
  );
};

const RunningJob = ({ job, clock }: { job: DeferredJob; clock?: HostClock }) => {
  const since = formatWhen(job.startedAt, clock);
  return (
    <li className="deferred-job">
      <JobHead job={job} badge="Running" tone="info" />
      <DescriptionList appearance="plain" density="compact" entries={[
        { term: 'Started', description: since || 'just now' },
        { term: 'Expected', description: runText(job) },
        { term: 'Using', description: describeNeeds(job) },
      ]} />
      <CommandLine command={job.command} />
    </li>
  );
};

const FINISHED_TONE: Record<string, StatusTone> = { completed: 'success', failed: 'danger', canceled: 'neutral' };
const FINISHED_LABEL: Record<string, string> = { completed: 'Completed', failed: 'Failed', canceled: 'Canceled' };
/** A run more than a quarter over its estimate is worth a second look. */
const RAN_LONG_RATIO = 1.25;

const FinishedRow = ({ job, clock }: { job: FinishedJob; clock?: HostClock }) => {
  const when = formatWhen(job.completedAt, clock);
  const estimate = job.estimatedSeconds;
  const actual = job.actualSeconds;
  const comparable = job.ran && estimate > 0 && actual > 0;
  const longest = comparable ? Math.max(estimate, actual) : 0;
  const ranLong = comparable && actual > estimate * RAN_LONG_RATIO;
  return (
    <li className="finished-job">
      <JobHead job={job} badge={FINISHED_LABEL[job.state] ?? job.state} tone={FINISHED_TONE[job.state] ?? 'neutral'} />
      <p className="finished-job__meta">
        {when ? `Finished ${when}` : 'Finish time not recorded'}
        {job.state !== 'completed' && job.reason && <> · {job.reason}</>}
      </p>
      {comparable ? (
        <div className="finished-job__times">
          <span className="finished-job__label">Estimated</span>
          <Progress
            className="finished-job__progress finished-job__progress--estimate"
            value={estimate}
            max={longest}
            label={`Estimated ${formatRunTime(estimate)}`}
            showValue={false}
            size="sm"
          />
          <span className="finished-job__value cap-number">{formatRunTime(estimate)}</span>
          <span className="finished-job__label">Took</span>
          <Progress
            className="finished-job__progress"
            value={actual}
            max={longest}
            label={`Took ${formatRunTime(actual)}${ranLong ? ', ran long' : ''}`}
            showValue={false}
            size="sm"
            tone={ranLong ? 'warning' : 'accent'}
          />
          <span className="finished-job__value cap-number">{formatRunTime(actual)}{ranLong ? ' · ran long' : ''}</span>
        </div>
      ) : (
        <p className="finished-job__meta">{job.ran ? 'Run time was not recorded.' : 'It never ran.'}</p>
      )}
    </li>
  );
};
