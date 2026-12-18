import { useMemo, useState } from 'react';
import { Server, Trash2 } from 'lucide-react';
import {
  DialogBody, DialogContent, DialogFooter, DialogHeader, DialogRoot, DialogTitle,
} from '@vrooli/react-component-library/Dialog/1';
import { ActionButton } from '../../../shared/components/ActionButton';
import {
  formatClock,
  formatWhen,
  poolKind,
  type HostClock,
} from '../capacityFormat';
import {
  HOUR_MS,
  evaluateSchedule,
  forecastStatusLabel,
  formatHostInput,
  nowStatusLabel,
  statusTimeText,
  validateJob,
  type EvaluatedJob,
  type JobDemand,
  type JobFitState,
  type JobIssue,
  type PlanJob,
  type RepeatRule,
} from '../scheduleModel';
import type { CapacityOverview, PoolUsage } from '../types';
import { useJobFits } from '../useJobFits';
import { MemoryHeadroom } from './MemoryHeadroom';
import { ScheduleBoard } from './ScheduleBoard';
import './SchedulePlanner.css';

export interface JobComposerDialogProps {
  open: boolean;
  mode: 'add' | 'edit';
  initialJob: PlanJob;
  planJobs: PlanJob[];
  planFits: Record<string, JobFitState>;
  gpus: CapacityOverview['gpus'];
  pools: PoolUsage[];
  observedAt?: string;
  clock?: HostClock;
  onOpenChange: (open: boolean) => void;
  onSave: (job: PlanJob) => void;
  onRemove?: (id: string) => void;
  onRent?: (demand: JobDemand) => void;
}

const repeatOptions: { value: RepeatRule; label: string }[] = [
  { value: 'once', label: 'Once' },
  { value: 'daily', label: 'Daily' },
  { value: 'weekdays', label: 'Weekdays' },
  { value: 'weekly', label: 'Weekly' },
];

function repeatText(item: EvaluatedJob, clock?: HostClock): string {
  if (item.job.repeat === 'once') return '';
  const at = item.start;
  if (at === undefined) return 'The first opening sets the repeat time.';
  const cadence = item.job.repeat === 'daily'
    ? `Repeats every day at ${formatClock(at, clock)}.`
    : item.job.repeat === 'weekdays'
      ? `Repeats each weekday at ${formatClock(at, clock)}.`
      : `Repeats every week on ${formatWhen(new Date(at).toISOString(), clock)}.`;
  const runs = item.nextOccurrences.slice(0, 3)
    .map(run => formatWhen(new Date(run).toISOString(), clock))
    .join(' · ');
  return runs ? `${cadence} Next runs: ${runs}.` : cadence;
}

export function JobComposerDialog({
  open, mode, initialJob, planJobs, planFits, gpus, pools, observedAt, clock, onOpenChange, onSave, onRemove, onRent,
}: JobComposerDialogProps) {
  const [draft, setDraft] = useState<PlanJob>(() => ({ ...initialJob }));
  const requested = useMemo(() => [draft], [draft]);
  const draftFits = useJobFits(requested, gpus, observedAt ?? '');
  const validated = validateJob(draft, gpus);
  const plan = useMemo(() => mode === 'edit' && planJobs.some(job => job.id === draft.id)
    ? planJobs.map(job => job.id === draft.id ? draft : job)
    : [...planJobs, draft], [mode, planJobs, draft]);
  const items = useMemo(() => evaluateSchedule({
    jobs: plan, pools, observedAt, clock, fits: { ...planFits, ...draftFits }, gpus,
  }).items, [plan, pools, observedAt, clock, planFits, draftFits, gpus]);
  const item = items.find(candidate => candidate.job.id === draft.id) ?? items[0];
  const issueFor = (field: JobIssue['field']) => validated.issues.find(issue => issue.field === field)?.message;
  const memoryPool = pools.find(pool => poolKind(pool.resourceKind || pool.pool) === 'ram');
  const occurrences = item?.occurrences.map(occurrence => ({
    start: new Date(occurrence.start).toISOString(),
    end: new Date(occurrence.end).toISOString(),
  })) ?? [];
  const firstRun = occurrences[0];
  const nextHour = Math.ceil(Date.now() / HOUR_MS) * HOUR_MS;
  const gpuOptions = gpus.map(gpu => <option key={gpu.index} value={gpu.index}>{String(gpu.index)} · {gpu.name}</option>);
  const showAlternatives = Boolean(item?.demand) && (item?.forecastStatus === 'no-opening' || item?.forecastStatus === 'tight' || item?.forecastStatus === 'conflict' || item?.nowStatus === 'shortage');
  const statusLine = item ? statusTimeText(item, clock) : 'Finish the fields to preview this job.';
  const blocking = !validated.handoffReady
    ? (!draft.command.trim() ? 'Add a command to continue.' : validated.issues[0]?.message ?? 'Check the job settings.')
    : null;

  function patch(change: Partial<PlanJob>) {
    setDraft(current => ({ ...current, ...change }));
  }

  function save() {
    onSave({ ...draft, name: draft.name.trim(), command: draft.command.trim() });
  }

  return <DialogRoot open={open} onOpenChange={onOpenChange} fullScreenMobile contentClassName="system-monitor-modal schedule-composer-modal">
    <DialogContent>
      <DialogHeader onClose={() => { onOpenChange(false); }}>
        <DialogTitle>{mode === 'add' ? 'Plan a job' : 'Edit job'}</DialogTitle>
      </DialogHeader>
      <DialogBody className="composer-body">
        <div className="composer-grid">
          <div className="composer-form" onKeyDown={event => {
            if (event.key !== 'Enter' || !(event.target instanceof HTMLInputElement) || event.target.type === 'checkbox') return;
            if (!validated.handoffReady) return;
            event.preventDefault();
            save();
          }}>
            <label className="schedule-field composer-command">
              <span>Command to run</span>
              <input type="text" aria-label="Command to run" autoFocus name="command" maxLength={4000}
                autoComplete="off" spellCheck={false} placeholder="e.g. npm run build"
                value={draft.command} onChange={event => { patch({ command: event.currentTarget.value }); }} />
            </label>

            <div className="composer-resource-row">
              <label className="schedule-field">
                <span>CPU cores</span>
                <input type="number" aria-label="CPU cores" name="cpuCores" inputMode="decimal" min="0.001" max="2147483" step="0.5"
                  value={draft.cpuCores} onChange={event => { patch({ cpuCores: event.currentTarget.value }); }}
                  aria-invalid={issueFor('cpuCores') ? true : undefined} />
              </label>
              <label className="schedule-field">
                <span>RAM (GiB)</span>
                <input type="number" aria-label="RAM (GiB)" name="ramGib" inputMode="decimal" min="0.001" max="2097151" step="1"
                  value={draft.ramGib} onChange={event => { patch({ ramGib: event.currentTarget.value }); }}
                  aria-invalid={issueFor('ramGib') ? true : undefined} />
              </label>
              <label className="schedule-field">
                <span>Minutes</span>
                <input type="number" aria-label="Minutes" name="durationMinutes" inputMode="numeric" min="1" max="1440" step="1"
                  value={draft.durationMinutes} onChange={event => { patch({ durationMinutes: event.currentTarget.value }); }}
                  aria-invalid={issueFor('durationMinutes') ? true : undefined} />
              </label>
            </div>
            {(issueFor('cpuCores') || issueFor('ramGib') || issueFor('durationMinutes')) && <div className="composer-errors" role="alert">
              {[issueFor('cpuCores'), issueFor('ramGib'), issueFor('durationMinutes')].filter(Boolean).map(message => <small key={message} className="schedule-field__error">{message}</small>)}
            </div>}

            <div className="composer-tools-row">
              <div className="composer-quick-presets" role="group" aria-label="Duration presets">
                <span>Duration</span>
                {[30, 60, 120, 240].map(minutes => <button key={minutes} type="button"
                  aria-pressed={draft.durationMinutes === String(minutes)}
                  onClick={() => { patch({ durationMinutes: String(minutes) }); }}>
                  {minutes < 60 ? `${String(minutes)}m` : `${String(minutes / 60)} hr${minutes === 60 ? '' : 's'}`}
                </button>)}
              </div>
              {gpus.length > 0 && draft.gpuIndex === undefined && <button type="button" className="composer-gpu-toggle"
                onClick={() => { const first = gpus[0]; if (first) patch({ gpuIndex: first.index }); }}>+ Add GPU</button>}
            </div>

            {draft.gpuIndex !== undefined && <div className="composer-gpu-row">
              <label className="schedule-field">
                <span>GPU</span>
                <select aria-label="GPU (optional)" name="gpuIndex"
                  value={String(draft.gpuIndex)}
                  onChange={event => {
                    const value = event.currentTarget.value;
                    if (!value) patch({ gpuIndex: undefined, vramGib: '' });
                    else patch({ gpuIndex: Number(value) });
                  }}
                  aria-invalid={issueFor('gpuIndex') ? true : undefined}>
                  {!gpus.some(gpu => gpu.index === draft.gpuIndex) && (
                    <option value={draft.gpuIndex}>GPU {draft.gpuIndex} unavailable</option>
                  )}
                  {gpuOptions}
                  <option value="">Remove GPU</option>
                </select>
                {issueFor('gpuIndex') && <small className="schedule-field__error" role="alert">{issueFor('gpuIndex')}</small>}
              </label>
              <label className="schedule-field">
                <span>GPU memory (GiB)</span>
                <input type="number" aria-label="GPU memory (GiB)" name="vramGib" inputMode="decimal" min="0.001" max="2097151" step="1"
                  placeholder="e.g. 8" value={draft.vramGib}
                  onChange={event => { patch({ vramGib: event.currentTarget.value }); }}
                  aria-invalid={issueFor('vramGib') ? true : undefined} />
                {issueFor('vramGib') && <small className="schedule-field__error" role="alert">{issueFor('vramGib')}</small>}
              </label>
            </div>}

            <div className="composer-timing-row">
              <label className="schedule-field">
                <span>Start</span>
                <select aria-label="Start timing" name="timing" value={draft.timing}
                  onChange={event => {
                    const value = event.currentTarget.value;
                    if (value === 'after') patch({ timing: 'after', after: draft.after || formatHostInput(nextHour, clock) });
                    else patch({ timing: 'opening' });
                  }}>
                  <option value="opening">Next opening</option>
                  <option value="after">Start after…</option>
                </select>
              </label>
              <label className="schedule-field">
                <span>Repeat</span>
                <select aria-label="Repeat" name="repeat" value={draft.repeat}
                  onChange={event => {
                    const value = event.currentTarget.value;
                    if (value === 'once' || value === 'daily' || value === 'weekdays' || value === 'weekly') patch({ repeat: value });
                  }}>
                  {repeatOptions.map(option => <option key={option.value} value={option.value}>{option.label}</option>)}
                </select>
              </label>
            </div>

            {draft.timing === 'after' && <label className="schedule-field composer-after">
              <span>Start after (machine time)</span>
              <input type="datetime-local" aria-label="Start after (machine time)" name="after" value={draft.after}
                onChange={event => { patch({ after: event.currentTarget.value }); }}
                aria-invalid={issueFor('after') ? true : undefined} />
              {issueFor('after') && <small className="schedule-field__error" role="alert">{issueFor('after')}</small>}
            </label>}

            <div className="composer-notes">
              {draft.timing === 'opening' && <p className="composer-help">Starts at the first forecast hour with room; the queue rechecks before starting.</p>}
              {draft.repeat !== 'once' && item && <p className="composer-help">{repeatText(item, clock)}</p>}
            </div>

            <details className="composer-advanced">
              <summary>More options</summary>
              <div className="composer-advanced__grid">
                <label className="schedule-field composer-advanced__wide">
                  <span>Name (optional)</span>
                  <input type="text" aria-label="Job name" name="name" maxLength={120} autoComplete="off"
                    placeholder="Defaults to the command" value={draft.name}
                    onChange={event => { patch({ name: event.currentTarget.value }); }} />
                </label>
                <label className="schedule-field">
                  <span>Owner</span>
                  <input type="text" aria-label="Owner" name="owner" placeholder="Defaults to the job name" value={draft.owner}
                    onChange={event => { patch({ owner: event.currentTarget.value }); }} />
                </label>
                <label className="schedule-field">
                  <span>Series</span>
                  <input type="text" aria-label="Series" name="series" placeholder="Groups repeated runs" value={draft.series}
                    onChange={event => { patch({ series: event.currentTarget.value }); }} />
                </label>
                <label className="schedule-field">
                  <span>Tier</span>
                  <select aria-label="Tier" name="tier" value={draft.tier} onChange={event => {
                    const value = event.currentTarget.value;
                    if (value === 'batch' || value === 'service' || value === 'interactive') patch({ tier: value });
                  }}>
                    <option value="batch">Batch (background)</option>
                    <option value="service">Service</option>
                    <option value="interactive">Interactive</option>
                  </select>
                </label>
                <label className="schedule-field">
                  <span>Finish before (machine time)</span>
                  <input type="datetime-local" aria-label="Finish before (machine time)" name="deadline" value={draft.deadline}
                    onChange={event => { patch({ deadline: event.currentTarget.value }); }}
                    aria-invalid={issueFor('deadline') ? true : undefined} />
                  {issueFor('deadline') && <small className="schedule-field__error" role="alert">{issueFor('deadline')}</small>}
                </label>
                <label className="schedule-field composer-advanced__wide">
                  <span>Working directory</span>
                  <input type="text" aria-label="Working directory" name="workdir" placeholder="Optional path on the machine"
                    value={draft.workdir} onChange={event => { patch({ workdir: event.currentTarget.value }); }} />
                </label>
                <label className="schedule-field composer-advanced__wide">
                  <span>Environment</span>
                  <input type="text" aria-label="Environment" name="env" placeholder="KEY=value, OTHER=value2" value={draft.env}
                    onChange={event => { patch({ env: event.currentTarget.value }); }}
                    aria-invalid={issueFor('env') ? true : undefined} />
                  {issueFor('env') && <small className="schedule-field__error" role="alert">{issueFor('env')}</small>}
                </label>
                <label className="composer-check composer-advanced__wide">
                  <input type="checkbox" aria-label="Only start when capacity is already free" name="noReclaim"
                    checked={draft.noReclaim} onChange={event => { patch({ noReclaim: event.currentTarget.checked }); }} />
                  <span>Only start when capacity is already free (recommended)</span>
                </label>
              </div>
            </details>
          </div>

          <aside className="composer-preview" aria-label="Live preview">
            <div className="composer-preview__head">
              <span className="schedule-eyebrow">Live preview</span>
              {item && <div className="composer-preview__pills">
                <span className="composer-pill" data-tone={item.forecastStatus === 'room' ? 'good' : item.forecastStatus === 'tight' || item.forecastStatus === 'conflict' || item.forecastStatus === 'no-opening' ? 'warn' : 'muted'}>
                  {forecastStatusLabel(item.forecastStatus)}
                </span>
                {item.demand && <span className="composer-pill" data-tone={item.nowStatus === 'fits' ? 'good' : item.nowStatus === 'shortage' ? 'warn' : 'muted'}>
                  {nowStatusLabel(item.nowStatus)}
                </span>}
              </div>}
            </div>
            {item && <ScheduleBoard compact pools={pools} observedAt={observedAt} clock={clock}
              items={[item]} activeItemId={item.job.id} />}
            {item?.fit.status === 'error' && <p className="composer-repeat">Live check failed: {item.fit.message}</p>}
            {showAlternatives && item?.demand && <div className="composer-preview__actions">
              {onRent && <ActionButton type="button" variant="secondary" icon={<Server size={15} />}
                onClick={() => { if (item?.demand) onRent(item.demand); }}>Review rental prices</ActionButton>}
            </div>}
            <p className="composer-preview__note">Preview only — nothing is reserved until the queue starts it.</p>
            {memoryPool && item?.demand && <details className="composer-forecast">
              <summary>Memory forecast &amp; saved comparison</summary>
              <MemoryHeadroom pool={memoryPool} ram={draft.ramGib} observedAt={observedAt}
                {...(firstRun ? { run: firstRun } : {})}
                {...(occurrences.length > 0 ? { windows: occurrences } : {})} />
            </details>}
          </aside>
        </div>
      </DialogBody>
      <DialogFooter className="composer-footer">
        <div className="composer-footer__left">
          {mode === 'edit' && onRemove && <ActionButton type="button" variant="ghost" className="composer-remove"
            icon={<Trash2 size={15} />} onClick={() => { onRemove(draft.id); }}>Remove job</ActionButton>}
        </div>
        <div className="composer-footer__right">
          <span className="composer-footer__status" role="status">{blocking ?? statusLine}</span>
          <ActionButton type="button" variant="secondary" onClick={() => { onOpenChange(false); }}>Cancel</ActionButton>
          <ActionButton type="button" variant="primary" disabled={!validated.handoffReady} onClick={save}>
            {mode === 'add' ? 'Add to plan' : 'Save changes'}
          </ActionButton>
        </div>
      </DialogFooter>
    </DialogContent>
  </DialogRoot>;
}
