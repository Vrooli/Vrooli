import { useEffect, useRef, useState } from 'react';
import { ActionButton } from '../../../shared/components/ActionButton';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { revealInMain } from '../../../shared/dom/appShellScroll';
import { settleRequestWithDeadline } from '../../../shared/asyncRequest';
import type { Machine } from '../../../types';
import { checkRemoteJobFit } from '../api';
import { formatClock, type HostClock } from '../capacityFormat';
import { demandKey, type EvaluatedJob, type JobDemand, type JobFitResult } from '../scheduleModel';
import './SchedulePlanner.css';

export interface MachineOptions {
  onRentCompute?: (demand: JobDemand) => void;
  machines?: Machine[];
  discovery?: 'loading' | 'ready' | 'error';
  refreshMachines?: () => void;
  linkMachine?: () => void;
}

interface Comparison {
  binding: string;
  result: JobFitResult;
}

interface ScheduleCompareProps extends MachineOptions {
  item?: EvaluatedJob;
  clock?: HostClock;
  focusToken: number;
}

function measuredShortage(result: JobFitResult): boolean {
  return result.decisions.some(decision => decision.verdict !== 'grant' && decision.refusal !== 'unsensed');
}

export function ScheduleCompare({
  item, clock, machines = [], discovery = 'ready', refreshMachines: refresh, linkMachine, focusToken,
}: ScheduleCompareProps) {
  const demand = item?.demand;
  const linked = discovery === 'ready' ? machines.filter(machine => machine.id) : [];
  const [id, selectId] = useState('');
  const target = linked.find(machine => machine.id === id);
  const [comparison, setComparison] = useState<Comparison>();
  const [state, setState] = useState<'idle' | 'pending' | 'failed'>('idle');
  const active = useRef<AbortController | undefined>(undefined);
  const selectRef = useRef<HTMLSelectElement>(null);
  const demandSignature = demand ? demandKey(demand) : '';

  useEffect(() => () => { active.current?.abort(); }, []);

  useEffect(() => {
    active.current?.abort();
    active.current = undefined;
    setComparison(undefined);
    setState('idle');
  }, [target?.comparison_binding, demandSignature]);

  useEffect(() => {
    if (!focusToken) return;
    const element = selectRef.current;
    if (!element) return;
    revealInMain(element, 'center');
    element.focus({ preventScroll: true });
  }, [focusToken]);

  const remote = comparison && target?.comparison_binding === comparison.binding && comparison.result.nodeId === id
    ? comparison.result : undefined;

  async function check() {
    if (!demand || !target?.comparison_binding) return;
    active.current?.abort();
    const controller = new AbortController();
    active.current = controller;
    const binding = target.comparison_binding;
    setState('pending');
    setComparison(undefined);
    const outcome = await settleRequestWithDeadline(controller, signal => checkRemoteJobFit(target.id, binding, demand, signal));
    if (active.current !== controller || outcome.status === 'aborted') return;
    if (outcome.status === 'fulfilled') {
      setComparison({ binding, result: outcome.value });
      setState('idle');
    } else {
      setState('failed');
    }
  }

  return <SurfaceCard className="schedule-compare" data-testid="schedule-compare">
    <header className="schedule-compare__head">
      <div>
        <span className="schedule-eyebrow">Other machines</span>
        <h2>Compare machines</h2>
      </div>
    </header>
    {!demand && <p className="schedule-compare__note">Plan a job with valid resources first, then compare it against a linked machine.</p>}
    {demand && (discovery !== 'ready' ? <p role="status" className="schedule-compare__note">
      {discovery === 'loading' ? 'Checking linked machines…' : 'Couldn’t load linked machines. Refresh to try again.'}
    </p> : linked.length === 0 ? <>
      <strong>Have another machine?</strong>
      <p className="schedule-compare__note">Link it, then return here to compare fit. Your job settings stay here.</p>
      {linkMachine && <ActionButton type="button" variant="secondary" onClick={linkMachine}>Link a machine</ActionButton>}
    </> : <>
      <p className="schedule-compare__note">Only resource amounts and duration are sent. Your work stays here.</p>
      <label className="schedule-field schedule-compare__select">
        <span>Machine</span>
        <select ref={selectRef} value={target?.id ?? ''} onChange={event => {
          setComparison(undefined);
          selectId(event.currentTarget.value);
        }}>
          <option value="">Choose a machine</option>
          {linked.map(machine => <option key={machine.id} value={machine.id} title={machine.id} disabled={!machine.comparison_binding}>
            {machine.name}{!machine.comparison_binding && (machine.dispatchable && machine.heartbeat_fresh ? ' · access unavailable' : ' · unreachable')}
          </option>)}
        </select>
      </label>
      {target?.comparison_binding && <div className="schedule-compare__actions">
        <ActionButton type="button" variant="primary" disabled={state === 'pending'} onClick={() => { void check(); }}>
          {state === 'pending' ? 'Checking…' : `Check ${target.name}`}
        </ActionButton>
        {demand.gpuIndex !== undefined && <p className="schedule-compare__note">Checks GPU {demand.gpuIndex} on both machines. Device models may differ.</p>}
      </div>}
      <div role="status" className="schedule-compare__result">
        {state === 'failed' && <p>Couldn’t verify {target?.name ?? 'that machine'}. Refresh machines or try again.</p>}
        {remote && <>
          <strong>{remote.fits ? 'Fits at check time' : measuredShortage(remote) ? 'Didn’t fit at check time' : 'Fit unconfirmed'}</strong>
          <span>{formatClock(remote.observedAt, clock)} checkpoint</span>
          {remote.decisions.map(decision => <p key={decision.resourceKind}>
            <b>{decision.resourceKind.toUpperCase()}</b> · {decision.reason || (decision.verdict === 'grant' ? (decision.warnings.length ? 'Check measurement' : 'Fits') : decision.verdict)} {decision.warnings.join(' ')}
          </p>)}
          {remote.forecastWarning && <p>{remote.forecastWarning}</p>}
          {!remote.fits && !measuredShortage(remote) && <p>Verify missing readings before choosing a machine.</p>}
        </>}
      </div>
    </>)}
    {refresh && discovery !== 'loading' && discovery !== 'error' && <div className="schedule-compare__refresh">
      <ActionButton type="button" variant="ghost" onClick={() => { selectId(''); setComparison(undefined); refresh(); }}>Refresh machines</ActionButton>
    </div>}
    {refresh && discovery === 'error' && <div className="schedule-compare__refresh">
      <ActionButton type="button" variant="ghost" onClick={refresh}>Refresh machines</ActionButton>
    </div>}
  </SurfaceCard>;
}
