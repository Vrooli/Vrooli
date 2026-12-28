import type { Entry, Notices } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { LucideIcon } from 'lucide-react';
import {
  ArchiveRestore, CalendarClock, CircleAlert, CircleCheck, CircleX, Cpu, HardDrive, KeyRound, Landmark, Pause, Play, Plug, Plus, ShieldCheck, Unplug, Wallet,
} from 'lucide-react';
import { useState } from 'react';
import { explain } from '../apply.js';
import { AllAttention, useAttention } from '../attention.js';
import { useCompute } from '../context.js';
import type { Moment } from '../format.js';
import { amountOf, toDate } from '../format.js';
import { Panel } from '../panel.js';
import { Note, Spinner, Switch } from '../primitives.js';
import { useActivity, useNotices, useRefresh, useTasks } from '../queries.js';
import { isRunning, titleOf } from '../task.js';

interface Line {
  id: string;
  at: Moment;
  icon: LucideIcon;
  text: string;
  note: string;
}

/** Said by the computer that sent it, so it isn't an agent's name. */
const NOT_AGENTS = ['', 'person', 'watcher', 'this_computer'];

function useLines(): (entries: readonly Entry[], tasks: readonly Task[]) => Line[] {
  const { f, w } = useCompute();
  const about = (entry: Entry): [LucideIcon, string] | undefined => {
    const name = entry.subjectName || entry.providerName;
    const provider = entry.providerName || entry.subjectName;
    switch (entry.kind) {
      case 'rented': return [Plus, w.activity.rented(name, provider)];
      case 'ended': return [ShieldCheck, w.activity.ended(name, provider)];
      case 'end_changed': return [CalendarClock, w.activity.endChanged(name)];
      case 'kept': return [CalendarClock, w.activity.kept(name)];
      case 'parked': return [Pause, w.activity.parked(name)];
      case 'brought_back': return [ArchiveRestore, w.activity.broughtBack(name)];
      case 'moved': return [Cpu, w.activity.moved(name)];
      case 'joined': return [Plug, w.activity.joined(name)];
      case 'removed': return [Unplug, w.activity.removed(name)];
      case 'connected': return [Landmark, w.activity.connected(provider)];
      case 'disconnected': return [Unplug, w.activity.disconnected(provider)];
      case 'limit_changed': return [Wallet, w.activity.limitChanged];
      case 'watcher_changed': return [ShieldCheck, entry.subjectName ? w.activity.watcherChanged(entry.subjectName) : w.activity.watcherNone];
      case 'leftover_found': return [HardDrive, w.activity.leftoverFound(provider)];
      case 'key_used': return [KeyRound, w.activity.keyUsed(provider)];
      default: return undefined;
    }
  };
  const note = (entry: Entry): string => {
    const amount = entry.amount && amountOf(entry.amount) > 0 ? entry.amount : undefined;
    const money = amount && (entry.kind === 'rented' ? w.activity.atMost(f.money(amount))
      : ['limit_changed', 'moved', 'parked', 'kept'].includes(entry.kind) ? w.computer.aMonth(f.money(amount)) : f.money(amount));
    const by = entry.by === 'watcher' ? w.activity.byWatcher : NOT_AGENTS.includes(entry.by) ? '' : w.activity.byAgent(entry.by);
    return f.dots([entry.detail, money, by]);
  };
  /** The record keeps rentals and accounts. What a task did comes from the task itself. */
  const fromTask = (task: Task): Line[] => {
    const name = titleOf(task);
    const line = (when: string, at: Moment | undefined, icon: LucideIcon, text: string): Line[] =>
      (at ? [{ id: `${task.id}-${when}`, at, icon, text, note: task.computerName }] : []);
    if (task.state === TaskState.DONE) return line('end', task.finishedAt, CircleCheck, w.activity.taskFinished(name));
    if (task.state === TaskState.STOPPED) return line('end', task.finishedAt, CircleX, w.activity.taskStopped(name));
    if (task.failure?.kind === 'computer_lost' && task.state === TaskState.FAILED) return line('end', task.finishedAt, CircleAlert, w.activity.taskLost(name));
    if (task.state === TaskState.FAILED) return line('end', task.finishedAt, CircleX, w.activity.taskFailed(name));
    return isRunning(task) && task.state !== TaskState.ALWAYS_ON ? line('start', task.startedAt, Play, w.activity.taskStarted(name)) : [];
  };
  return (entries, tasks) => [
    ...entries.flatMap(entry => {
      const said = about(entry);
      return said && entry.at ? [{ id: entry.id, at: entry.at, icon: said[0], text: said[1], note: note(entry) }] : [];
    }),
    ...tasks.flatMap(fromTask),
  ].sort((a, b) => toDate(b.at).getTime() - toDate(a.at).getTime());
}

/** What needs the person, then what happened, then what to be told about. */
export function ActivityPanel() {
  const { f, w } = useCompute();
  const items = useAttention();
  const query = useActivity();
  const tasks = useTasks();
  const lines = useLines()(query.data?.happened ?? [], tasks.data?.tasks ?? []);
  const days = [
    { title: w.activity.today, lines: lines.filter(line => f.daysAway(line.at) >= 0), clock: true },
    { title: w.activity.yesterday, lines: lines.filter(line => f.daysAway(line.at) === -1), clock: true },
    { title: w.activity.earlier, lines: lines.filter(line => f.daysAway(line.at) < -1), clock: false },
  ];
  return (
    <Panel title={w.activity.title}>
      {items.length > 0 && <><h3>{w.activity.needs}</h3><AllAttention items={items} /></>}
      {query.isError && !query.data ? <div role="alert"><Note hot>{explain(query.error, w)}</Note></div>
        : query.isPending ? <Spinner>{w.common.loading}</Spinner>
          : days.map((day, index) => {
            if (!day.lines.length) return index === 0 ? <p key="none" className="vc-none">{w.activity.nothing}</p> : null;
            return (
              <section key={day.title}>
                <h3>{day.title}</h3>
                <ul className="vc-log">
                  {day.lines.map(({ id, icon: Icon, text, note, at }) => (
                    <li key={id}>
                      <Icon size={18} aria-hidden="true" />
                      <span><b>{text}</b>{note}</span>
                      <time dateTime={toDate(at).toISOString()}>{day.clock ? f.clock(at) : f.day(at)}</time>
                    </li>
                  ))}
                </ul>
              </section>
            );
          })}
      <Tell />
    </Panel>
  );
}

function Tell() {
  const { clients, w, say } = useCompute();
  const refresh = useRefresh();
  const notices = useNotices().data?.notices;
  const [chosen, setChosen] = useState<Partial<Pick<Notices, 'needsYou' | 'rentalEnded' | 'savings'>>>({});
  if (!notices) return null;
  const is = { needsYou: notices.needsYou, rentalEnded: notices.rentalEnded, savings: notices.savings, ...chosen };
  const save = (change: typeof chosen) => {
    const next = { ...is, ...change };
    setChosen(next);
    clients.activity.setNotices({ notices: next })
      .then(refresh)
      .catch((error: unknown) => { say(explain(error, w)); })
      .finally(() => { setChosen({}); });
  };
  return (
    <section>
      <h3>{w.activity.notices}</h3>
      {notices.unavailableReason && <Note hot>{w.activity.noNotices(notices.unavailableReason)}</Note>}
      <Switch label={w.activity.noticeNeeds} on={is.needsYou} onChange={on => { save({ needsYou: on }); }} />
      <Switch label={w.activity.noticeEnds} note={w.activity.noticeEndsNote} on={is.rentalEnded} onChange={on => { save({ rentalEnded: on }); }} />
      <Switch label={w.activity.noticeSaves} on={is.savings} onChange={on => { save({ savings: on }); }} />
    </section>
  );
}
