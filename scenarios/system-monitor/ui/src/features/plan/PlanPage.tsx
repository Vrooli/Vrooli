import {
  ActivityBell, AttentionStrip, Button, Note, TaskRow, TextButton, isLocked, useActivity, useCompute, useComputers, useTasks,
} from '@vrooli/compute-ui';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { UseQueryResult } from '@tanstack/react-query';
import { ArrowRight, ChevronDown, Plus, Server, WifiOff } from 'lucide-react';
import { lazy, Suspense, useEffect, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { gate } from '../../shared/signIn/gate';
import { SignInNotice } from '../../shared/signIn/SignInNotice';
import { Lanes, LanesWaiting } from './Lanes';
import './PlanPage.css';
import { sortTasks, startsWithinADay } from './planModel';
import { RoomForWork } from './RoomForWork';

const OneComputer = lazy(() => import('./OneComputer').then(module => ({ default: module.OneComputer })));

export interface PlanPageProps {
  /** The computer the rest of the app is looking at. Empty means this one. */
  machineId: string;
  machineName: string;
  /** Its System Monitor has proved who it is and may be read. */
  machineReady: boolean;
  /** Every computer whose System Monitor this one can ask. */
  linkedIds: ReadonlySet<string>;
  /** This computer was picked, so the rest of the app turns to it too. */
  onThisComputer?: () => void;
}

const sources: Record<string, string> = { bridge: 'Vrooli Bridge', 'system-monitor': 'System Monitor' };

type Asked = Pick<UseQueryResult, 'data' | 'error' | 'isError' | 'isFetching' | 'dataUpdatedAt' | 'refetch'>;

/** Says since when something is no longer kept up to date, or that it never came. */
function Stale({ query, name, missing }: { query: Asked; name: string; missing: string }) {
  const { f } = useCompute();
  // Refused until a sign-in isn't the same as not answering.
  if (!query.isError || isLocked(query.error)) return null;
  return (
    <div className="plan-stale" role="status">
      <Note hot icon={WifiOff}>
        {query.data === undefined ? `${name} isn’t answering, so ${missing}.` : `${name} hasn’t answered since ${f.when(new Date(query.dataUpdatedAt))}. Trying again.`}
      </Note>
      <Button busy={query.isFetching} onClick={() => { void query.refetch(); }}>Try now</Button>
    </div>
  );
}

function TaskList({ tasks, byId, showComputer }: { tasks: readonly Task[]; byId: ReadonlyMap<string, Computer>; showComputer: boolean }) {
  return <ul className="plan-tasks">{tasks.map(task => <li key={task.id}><TaskRow task={task} computer={byId.get(task.computerId)} showComputer={showComputer} /></li>)}</ul>;
}

/** Every computer's tasks on one timeline, and one computer at a time when it is picked. */
export function PlanPage({ machineId, machineName, machineReady, linkedIds, onThisComputer }: PlanPageProps) {
  const { f, w, now, open, go } = useCompute();
  const [params, setParams] = useSearchParams();
  const [day, setDay] = useState(0);
  const computersQuery = useComputers();
  const tasksQuery = useTasks();
  const activity = useActivity();
  const locked = isLocked(computersQuery.error) || isLocked(tasksQuery.error);
  useEffect(() => { if (locked) gate.offerOnce(); }, [locked]);
  const computers = computersQuery.data?.computers;
  const answer = tasksQuery.data;

  const wanted = params.get('computer') ?? '';
  const one = computers?.find(computer => (wanted ? computer.id === wanted : machineId !== '' && computer.nodeId === machineId));
  const picked = wanted !== '' || machineId !== '';

  const pick = (computer: Computer | undefined) => {
    const next = new URLSearchParams(params);
    next.delete('computer');
    next.delete('machine');
    // Where its own System Monitor can be asked, the whole app turns to it.
    if (computer && !computer.thisComputer && linkedIds.has(computer.nodeId)) next.set('machine', computer.nodeId);
    else if (computer) next.set('computer', computer.id);
    if (computer?.thisComputer) onThisComputer?.();
    setParams(next);
  };
  const isElsewhere = one !== undefined && wanted !== '' && !one.thisComputer && linkedIds.has(one.nodeId);
  const elsewhere = isElsewhere ? one.nodeId : '';
  useEffect(() => {
    if (!elsewhere) return;
    setParams(old => {
      const next = new URLSearchParams(old);
      next.delete('computer');
      next.set('machine', elsewhere);
      return next;
    }, { replace: true });
  }, [elsewhere, setParams]);

  const shown = !computers ? [] : one ? [one] : picked ? [] : computers;
  const byId = new Map((computers ?? []).map(computer => [computer.id, computer]));
  const mine = (answer?.tasks ?? []).filter(task => (one ? task.computerId === one.id : !picked));
  const { running, next, over } = sortTasks(mine, f);
  const soon = next.filter(task => startsWithinADay(task, now)).length;
  const unread = new Set(answer?.unreadComputerIds ?? []);
  const unreadHere = shown.filter(computer => unread.has(computer.id)).map(computer => computer.name);
  const late = [...new Set([...(computersQuery.data?.problems ?? []), ...(activity.data?.problems ?? [])].map(problem =>
    sources[problem.source] ?? computers?.find(computer => computer.rental?.providerId === problem.source)?.rental?.providerName ?? problem.source))];
  const title = one?.name ?? (machineId ? machineName : '');
  const readable = wanted ? one?.thisComputer === true : machineReady;

  return (
    <div className="vc plan" data-testid="plan-page">
      <header className="plan-head">
        <div>
          <h1 data-testid="system-monitor-capacity">Plan</h1>
          <p>
            {!answer ? !tasksQuery.isError && 'Checking on them…'
              : running.length + soon === 0 ? 'Nothing is running or planned in the next 24 hours.'
                : `${f.number(running.length)} running, ${f.number(soon)} more in the next 24 hours.`}
          </p>
        </div>
        <div className="plan-acts">
          <label className="plan-pick">
            <span className="rcl-visually-hidden">Computer</span>
            <select value={one?.id ?? (picked ? 'other' : '')} onChange={event => { pick(byId.get(event.target.value)); }}>
              <option value="">All computers</option>
              {picked && !one && <option value="other">{title || 'Unknown computer'}</option>}
              {computers?.map(computer => <option key={computer.id} value={computer.id}>{computer.name}</option>)}
            </select>
            <ChevronDown size={18} aria-hidden="true" />
          </label>
          <ActivityBell />
          <Button look="go" icon={Plus} onClick={() => { open({ kind: 'plan', ...(one ? { computerId: one.id } : {}) }); }}>Plan a task</Button>
        </div>
      </header>

      {locked && (
        <div className="plan-locked"><SignInNotice /></div>
      )}
      <Stale query={computersQuery} name="Compute Manager" missing="your computers can’t be shown" />
      <Stale query={tasksQuery} name="System Monitor" missing="what is planned isn’t known" />
      {(late.length > 0 || unreadHere.length > 0 || (answer?.unreadApps.length ?? 0) > 0) && (
        <div className="plan-notes">
          {late.length > 0 && <Note hot>Some of this may be old. {f.list(late)} {late.length === 1 ? 'isn’t' : 'aren’t'} answering.</Note>}
          {unreadHere.length > 0 && <Note hot>Tasks on {f.list(unreadHere)} couldn’t be read, so some may be missing.</Note>}
          {answer && answer.unreadApps.length > 0 && <Note hot>Work started by {f.list(answer.unreadApps)} couldn’t be read, so some may be missing.</Note>}
        </div>
      )}

      <AttentionStrip />

      {!computers ? !computersQuery.isError && <LanesWaiting />
        : shown.length > 0 && <Lanes computers={shown} tasks={mine} unread={unread} day={day} onDay={setDay} />}

      {computers && wanted !== '' && !one && (
        <div className="plan-stale"><Note hot>That computer isn’t in the list any more.</Note><Button onClick={() => { pick(undefined); }}>Show all computers</Button></div>
      )}
      {(one || machineId !== '') && !isElsewhere && (readable
        ? <Suspense fallback={<p className="plan-none" role="status">{w.common.loading}</p>}><OneComputer key={machineId} tasks={mine} /></Suspense>
        : (
          <div className="plan-notes">
            <Note>
              {machineId !== '' && !wanted
                ? `System Monitor on ${title} can’t be read yet, so its forecast and history aren’t shown.`
                : `System Monitor on ${title} can’t be read from here, so there is no forecast or history to show.`}
            </Note>
          </div>
        ))}

      <div className="plan-cols">
        <section className="plan-box" aria-label="Running and next">
          <h2>Running and next</h2>
          {running.length + next.length > 0 ? <TaskList tasks={[...running, ...next]} byId={byId} showComputer={!one} />
            : <p className="plan-none">{answer ? (unreadHere.length > 0 ? 'Not known just now.' : 'Nothing is running or planned here.') : tasksQuery.isError ? 'Not known just now.' : 'Checking…'}</p>}
          {over.length > 0 && <><h2 className="plan-sub">Finished today</h2><TaskList tasks={over} byId={byId} showComputer={!one} /></>}
        </section>
        <div className="plan-aside">
          {shown.length > 0 && <RoomForWork computers={shown} tasks={answer?.tasks ?? []} />}
          <section className="plan-box plan-more" aria-label="Need more than you have?">
            <h2>Need more than you have?</h2>
            <p>Rent a computer for one task. It ends when the task does.</p>
            <Button icon={Server} onClick={() => { open({ kind: 'plan', rent: true }); }}>Plan it on a rented computer</Button>
            <TextButton icon={ArrowRight} onClick={() => { go({ to: 'home' }); }}>Open Compute Manager</TextButton>
          </section>
        </div>
      </div>
    </div>
  );
}
