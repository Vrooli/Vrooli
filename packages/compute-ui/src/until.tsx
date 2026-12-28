import type { MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { ChangeSchema, Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Clock, Minus, Plus, TriangleAlert } from 'lucide-react';
import { useEffect, useState } from 'react';
import { explain, useAgreement } from './apply.js';
import type { Agreement } from './apply.js';
import { providerOf } from './computer.js';
import { useSay } from './computers.js';
import { useCompute } from './context.js';
import { amountOf, toDate } from './format.js';
import { doorFor } from './gate.js';
import { addsLine, agreedMost } from './price.js';
import { Button, Note, TextButton } from './primitives.js';
import { LookAgain, SendingNote } from './sending.js';

const QUARTER = 15 * 60_000;

/** Holds a value still until the person stops changing it, so each press isn't its own question. */
function useSettled<T>(value: T, ms: number): T {
  const [settled, setSettled] = useState(value);
  useEffect(() => {
    const timer = setTimeout(() => { setSettled(value); }, ms);
    return () => { clearTimeout(timer); };
  }, [value, ms]);
  return settled;
}

/** When a rental ends, and moving that. The new price shows before anything is agreed. */
export function EndControl({ computer }: { computer: Computer }) {
  const { f, w, now } = useSay();
  const compute = useCompute();
  const [by, setBy] = useState(0);
  const settledBy = useSettled(by, 250);
  const rental = computer.rental;
  const ends = rental?.endsAt && toDate(rental.endsAt);
  const to = ends && new Date(ends.getTime() + by * QUARTER);
  const planned = computer.state === ComputerState.PLANNED;

  const settledTo = ends && new Date(ends.getTime() + settledBy * QUARTER);
  const change: MessageInitShape<typeof ChangeSchema> | undefined = settledTo && settledBy !== 0
    ? { computerId: computer.id, action: { case: 'changeEnd', value: { endsAt: timestampFromDate(settledTo) } } }
    : undefined;
  const move = useAgreement(change);
  const review = settledBy === by ? move.review : undefined;

  // Waiting for its tasks instead is offered with its price, when there is something to wait for.
  const lastTask = computer.tasks.flatMap(t => (t.endsAt && !t.alwaysOn ? [t.endsAt] : [])).sort((a, b) => Number(b.seconds - a.seconds))[0];
  const offerTasks = by === 0 && rental !== undefined && !rental.endsWhenTasksFinish && !planned && lastTask !== undefined;
  const waiting = useAgreement(offerTasks ? { computerId: computer.id, action: { case: 'endAfterTasks', value: { park: false, copyFiles: rental.files?.what !== 'erase' } } } : undefined);
  // Only offered when it can be done. The end time itself can always be moved.
  const whenDone = waiting.cannot ? undefined : waiting.review;

  if (!rental || !ends || !to) return null;
  if (planned) {
    return (
      <>
        <div className="vc-move"><output>{f.when(ends)}</output></div>
        <p>{rental.startsAt && w.until.startsFor(f.when(rental.startsAt))}</p>
      </>
    );
  }

  const agree = async (to_: Agreement, said: string) => {
    if (!await to_.agree()) return;
    setBy(0);
    compute.say(said);
  };
  const step = (delta: number) => {
    move.reset();
    waiting.reset();
    setBy(by + delta);
  };
  const adds = agreedMost(review);
  const saves = review?.about && amountOf(review.about) < 0 ? { ...review.about, micros: -review.about.micros } : undefined;
  const cut = review?.consequences.filter(item => item.kind === 'task_ends' || item.kind === 'task_waits').map(item => item.subject) ?? [];
  const door = review || (settledBy === by && move.locked) ? doorFor({ review, locked: move.locked, providerId: rental.providerId, providerName: providerOf(computer, w) }, compute) : undefined;
  const label = !review ? w.plan.pricing
    : by > 0 ? (adds ? w.until.payMore(f.money(adds)) : w.until.laterFree)
      : saves ? w.until.save(f.money(saves)) : w.until.samePrice;
  const least = to.getTime() - QUARTER <= now.getTime();

  return (
    <>
      <div className="vc-move" role="group" aria-label={w.until.heading}>
        <button type="button" aria-label={w.until.sooner} disabled={least} onClick={() => { step(-1); }}><Minus size={20} aria-hidden="true" /></button>
        <output aria-live="polite">{f.when(to)}</output>
        <button type="button" aria-label={w.until.later} onClick={() => { step(1); }}><Plus size={20} aria-hidden="true" /></button>
      </div>
      {by !== 0 ? (
        <>
          {cut.length > 0 && <Note hot>{w.until.cutsOff(f.list(cut))}</Note>}
          {review?.files?.risk === 'too_late' && <Note hot icon={TriangleAlert}>{w.files.tooLate}</Note>}
          {door ? <Note hot>{door.text}</Note> : by > 0 && adds && <Note icon={Clock}>{addsLine(review, { f, w })}</Note>}
          {move.error && <div role="alert"><Note hot>{explain(move.error, w)}</Note></div>}
          <SendingNote of={move} />
          <div className="vc-pair">
            {move.again ? <LookAgain of={move} /> : door
              ? <Button look="go" onClick={door.open}>{door.action}</Button>
              : <Button look="go" disabled={!review} busy={move.busy} onClick={() => { void agree(move, w.end.endChanged(computer.name, f.when(to))); }}>{label}</Button>}
            <Button onClick={() => { step(-by); }}>{w.common.cancel}</Button>
          </div>
        </>
      ) : (
        <>
          <p>{rental.endsWhenTasksFinish && rental.latestEndAt ? w.until.whenDone(f.when(rental.latestEndAt)) : w.until.fixed}</p>
          {waiting.again && !waiting.cannot ? <LookAgain of={waiting} /> : whenDone && !whenDone.limit?.overBy && (
            <TextButton onClick={() => { void agree(waiting, w.end.endChangedDone(computer.name, whenDone.endsAt ? f.when(whenDone.endsAt) : '')); }}>
              {whenDone.atMost && amountOf(whenDone.atMost) > 0 ? w.until.whenTasksDoneMost(f.money(whenDone.atMost)) : w.until.whenTasksDone}
            </TextButton>
          )}
          {!waiting.cannot && <SendingNote of={waiting} />}
        </>
      )}
    </>
  );
}
