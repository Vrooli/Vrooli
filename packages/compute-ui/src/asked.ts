import type { Duration } from '@bufbuild/protobuf/wkt';
import type { Entry } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import type { Change } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Say } from './computer.js';
import { amountOf, toMs } from './format.js';

/** How long a rental was asked for. Nothing when it has no end. */
export function askedSpan(change: Change | undefined): Duration | undefined {
  if (change?.action.case !== 'rent') return undefined;
  const { term } = change.action.value;
  return term.case === 'duration' ? term.value : term.case === 'forTasks' ? term.value.expected : undefined;
}

/** What someone asked for, said from the change itself. `name` is the computer it is about, or the kind to rent when that is known. */
export function askedFor(change: Change | undefined, name: string, { f, w }: Say): string {
  const { action } = change ?? {};
  const it = name || w.ask.computer;
  switch (action?.case) {
    case 'rent': {
      const span = askedSpan(change);
      if (!span) return w.ask.rentKeep(it);
      return !name && action.value.name ? w.ask.rentCalled(action.value.name, f.span(toMs(span))) : w.ask.rent(it, f.span(toMs(span)));
    }
    case 'changeEnd': return action.value.endsAt ? w.ask.until(it, f.when(action.value.endsAt)) : w.ask.files(it);
    case 'keep':
    case 'stay': return w.ask.keep(it);
    case 'endNow': return w.ask.end(it);
    case 'endAfterTasks': return w.ask.endAfter(it);
    case 'park': return w.ask.park(it);
    case 'bringBack': return w.ask.back(it);
    case 'moveToSmaller': return w.ask.smaller(it);
    case 'deleteLeftover': return w.ask.leftover;
    case 'changeRounds': return w.ask.rounds;
    default: return w.ask.other;
  }
}

/** Who asks, and how much it can cost. Some things cost nothing and still need the person. */
export function askTitle(entry: Entry, { f, w }: Say): string {
  return entry.amount && amountOf(entry.amount) > 0 ? w.alert.asks(entry.by, f.money(entry.amount)) : w.ask.needsYes(entry.by);
}
