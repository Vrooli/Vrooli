import type { Consequence } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ArrowRightLeft, CircleDollarSign, CircleHelp, Clock, FileText, Globe, HardDrive, KeyRound, Network, ShieldCheck } from 'lucide-react';
import { hereName } from './computer.js';
import { useSay } from './computers.js';
import { toMs } from './format.js';
import { Note } from './primitives.js';
import { useComputers } from './queries.js';

/** The kinds that say what becomes of one task. */
const FATES: ReadonlySet<string> = new Set(['task_moves', 'task_waits', 'task_ends', 'task_stays', 'task_starts_over', 'task_misses', 'task_may_repeat']);

/** Where a task goes, in one short line. */
export function useFate(): (item: Consequence) => string {
  const { f, w } = useSay();
  return item => {
    switch (item.kind) {
      case 'task_moves': return item.at ? w.end.movesToAt(item.destination, f.when(item.at)) : w.end.movesTo(item.destination);
      case 'task_waits': return w.end.waits;
      case 'task_ends': return w.task.wontFinish;
      case 'task_stays': return w.end.staysThere;
      case 'task_starts_over': return item.destination ? w.end.startsOverOn(item.destination) : w.end.startsOverThere;
      case 'task_misses': return item.at ? w.end.missesTime(f.when(item.at)) : w.end.staysThere;
      case 'task_may_repeat': return w.end.mayRepeat;
      default: return '';
    }
  };
}

/** The other tasks a change would touch. */
export function Consequences({ items }: { items: readonly Consequence[] }) {
  const fate = useFate();
  return items.filter(item => FATES.has(item.kind)).map(item => (
    <Note key={`${item.kind}${item.subjectId}`} icon={item.kind === 'task_moves' ? ArrowRightLeft : Clock}><b>{item.subject}</b>. {fate(item)}</Note>
  ));
}

/**
 * Everything else a change does, costs or can't tell. A screen names in `worded` the kinds it already says in its own
 * place. What became of each task is for Consequences. A kind nobody here knows is never dropped: one line says so.
 */
export function AlsoKnow({ items, worded = [] }: { items: readonly Consequence[]; worded?: readonly string[] | undefined }) {
  const { f, w } = useSay();
  const here = hereName(useComputers().data?.computers, w);
  let more = false;
  const notes = items.map(item => {
    if (FATES.has(item.kind) || worded.includes(item.kind)) return null;
    const note = (icon: typeof Clock, text: string, hot = false) => <Note key={`${item.kind}${item.subjectId}`} icon={icon} hot={hot}>{text}</Note>;
    switch (item.kind) {
      case 'stays_yours': return note(HardDrive, item.monthly ? w.change.staysYoursFor(item.subject, f.money(item.monthly)) : w.change.staysYours(item.subject));
      case 'keeps_charging': return note(CircleDollarSign, item.monthly ? w.change.staysYoursFor(item.subject, f.money(item.monthly)) : w.change.staysYours(item.subject), true);
      case 'ends_without_tasks': return item.takes ? note(Clock, w.change.endsWithoutTasks(f.span(toMs(item.takes)))) : null;
      case 'traffic_extra': return note(Network, w.change.trafficExtra(item.subject));
      case 'address_changes': return note(Globe, w.change.addressChanges(item.subject));
      case 'price_unknown': return note(CircleHelp, w.change.unpriced(item.subject));
      case 'billed_by_full_hour': return note(Clock, w.offers.fullHour);
      case 'only_while_on': return note(Clock, w.offers.onlyWhileOn(here), true);
      case 'full_key_held': return note(KeyRound, w.change.fullKey(item.subject));
      case 'files_copied': return note(FileText, w.change.filesCopied(item.destination || here));
      case 'files_erased': return note(FileText, w.end.filesErased, true);
      case 'website_offline': return note(Globe, `${w.end.siteHere(1, item.subject)}. ${w.end.offline(1)}`, true);
      case 'deployment_ends': return note(Globe, w.end.deployment(item.subject), true);
      case 'watcher_lost': return note(ShieldCheck, w.end.watcherLost(here), true);
      case 'no_tasks': return note(Clock, w.end.noTasks);
      case 'tasks_unknown': return note(CircleHelp, w.end.tasksUnknown, true);
      case 'task_unseen': return note(CircleHelp, w.change.taskUnseen(item.subject, item.destination), true);
      case 'rounds_stop': return note(Clock, w.change.roundsStop(item.subject), true);
      default:
        more = true;
        return null;
    }
  });
  return <>{notes}{more && <Note hot icon={CircleHelp}>{w.change.notShown}</Note>}</>;
}
