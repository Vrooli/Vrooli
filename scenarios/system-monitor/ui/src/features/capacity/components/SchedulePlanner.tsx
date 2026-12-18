import { useEffect, useMemo, useRef, useState } from 'react';
import { Copy, FileCode } from 'lucide-react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { activeRemoteSubject } from '../../../shared/api/remoteSubject';
import { formatClock, formatWhen, type HostClock } from '../capacityFormat';
import {
  blankJob,
  buildSchedulePrompt,
  evaluateSchedule,
  formatHostInput,
  jobDisplayName,
  loadPlanJobs,
  savePlanJobs,
  type PlanJob,
  type ScheduleEvaluation,
} from '../scheduleModel';
import type {
  CapacityOverview,
  CapacityQueue,
  CapacityReconciliation,
  PoolUsage,
} from '../types';
import { useJobFits } from '../useJobFits';
import { CapacityInsights } from './CapacityInsights';
import { JobComposerDialog } from './JobComposerDialog';
import { ScheduledWorkList } from './ScheduledWorkList';
import { ScheduleBoard } from './ScheduleBoard';
import { ScheduleCompare, type MachineOptions } from './ScheduleCompare';
import { SchedulePromptDialog } from './SchedulePromptDialog';
import './SchedulePlanner.css';

export type { MachineOptions };

export interface SchedulePlannerProps extends MachineOptions {
  gpus: CapacityOverview['gpus'];
  pools?: PoolUsage[];
  observedAt?: string;
  clock?: HostClock;
  compareRequested?: number;
  refreshRequested?: number;
  queue?: CapacityQueue | null;
  queueError?: string | null;
  queueLoading?: boolean;
  overview?: CapacityOverview | null;
  reconciliation?: CapacityReconciliation | null;
  reconciliationError?: string | null;
  sensingAvailable?: boolean;
}

interface ComposerState {
  key: number;
  mode: 'add' | 'edit';
  job: PlanJob;
}

interface PendingMove {
  id: string;
  name: string;
  start: number;
  previous: PlanJob;
}

function buildSummary(evaluation: ScheduleEvaluation, clock?: HostClock): { headline: string; detail: string } {
  const placed = evaluation.items.filter(item => item.demand && item.forecastStatus !== 'invalid');
  if (evaluation.jobCount === 0) {
    return {
      headline: 'Plan your next jobs.',
      detail: 'Add a command and preview when it can run against this machine’s forecast. Nothing is reserved until an agent queues it.',
    };
  }
  if (placed.length === 0) {
    return {
      headline: 'Finish the job settings.',
      detail: 'Each job needs valid CPU, memory and duration values before it can appear on the timeline.',
    };
  }
  if (evaluation.conflicts > 0) {
    const first = evaluation.items.find(item => item.conflict)?.conflict;
    return {
      headline: `${String(evaluation.conflicts)} overlap${evaluation.conflicts === 1 ? '' : 's'} need${evaluation.conflicts === 1 ? 's' : ''} attention.`,
      detail: first
        ? `Two or more jobs forecast more demand than there is room for at ${formatClock(first.at, clock)}. Adjust a start time or resource request.`
        : 'Two jobs forecast more demand than there is room for. Adjust a start time or resource request.',
    };
  }
  const roomItems = placed.filter(item => item.forecastStatus === 'room');
  const tightItems = placed.filter(item => item.forecastStatus === 'tight');
  if (evaluation.nextStart !== undefined) {
    const nextWhen = formatWhen(new Date(evaluation.nextStart).toISOString(), clock);
    if (roomItems.length === placed.length && roomItems.length > 1) {
      return {
        headline: `${String(roomItems.length)} jobs fit the next 24 hours.`,
        detail: `Earliest opening ${nextWhen} for ${evaluation.nextJobName ?? 'your first job'}. Preview only — the queue rechecks before starting.`,
      };
    }
    if (roomItems.length === placed.length) {
      return {
        headline: `Next opening ${nextWhen}`,
        detail: `${evaluation.nextJobName ?? 'This job'} can start then. Preview only — the queue rechecks before starting.`,
      };
    }
    const other = tightItems.length > 0
      ? `${String(tightItems.length)} other job${tightItems.length === 1 ? '' : 's'} forecast tight.`
      : evaluation.unknownForecast ? 'Other jobs have an incomplete forecast.' : '';
    return {
      headline: `Next opening ${nextWhen}`,
      detail: `${evaluation.nextJobName ?? 'This job'} can start then.${roomItems.length > 1 ? ` ${String(roomItems.length)} jobs have room.` : ''}${other ? ` ${other}` : ''}`.trim(),
    };
  }
  const tightPinned = tightItems.find(item => item.pinned && item.start !== undefined);
  if (tightPinned?.start !== undefined) {
    return {
      headline: `Forecast is tight at ${formatWhen(new Date(tightPinned.start).toISOString(), clock)}.`,
      detail: 'Not enough room is forecast for the whole run at that start. Move it, reduce the request or compare a linked machine.',
    };
  }
  if (evaluation.unknownForecast) {
    return {
      headline: 'Forecast incomplete for the next 24 hours.',
      detail: 'The usage record has gaps for these hours. The queue will recheck when a job is submitted.',
    };
  }
  return {
    headline: 'No opening in the next 24 hours.',
    detail: 'Reduce the request, choose another start or compare a linked machine. The queue waits for room if you submit it anyway.',
  };
}

export function SchedulePlanner({
  gpus, pools = [], observedAt, clock, compareRequested = 0, refreshRequested = 0,
  queue = null, queueError = null, queueLoading = false,
  overview = null, reconciliation = null, reconciliationError = null, sensingAvailable = true,
  ...machineOptions
}: SchedulePlannerProps) {
  const [jobs, setJobs] = useState<PlanJob[]>(() => loadPlanJobs() ?? []);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [composer, setComposer] = useState<ComposerState | null>(null);
  const [pendingMove, setPendingMove] = useState<PendingMove | null>(null);
  const composerKey = useRef(0);
  const [compareOpen, setCompareOpen] = useState(false);
  const [compareFocusToken, setCompareFocusToken] = useState(0);
  const [promptOpen, setPromptOpen] = useState(false);
  const [copyStatus, setCopyStatus] = useState<'idle' | 'copied' | 'manual'>('idle');
  const compareSeen = useRef(0);
  const isRemote = Boolean(activeRemoteSubject()?.node);

  useEffect(() => { savePlanJobs(jobs); }, [jobs]);

  useEffect(() => {
    if (!compareRequested || compareRequested === compareSeen.current) return;
    compareSeen.current = compareRequested;
    setCompareOpen(true);
    setCompareFocusToken(value => value + 1);
  }, [compareRequested]);

  const tickKey = `${String(refreshRequested)}:${observedAt ?? ''}`;
  const fits = useJobFits(jobs, gpus, tickKey);
  const evaluation = useMemo(() => evaluateSchedule({ jobs, pools, observedAt, clock, fits, gpus }),
    [jobs, pools, observedAt, clock, fits, gpus]);
  const activeItem = evaluation.items.find(item => item.job.id === selectedId) ?? evaluation.items[0];
  const readyItems = evaluation.items.filter(item => item.handoffReady);
  const prompt = buildSchedulePrompt(readyItems, { clock });

  useEffect(() => { setCopyStatus('idle'); }, [prompt]);

  const handoffHint = jobs.length === 0
    ? ''
    : isRemote
      ? 'Read-only on this machine.'
      : copyStatus === 'manual'
        ? 'Clipboard unavailable — copy from the dialog.'
        : copyStatus === 'copied'
          ? 'Copied.'
          : prompt === ''
            ? 'Finish the job first.'
            : readyItems.length < evaluation.jobCount
              ? `Includes ${String(readyItems.length)} of ${String(evaluation.jobCount)} jobs.`
              : 'Ready for your agent.';

  async function copyPrompt() {
    if (!prompt || isRemote) return;
    try {
      await navigator.clipboard.writeText(prompt);
      setCopyStatus('copied');
    } catch {
      setCopyStatus('manual');
      setPromptOpen(true);
    }
  }

  function openComposer(mode: 'add' | 'edit', job: PlanJob) {
    composerKey.current += 1;
    setComposer({ key: composerKey.current, mode, job });
    setPendingMove(null);
    setCopyStatus('idle');
  }

  function openNew() {
    openComposer('add', blankJob());
  }

  function openEdit(id: string) {
    const existing = jobs.find(job => job.id === id);
    if (!existing) return;
    setSelectedId(id);
    openComposer('edit', { ...existing });
  }

  function saveComposer(job: PlanJob) {
    setJobs(current => composer?.mode === 'edit' && current.some(item => item.id === job.id)
      ? current.map(item => item.id === job.id ? job : item)
      : [...current, job]);
    setSelectedId(job.id);
    setComposer(null);
    setCopyStatus('idle');
  }

  function removeComposer(id: string) {
    setJobs(current => current.filter(job => job.id !== id));
    if (selectedId === id) setSelectedId(null);
    if (pendingMove?.id === id) setPendingMove(null);
    setComposer(null);
    setCopyStatus('idle');
  }

  function moveJob(id: string, startMs: number) {
    const current = jobs.find(job => job.id === id);
    if (!current) return;
    const previous = { ...current };
    const next: PlanJob = { ...current, timing: 'after', after: formatHostInput(startMs, clock) };
    setJobs(list => list.map(job => job.id === id ? next : job));
    setSelectedId(id);
    setPendingMove({ id, name: jobDisplayName(current), start: startMs, previous });
    setCopyStatus('idle');
  }

  function undoMove() {
    if (!pendingMove) return;
    setJobs(list => list.map(job => job.id === pendingMove.id ? pendingMove.previous : job));
    setPendingMove(null);
    setCopyStatus('idle');
  }

  const summary = buildSummary(evaluation, clock);

  return <div className="schedule-planner capacity-planner" id="schedule-plan" data-testid="schedule-planner">
    <SurfaceCard className="schedule-stage capacity-planner__stage" data-testid="schedule-stage">
      <ScheduleBoard pools={pools} observedAt={observedAt} clock={clock} items={evaluation.items}
        activeItemId={activeItem?.job.id ?? null} onSelectJob={openEdit} onMoveJob={moveJob}
        onAdd={() => { openNew(); }}
        summary={jobs.length > 0 ? summary.headline : undefined}
        activeSlot={<ScheduledWorkList queue={queue} error={queueError} loading={queueLoading} clock={clock} />} />

      {jobs.length > 0 && <div className="capacity-planner__handoff">
        <ActionButton variant="secondary" icon={<Copy size={15} />} disabled={isRemote || prompt === ''} onClick={() => { void copyPrompt(); }}>
          Copy agent prompt
        </ActionButton>
        <ActionButton variant="ghost" icon={<FileCode size={15} />} disabled={isRemote || prompt === ''} onClick={() => { setPromptOpen(true); }}>
          Preview prompt
        </ActionButton>
        {handoffHint && <span className={`capacity-planner__hint${copyStatus === 'copied' ? ' capacity-planner__hint--good' : ''}`} role="status">{handoffHint}</span>}
      </div>}

      {pendingMove && <div className="schedule-move-bar" role="status">
        <span>Moved <strong>{pendingMove.name}</strong> to <strong>{formatWhen(new Date(pendingMove.start).toISOString(), clock)}</strong>.</span>
        <div className="schedule-move-bar__actions">
          <ActionButton type="button" variant="secondary" onClick={undoMove}>Undo</ActionButton>
          <ActionButton type="button" variant="primary" onClick={() => { setPendingMove(null); }}>Confirm</ActionButton>
        </div>
      </div>}
    </SurfaceCard>

    <CapacityInsights overview={overview} reconciliation={reconciliation} reconciliationError={reconciliationError}
      sensingAvailable={sensingAvailable} pools={pools} gpus={gpus} clock={clock} />

    {compareOpen && <ScheduleCompare item={activeItem} clock={clock} focusToken={compareFocusToken} {...machineOptions} />}

    {composer && <JobComposerDialog key={composer.key} open={true} mode={composer.mode} initialJob={composer.job}
      planJobs={jobs} planFits={fits} gpus={gpus} pools={pools} observedAt={observedAt} clock={clock}
      onOpenChange={openState => { if (!openState) setComposer(null); }}
      onSave={saveComposer} onRemove={removeComposer}
      {...(machineOptions.onRentCompute ? { onRent: machineOptions.onRentCompute } : {})} />}

    <SchedulePromptDialog open={promptOpen} onOpenChange={setPromptOpen} prompt={prompt} />
  </div>;
}
