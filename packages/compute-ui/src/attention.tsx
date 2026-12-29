import type { Entry } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Task } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { TaskState } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import type { LucideIcon } from 'lucide-react';
import {
  Bell, CalendarClock, CalendarX, CircleAlert, FolderSync, Hand, HardDrive, Hourglass, KeyRound, PiggyBank, ShieldCheck, TriangleAlert, Wallet,
} from 'lucide-react';
import type { ButtonHTMLAttributes, HTMLAttributes } from 'react';
import { askTitle, askedFor } from './asked.js';
import { providerOf } from './computer.js';
import { useSay } from './computers.js';
import { useCompute } from './context.js';
import { amountOf, toDate } from './format.js';
import { Button, IconButton } from './primitives.js';
import type { AttentionItem } from './problems.js';
import { AttentionEntry, neverStarted, notAnswering } from './problems.js';
import { useActivity, useComputers, useOperations, useTasks } from './queries.js';
import { isAgents, isCutShort, isLong, isWaiting, taskStatus, titleOf } from './task.js';

/** A rental can be for several tasks. The first one opens the question. */
const firstOf = (ids: string): string => ids.split(',')[0] ?? '';

/**
 * Everything that needs the person, the most pressing first. Compute Manager
 * knows about computers and money, System Monitor about tasks, and a person
 * should not have to look in two places.
 */
export function useAttention(): AttentionItem[] {
  const say = useSay();
  const { f, w } = say;
  const { open, go } = useCompute();
  const computers = useComputers().data?.computers;
  const entries = useActivity().data?.needsYou ?? [];
  const tasks = useTasks().data?.tasks ?? [];
  const byId = new Map((computers ?? []).map(c => [c.id, c]));
  // The task it is for opens the same question with every choice beside it.
  const forTask = (entry: Entry) => tasks.some(task => task.operationId !== '' && task.operationId === entry.operationId);
  const asked = useOperations(entries.some(entry => entry.kind === 'agent_asks' && !forTask(entry))).data?.operations;

  const aboutComputer = (entry: Entry, computer: Computer | undefined): AttentionItem | undefined => {
    const name = computer?.name ?? entry.subjectName;
    const provider = entry.providerName || (computer ? providerOf(computer, w) : w.gate.provider);
    const item = (hot: boolean, icon: LucideIcon, title: string, text: string, label = '', run?: () => void): AttentionItem =>
      ({ id: entry.id, hot, icon, title, text, ...(run ? { action: { label, run } } : {}) });
    const known = { id: entry.subjectId, name, provider, tasks: computer?.tasks ?? [], tasksKnown: computer?.tasksKnown === true, lastSeenAt: computer?.lastSeenAt ?? entry.at };
    switch (entry.kind) {
      case 'still_charging':
        return item(true, TriangleAlert, w.alert.stuck(name), w.alert.stuckText(provider), w.alert.stuckDo, () => { open({ kind: 'stuck', computerId: entry.subjectId }); });
      case 'never_started':
        return { ...neverStarted(known, say, { open, go }), id: entry.id };
      case 'not_answering':
        return { ...notAnswering(known, say, { open, go }), id: entry.id };
      case 'key_refused':
        return item(true, KeyRound, w.alert.key(provider), w.alert.keyText, w.alert.keyDo, () => { go({ to: 'account', providerId: entry.subjectId, permission: 'look' }); });
      case 'nothing_watching': {
        const here = computers?.find(c => c.thisComputer)?.name ?? w.common.thisComputer;
        return item(true, ShieldCheck, w.alert.unwatched(here), w.alert.unwatchedText, w.alert.unwatchedDo, () => { go({ to: 'watcher' }); });
      }
      case 'over_limit':
        return item(true, Wallet, w.alert.over, entry.amount ? w.alert.overText(f.money(entry.amount)) : entry.detail, w.alert.overDo, () => { go({ to: 'accounts' }); });
      case 'files_waiting':
        return item(true, FolderSync, w.alert.files(name), w.alert.filesText, w.alert.filesDo, () => { open({ kind: 'receipt', rentalId: entry.subjectId }); });
      case 'files_at_risk':
        return item(true, FolderSync, w.files.risk(name), [w.files.riskText, entry.at && w.files.riskUntil(f.when(entry.at))].filter(Boolean).join(' '), w.alert.look, () => { go({ to: 'computer', id: entry.subjectId }); });
      case 'leftover_found':
        return item(false, HardDrive, w.activity.leftoverFound(provider), entry.detail, w.alert.look, () => { go({ to: 'costs' }); });
      case 'round_missed':
        return item(true, CalendarX, w.alert.missed(name), entry.at ? w.alert.missedText(f.when(entry.at)) : entry.detail, w.alert.look, () => { open({ kind: 'task', id: firstOf(entry.subjectId) }); });
      case 'rounds_end':
        return item(
          true, CalendarClock, w.alert.goOn(name),
          entry.amount ? w.alert.goOnText(f.money(entry.amount)) : w.alert.goOnPlain,
          w.alert.decide, () => { open({ kind: 'task', id: firstOf(entry.subjectId), goOn: true }); },
        );
      case 'agent_asks': {
        if (forTask(entry)) return undefined;
        const change = asked?.find(one => one.id === entry.operationId)?.change;
        return item(true, Hand, askTitle(entry, say), change ? askedFor(change, computer?.name ?? '', say) : '', w.ask.answer, () => { go({ to: 'ask', operationId: entry.operationId }); });
      }
      case 'saving':
        return item(false, PiggyBank, entry.amount ? w.alert.save(f.money(entry.amount)) : entry.detail, '', w.alert.saveDo, () => { go({ to: 'costs' }); });
      default:
        return entry.detail ? item(true, CircleAlert, name || entry.detail, name ? entry.detail : '') : undefined;
    }
  };

  const aboutTask = (task: Task): AttentionItem | undefined => {
    const name = titleOf(task);
    const computer = byId.get(task.computerId);
    const item = (icon: LucideIcon, title: string, text: string, label: string, run: () => void): AttentionItem => ({ id: `task-${task.id}`, hot: true, icon, title, text, action: { label, run } });
    const look = () => { open({ kind: 'task', id: task.id }); };
    if (task.state === TaskState.FAILED && task.failure?.kind === 'computer_lost') {
      // It may well have finished, so this is worth a look and no alarm.
      return { ...item(CircleAlert, name, taskStatus(task, computer, say).text, w.alert.look, look), hot: false };
    }
    if (task.state === TaskState.FAILED) {
      const memory = task.failure?.kind === 'out_of_gpu_memory' || task.failure?.kind === 'out_of_memory';
      return memory
        ? item(TriangleAlert, w.alert.taskFailed(name), taskStatus(task, computer, say).text, w.alert.taskFailedDo, () => { open({ kind: 'plan', taskId: task.id, bigger: true }); })
        : item(TriangleAlert, w.alert.taskFailed(name), taskStatus(task, computer, say).text, w.alert.look, look);
    }
    const last = computer?.rental?.latestEndAt ?? computer?.rental?.endsAt;
    if (computer && last && isCutShort(task, computer)) return item(Hourglass, w.alert.taskShort(name), w.alert.taskShortText(computer.name, f.when(last)), w.alert.decide, look);
    if (computer && last && isLong(task) && !task.stale) return item(Hourglass, w.alert.taskLong(name), w.alert.taskLongText(computer.name, f.when(last)), w.alert.decide, look);
    if (task.state !== TaskState.WAITING_FOR_ANSWER) return undefined;
    const who = task.who?.name ?? '';
    const most = entries.find(entry => entry.operationId !== '' && entry.operationId === task.operationId)?.amount;
    return item(
      Hand,
      most ? w.alert.asks(who, f.money(most)) : w.alert.asksPlain(who),
      w.alert.asksText(name, who), w.alert.asksDo,
      () => { open({ kind: 'plan', taskId: task.id }); },
    );
  };

  /** Several tasks waiting for the same thing are one item. */
  const waiting = (): AttentionItem[] => {
    const all = tasks.filter(task => isWaiting(task) && task.state !== TaskState.WAITING_FOR_ANSWER);
    const [first] = all;
    if (!first) return [];
    const run = () => { open({ kind: 'plan', taskId: first.id }); };
    const one = all.length === 1;
    return [{
      id: 'waiting', hot: true, icon: CircleAlert,
      title: one ? titleOf(first) : w.alert.waiting(f.number(all.length)),
      text: !one ? w.alert.waitingMany
        : first.holdDetail || (isAgents(first) ? w.alert.waitingAgent(first.who?.name ?? '') : w.alert.waitingText),
      action: { label: one ? w.alert.find : w.alert.findFirst, run },
    }];
  };

  const known = entries
    .filter(entry => entry.kind !== 'saving' || (entry.amount !== undefined && amountOf(entry.amount) > 0))
    .flatMap(entry => aboutComputer(entry, byId.get(entry.subjectId)) ?? []);
  const recent = tasks.filter(task => task.state !== TaskState.FAILED || (task.finishedAt && f.daysAway(task.finishedAt) === 0) || !task.finishedAt || say.now.getTime() - toDate(task.finishedAt).getTime() < 24 * 3_600_000);
  const all = [...known, ...recent.flatMap(task => aboutTask(task) ?? []), ...waiting()];
  return [...all.filter(item => item.hot), ...all.filter(item => !item.hot)];
}

/** Every open item, as the Activity panel shows them. */
export function AllAttention({ items }: { items: readonly AttentionItem[] }) {
  return <ul className="vc-heads vc-in">{items.map(item => <AttentionEntry key={item.id} item={item} />)}</ul>;
}

const SHOWN = 3;

/** The few most pressing ones, above a page. Nothing at all when nothing needs the person. */
export function AttentionStrip(props: Omit<HTMLAttributes<HTMLUListElement>, 'children' | 'className'>) {
  const { f, open, w } = useCompute();
  const items = useAttention();
  if (!items.length) return null;
  const rest = items.length > SHOWN ? items.length - (SHOWN - 1) : 0;
  return (
    <ul aria-label={w.activity.needs} {...props} className="vc-heads">
      {items.slice(0, rest ? SHOWN - 1 : SHOWN).map(item => <AttentionEntry key={item.id} item={item} />)}
      {rest > 0 && (
        <li>
          <Bell size={20} aria-hidden="true" />
          <div><p><b>{w.alert.more(f.number(rest))}</b></p></div>
          <Button onClick={() => { open({ kind: 'activity' }); }}>{w.alert.seeAll}</Button>
        </li>
      )}
    </ul>
  );
}

/** Opens Activity, and counts what should not wait. */
export function ActivityBell(props: Omit<ButtonHTMLAttributes<HTMLButtonElement>, 'children' | 'className' | 'onClick' | 'type'>) {
  const { f, open, w } = useCompute();
  const needs = useAttention().filter(item => item.hot).length;
  return (
    <IconButton
      {...props}
      icon={Bell}
      className="vc-bell"
      label={needs ? w.activity.titleNeeds(needs, f.number(needs)) : w.activity.title}
      onClick={() => { open({ kind: 'activity' }); }}
    >
      {needs > 0 && <b aria-hidden="true">{f.number(needs)}</b>}
    </IconButton>
  );
}
