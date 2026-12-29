import { create } from '@bufbuild/protobuf';
import type { MessageInitShape } from '@bufbuild/protobuf';
import type { Timestamp } from '@bufbuild/protobuf/wkt';
import { DurationSchema, timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { FindRentalChangeRequestSchema, Task, UpdateTaskRequestSchema, When } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { TaskState, WhenSchema } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { ArrowRightLeft, ChevronRight, Clock, ExternalLink, FolderInput, FolderOutput, Play, RotateCcw } from 'lucide-react';
import { useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { explain, explainTask, useAgreement, useProblem, wasMoved } from '../apply.js';
import type { Agreement } from '../apply.js';
import { hereName, seen, terms } from '../computer.js';
import { useSay } from '../computers.js';
import { Consequences } from '../consequences.js';
import { useCompute } from '../context.js';
import { doorFor } from '../gate.js';
import { amountOf, toDate, toMs } from '../format.js';
import { Locked } from '../locked.js';
import { Panel, PanelLoading } from '../panel.js';
import { sendOnce } from '../press.js';
import { addsLine, agreedMost } from '../price.js';
import { Button, Facts, HardwarePicture, Note, Progress, TextButton } from '../primitives.js';
import { isLocked, isMissing, useComputers, usePlaces, useRefresh, useRentalChange, useTask } from '../queries.js';
import { LookAgain, SendingNote } from '../sending.js';
import { cannotStart, failureWord, isAlwaysOn, isCutShort, isLong, isOver, isRunning, isWaiting, needsLine, needsYes, repeatWord, titleOf } from '../task.js';
import { PickTime } from '../when.js';

type Action = NonNullable<MessageInitShape<typeof UpdateTaskRequestSchema>['action']>;

const ONE_HOUR = create(DurationSchema, { seconds: 3600n });
const whenAt = (moment: Date): When => create(WhenSchema, { start: { case: 'at', value: timestampFromDate(moment) } });

/** Changes one task, once per press. */
function useTaskChange(task: Task | undefined) {
  const { clients, w } = useCompute();
  const refresh = useRefresh();
  const [working, setWorking] = useState('');
  const [problem, setProblem] = useProblem();
  const busy = useRef(false);
  const change = async (action: Action, paid?: Agreement): Promise<Task | undefined> => {
    if (!task || busy.current) return undefined;
    busy.current = true;
    setWorking(action.case ?? '');
    setProblem('');
    try {
      const { task: changed } = await sendOnce(`task:${task.id}:${action.case ?? ''}`, key =>
        clients.tasks.updateTask({ id: task.id, idempotencyKey: key, action, rentalDigest: paid?.review?.digest ?? '' }));
      await refresh();
      return changed ?? task;
    } catch (error) {
      if (!paid || !wasMoved(error)) setProblem(explainTask(error, w));
      paid?.turnedDown(error);
      return undefined;
    } finally {
      busy.current = false;
      setWorking('');
    }
  };
  return { change, working, problem, clear: () => { setProblem(''); } };
}

/** A red button that asks once more, in place, before it does something that can't be taken back. */
function Sure({ label, sure, busy, onSure }: { label: string; sure: string; busy: boolean; onSure: () => void }) {
  const [asked, setAsked] = useState(false);
  return (
    <Button
      look={asked ? 'danger' : 'red'}
      busy={busy}
      aria-live="polite"
      onBlur={() => { setAsked(false); }}
      onClick={() => {
        if (asked) onSure();
        else setAsked(true);
      }}
    >
      {asked ? sure : label}
    </Button>
  );
}

function WhereItIs({ computer }: { computer: Computer }) {
  const say = useSay();
  const { go } = useCompute();
  const provider = computer.rental?.providerName;
  return (
    <button type="button" className="vc-here" onClick={() => { go({ to: 'computer', id: computer.id }); }}>
      <HardwarePicture kind={computer.hardware?.picture} />
      <span>
        <b>{computer.name}</b>
        <small>{[provider ? say.w.computer.rentedFrom(provider) : terms(computer, say), seen(computer, say)].join(say.w.common.period)}</small>
      </span>
      <ChevronRight size={18} aria-hidden="true" />
    </button>
  );
}

/** More than this are left out on purpose, and listing them all says no more. */
const SKIPPED_SHOWN = 2;

/** A round that was left out, and the way to have it after all. It says what that costs, when it costs anything. */
function Skipped({ task, round, busy, onLook, onRestore }: { task: Task; round: Timestamp; busy: boolean; onLook: () => void; onRestore: (paid: Agreement | undefined) => void }) {
  const { f, w } = useSay();
  const compute = useCompute();
  const found = useRentalChange(task.id, { case: 'restoreRound', value: round });
  const change = found.data?.rentalChange;
  const agreement = useAgreement(change);
  const { review } = agreement;
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: '', providerName: '' }, compute) : undefined;
  const most = agreedMost(review);
  const price = most ? f.money(most) : '';
  return (
    <li>
      <span>{w.task.skipped(f.when(round))}</span>
      {(agreement.cannot || agreement.looked) && <small role="status">{agreement.cannot || agreement.looked}</small>}
      {agreement.again ? <TextButton disabled={agreement.looking} onClick={() => { onLook(); agreement.again?.(); }}>{w.change.again}</TextButton> : door
        ? <><small>{door.text}</small><TextButton onClick={door.open}>{door.action}</TextButton></>
        : <TextButton disabled={busy || !found.isSuccess || (change !== undefined && !review)} onClick={() => { onRestore(change && agreement); }}>{price ? w.task.putBackFor(price) : w.task.putBack}</TextButton>}
    </li>
  );
}

export function TaskPanel({ id, startAt, goOn }: { id: string; startAt?: Date | undefined; goOn?: boolean | undefined }) {
  const say = useSay();
  const { f, w, now } = say;
  const compute = useCompute();
  const { clients, open, close, say: tell, go } = compute;
  const query = useTask(id);
  const computers = useComputers().data?.computers;
  const task = query.data?.task;
  const computer = computers?.find(c => c.id === task?.computerId);
  const [draft, setDraft] = useState<Date | undefined>(startAt);
  const { change, working, problem, clear } = useTaskChange(task);

  const running = task ? isRunning(task) : false;
  const long = task ? isLong(task) : false;
  const short = task ? isCutShort(task, computer) : false;
  const starts = task?.startsAt && toDate(task.startsAt);
  const moved = task !== undefined && draft !== undefined && !running && draft.getTime() !== starts?.getTime();
  const spec = task?.spec;

  // Another time may need the rental for longer. The place says whether it fits and what it adds.
  const places = usePlaces(moved && spec ? {
    taskId: task.id,
    spec: { ...spec, when: whenAt(draft) },
  } : undefined);
  const place = moved && !places.isPlaceholderData ? places.data?.placements.find(p => p.id === task.computerId) : undefined;
  const lastEnd = computer?.rental?.latestEndAt ?? computer?.rental?.endsAt;

  // A longer run or another time can need the rental for longer. The server names that change.
  const wish: MessageInitShape<typeof FindRentalChangeRequestSchema>['wish'] = !task ? undefined
    : long ? { case: 'keepGoing', value: ONE_HOUR }
      : moved ? { case: 'reschedule', value: whenAt(draft) }
        : needsYes(task) || (goOn && task.state === TaskState.PLANNED) ? { case: 'goOn', value: true }
          : task.state !== TaskState.PLANNED ? undefined
            : !starts ? { case: 'startNow', value: true } : undefined;
  const found = useRentalChange(task?.id ?? '', wish);
  const extend = short && !moved && computer && task?.endsAt
    ? { computerId: computer.id, action: { case: 'changeEnd' as const, value: { endsAt: task.endsAt } } }
    : found.data?.rentalChange;
  const adds = moved && extend !== undefined;
  const agreed = useAgreement(extend);
  const look = agreed.again;
  const agreement: Agreement = { ...agreed, again: look && (() => { clear(); look(); }) };
  const quiet = agreement.sending.state === 'idle' && !agreement.looked && !agreement.cannot;
  /** The button that spends, or the one that asks for its price again. */
  const orLook = (button: ReactNode) => (agreement.again ? <LookAgain of={agreement} /> : button);
  const { review } = agreement;

  if (query.isPending) return <PanelLoading title={w.task.heading} />;
  if (!task && isLocked(query.error)) return <Panel title={w.task.heading}><Locked /></Panel>;
  if (!task) {
    return <Panel title={w.task.heading}><p role={isMissing(query.error) ? undefined : 'alert'}>{isMissing(query.error) ? w.task.notFound : w.common.monitorUnreachable}</p></Panel>;
  }

  const name = titleOf(task);
  const place_ = computer?.name ?? task.computerName;
  const here = hereName(computers, w);
  const need = spec?.need;
  const expected = need?.expected ? toMs(need.expected) : 0;
  const always = isAlwaysOn(task);
  const over = isOver(task);
  const ends = task.endsAt;
  const repeat = repeatWord(spec?.repeat?.rule, w);
  const nextRound = task.nextRounds[0];
  const most = agreedMost(review);
  const price = most ? f.money(most) : '';
  const door = review || agreement.locked ? doorFor({
    review, locked: agreement.locked, providerId: computer?.rental?.providerId ?? '', providerName: computer?.rental?.providerName ?? '',
  }, compute) : undefined;
  const blocked = door !== undefined;

  const run = async (action: Action, said: (changed: Task) => string, { undo, paid, canUndo }: { undo?: Action | undefined; paid?: Agreement | undefined; canUndo?: (() => Promise<boolean>) | undefined } = {}) => {
    const changed = await change(action, paid);
    if (!changed) return;
    const undoable = undo !== undefined && (!canUndo || await canUndo());
    close();
    tell(said(changed), !undoable ? undefined : {
      undo: () => sendOnce(`task:${task.id}:${undo.case ?? ''}`, key => clients.tasks.updateTask({ id: task.id, idempotencyKey: key, action: undo })),
    });
  };
  const stop = (label: string, sure: string) => (
    <Sure
      label={label}
      sure={sure}
      busy={working === 'stop'}
      onSure={() => { void run({ case: 'stop', value: true }, changed => (repeat && changed.startsAt ? w.task.didStopNext(name, f.when(changed.startsAt)) : w.task.didStop(name))); }}
    />
  );
  const move = <Button icon={ArrowRightLeft} onClick={() => { open({ kind: 'plan', taskId: task.id }); }}>{w.task.move}</Button>;

  let story: ReactNode;
  let actions: ReactNode;
  // Where what it made is, however it ended.
  const returned = spec?.files?.returnPath ? (
    <p className="vc-files">
      <FolderOutput size={18} aria-hidden="true" />
      <span><b>{task.spec?.files?.state === 'home' ? w.task.filesHome(here) : w.task.filesWait(spec.files.place || place_)}</b>{spec.files.returnPath}</span>
    </p>
  ) : undefined;
  if (task.state === TaskState.FAILED) {
    const ran = task.startedAt && task.finishedAt ? f.span(toDate(task.finishedAt).getTime() - toDate(task.startedAt).getTime()) : '';
    const outOf = ['out_of_gpu_memory', 'out_of_memory'].includes(task.failure?.kind ?? '');
    const had = task.failure?.kind === 'out_of_gpu_memory' ? need?.gpuMemoryBytes : need?.memoryBytes;
    story = (
      <>
        <p className="vc-big">{failureWord(task, w)}</p>
        {outOf && had ? <p>{w.task.reached(f.bytes(had), ran)}</p> : task.failure?.detail && <p>{task.failure.detail}</p>}
        {task.failure?.saved && <p>{w.task.savedWork(task.failure.saved)}</p>}
        {returned}
      </>
    );
    actions = (
      <>
        {outOf
          ? <Button look="go" onClick={() => { open({ kind: 'plan', taskId: task.id, bigger: true }); }}>{w.task.bigger}</Button>
          : <Button look="go" icon={RotateCcw} busy={working === 'retry'} onClick={() => { void run({ case: 'retry', value: true }, () => w.task.didStartNow(name)); }}>{w.task.again}</Button>}
        <Sure label={w.task.remove} sure={w.task.reallyRemove} busy={working === 'cancel'} onSure={() => { void run({ case: 'cancel', value: true }, () => w.task.didRemove(name)); }} />
      </>
    );
  } else if (over) {
    const took = task.startedAt && task.finishedAt ? toDate(task.finishedAt).getTime() - toDate(task.startedAt).getTime() : 0;
    story = (
      <>
        <p className="vc-big">{task.finishedAt ? (task.state === TaskState.STOPPED ? w.task.stopped : w.task.finished)(f.when(task.finishedAt)) : w.common.done}</p>
        {took > 0 && <p>{w.task.itTook(f.span(took))}</p>}
        {returned}
        {spec?.files?.copyGoesAt && <p>{w.files.copyGoes(place_, f.when(spec.files.copyGoesAt))}</p>}
      </>
    );
    actions = <Button icon={RotateCcw} busy={working === 'retry'} onClick={() => { void run({ case: 'retry', value: true }, () => w.task.didStartNow(name)); }}>{w.task.again}</Button>;
  } else if (wish?.case === 'goOn' && extend) {
    const rounds = review?.rounds;
    const [first] = rounds?.at ?? [];
    story = (
      <>
        <p className="vc-big">{first ? w.task.goOnIn(f.month(first)) : w.task.goOn}</p>
        {rounds?.atMostEach && <p>{w.task.goOnText(rounds.at.length, f.number(rounds.at.length), f.money(rounds.atMostEach))}</p>}
        <p>{w.task.goOnElse}</p>
        {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
      </>
    );
    actions = (
      <>
        {orLook(<Button
          look="go"
          disabled={!review || blocked}
          busy={agreement.busy}
          onClick={() => {
            void agreement.agree().then(operation => { if (operation) { close(); tell(w.task.didGoOn(name)); } });
          }}
        >
          {price ? w.task.goOnDo(price) : w.task.goOnFree}
        </Button>)}
        <Sure label={w.task.stopRepeating} sure={w.task.reallyStopRepeating} busy={working === 'stopRepeating'} onSure={() => { void run({ case: 'stopRepeating', value: true }, () => w.task.didStopRepeating(name)); }} />
      </>
    );
  } else if (isWaiting(task)) {
    story = (
      <>
        <p className="vc-big">{task.state === TaskState.WAITING_FOR_ANSWER ? w.task.waitingAnswer : w.task.waiting}</p>
        <p>{task.holdDetail || (need ? w.task.needs(needsLine(need, always, say)) : '')}</p>
      </>
    );
    actions = (
      <>
        <Button look="go" onClick={() => { open({ kind: 'plan', taskId: task.id }); }}>{task.state === TaskState.WAITING_FOR_ANSWER ? w.ask.answer : w.task.find}</Button>
        <Sure label={w.task.remove} sure={w.task.reallyRemove} busy={working === 'cancel'} onSure={() => { void run({ case: 'cancel', value: true }, () => w.task.didRemove(name)); }} />
      </>
    );
  } else if (cannotStart(task)) {
    story = <><p className="vc-big">{w.task.cannotStart(place_)}</p>{task.holdDetail && <p>{task.holdDetail}</p>}</>;
    actions = move;
  } else if (task.stale || task.state === TaskState.WAITING_FOR_COMPUTER) {
    story = <><p className="vc-big">{w.task.isntAnswering(place_)}</p><p>{running ? w.task.mayStillRun : w.task.startsWhenBack}</p></>;
    actions = move;
  } else if (always) {
    story = <><p className="vc-big">{w.task.allTheTime}</p>{task.startedAt && <p>{w.task.upSince(f.daysAway(task.startedAt) === 0 ? f.when(task.startedAt) : f.day(task.startedAt))}</p>}</>;
    actions = <>{move}{stop(w.task.stopIt, w.task.reallyOffline)}</>;
  } else if (long && lastEnd) {
    story = (
      <>
        <p className="vc-big">{w.task.runningLong}</p>
        <Progress value={task.progress ?? 1} />
        <p>{task.endsAt ? w.task.shouldHave(f.when(task.endsAt), place_, f.when(lastEnd)) : ''}</p>
        {review && <Consequences items={review.consequences} />}
      </>
    );
    actions = (
      <>
        {orLook(<Button
          look="go"
          disabled={!found.isSuccess || (extend !== undefined && !review) || blocked}
          busy={working === 'keepGoing'}
          onClick={() => {
            void run({ case: 'keepGoing', value: ONE_HOUR }, () => w.task.didKeep(name), { paid: extend && agreement });
          }}
        >
          {price ? w.task.keepHour(price) : w.task.keepHourFree}
        </Button>)}
        {stop(w.task.stopAndSave, w.task.reallyStop)}
      </>
    );
  } else if (long) {
    story = <><p className="vc-big">{w.task.runningLong}</p><Progress value={task.progress ?? 1} /><p>{task.endsAt && w.task.shouldHaveOnly(f.when(task.endsAt))}</p></>;
    actions = (
      <>
        <Button look="go" busy={working === 'keepGoing'} onClick={() => { void run({ case: 'keepGoing', value: ONE_HOUR }, () => w.task.didKeep(name)); }}>{w.task.keepHourFree}</Button>
        {stop(w.task.stopAndSave, w.task.reallyStop)}
      </>
    );
  } else if (short && !moved && lastEnd && task.endsAt) {
    story = <><p className="vc-big">{w.task.wontFinish}</p><p>{w.task.endsBefore(place_, f.when(lastEnd), f.when(task.endsAt))}</p></>;
    actions = (
      <>
        {orLook(<Button
          look="go"
          disabled={!review || blocked}
          busy={agreement.busy}
          onClick={() => {
            void agreement.agree().then(operation => { if (operation) { close(); tell(w.end.endChanged(place_, ends ? f.when(ends) : '')); } });
          }}
        >
          {price ? w.task.keepOn(price) : w.task.keepOnFree}
        </Button>)}
        {running ? stop(w.task.stop, w.task.reallyStop) : move}
      </>
    );
  } else if (running) {
    const so = task.startedAt ? f.span(now.getTime() - toDate(task.startedAt).getTime()) : '';
    const left = task.endsAt ? toDate(task.endsAt).getTime() - now.getTime() : 0;
    story = (
      <>
        <p className="vc-big">{task.endsAt ? w.task.doneAbout(f.when(task.endsAt)) : w.state.busy}</p>
        {task.progress !== undefined && <Progress value={task.progress} />}
        {so && <p>{left > 0 ? w.task.soFar(so, f.span(left)) : w.task.soFarOnly(so)}</p>}
      </>
    );
    actions = stop(w.task.stop, repeat ? w.task.stopThisOne : w.task.reallyStop);
  } else {
    const at = draft ?? starts;
    const fits = !moved || place === undefined || place.fits;
    story = (
      <>
        {at && !task.computerId ? <p className="vc-big">{f.when(at)}</p> : at ? <PickTime value={at} onChange={changed => { clear(); agreement.reset(); setDraft(changed); }} /> : <p className="vc-big">{task.hold === 'quiet' ? w.task.whenQuiet : w.task.whenRoom}</p>}
        {at && expected > 0 && <p>{w.task.doneAbout(f.when(new Date(at.getTime() + expected)))}.</p>}
        {!task.computerId && <p>{w.task.rentsThen}</p>}
        {moved && !fits && <Note hot>{w.task.noRoomThen(place_)}</Note>}
        {adds && price && (
          <Note icon={Clock}>{w.task.staysLonger(place_)} <b>{addsLine(review, { f, w })}</b></Note>
        )}
      </>
    );
    const saveTime = async () => {
      if (!draft) return;
      await run(
        { case: 'reschedule', value: whenAt(draft) },
        () => w.task.didStart(name, f.when(draft)),
        { paid: adds ? agreement : undefined, undo: !adds && starts ? { case: 'reschedule', value: whenAt(starts) } : undefined },
      );
    };
    actions = moved ? (
      <>
        {orLook(<Button
          look="go"
          disabled={!place || !fits || !found.isSuccess || (adds && (!review || blocked))}
          busy={working === 'reschedule'}
          onClick={() => { void saveTime(); }}
        >
          {adds && price ? w.until.payMore(price) : w.common.save}
        </Button>)}
        <Button onClick={() => { clear(); agreement.reset(); setDraft(undefined); }}>{w.common.cancel}</Button>
      </>
    ) : (
      <>
        {!starts && (
          orLook(<Button
            look="go"
            icon={Play}
            disabled={!found.isSuccess || (extend !== undefined && !review) || blocked}
            busy={working === 'startNow'}
            onClick={() => { void run({ case: 'startNow', value: true }, () => w.task.didStartNow(name), { paid: extend && agreement }); }}
          >
            {price ? w.task.startNowFor(price) : w.task.startNow}
          </Button>)
        )}
        {move}
        {repeat && (
          <Button
            busy={working === 'skipNext'}
            onClick={() => {
              void run(
                { case: 'skipNext', value: true },
                () => (nextRound ? w.task.didSkipNext(f.when(nextRound)) : w.task.didSkip),
                {
                  undo: task.startsAt && { case: 'restoreRound', value: task.startsAt },
                  // Taking it back can cost something. Then it is offered here, with its price.
                  canUndo: () => clients.tasks.findRentalChange({ taskId: task.id, wish: { case: 'restoreRound', value: task.startsAt ?? timestampFromDate(now) } })
                    .then(answer => answer.rentalChange === undefined, () => false),
                },
              );
            }}
          >
            {w.task.skip}
          </Button>
        )}
        {repeat
          ? <Sure label={w.task.stopRepeating} sure={w.task.reallyStopRepeating} busy={working === 'stopRepeating'} onSure={() => { void run({ case: 'stopRepeating', value: true }, () => w.task.didStopRepeating(name)); }} />
          : <Sure label={w.task.remove} sure={w.task.reallyRemove} busy={working === 'cancel'} onSure={() => { void run({ case: 'cancel', value: true }, () => w.task.didRemove(name)); }} />}
      </>
    );
  }

  // Another app owns it, so it is shown here and changed there.
  if (task.ownerApp) {
    actions = task.ownerUrl
      ? <Button icon={ExternalLink} onClick={() => { go({ to: 'url', href: task.ownerUrl }); }}>{w.task.openOwner(task.ownerApp)}</Button>
      : undefined;
  }

  const skipped = repeat && !over && !task.ownerApp
    ? (spec?.repeat?.skipped ?? []).filter(round => toDate(round) > now).sort((a, b) => toDate(a).getTime() - toDate(b).getTime()).slice(0, SKIPPED_SHOWN) : [];
  const peak = task.measured?.gpuMemoryBytes;
  return (
    <Panel
      title={name}
      footerRow={quiet && !problem && !blocked}
      footer={(actions !== undefined || problem) && (
        <>
          {problem && <div role="alert"><Note hot>{problem}</Note></div>}
          <SendingNote of={agreement} />
          {door && <Note hot>{door.text} <TextButton onClick={door.open}>{door.action}</TextButton></Note>}
          {problem || !quiet || blocked ? <div className="vc-two">{actions}</div> : actions}
        </>
      )}
    >
      {computer && <WhereItIs computer={computer} />}
      {story}
      {(running || over) && task.holdDetail && <Note>{task.holdDetail}</Note>}
      {task.ownerApp && <Note>{w.task.ownedElsewhere(task.ownerApp)}</Note>}
      {skipped.length > 0 && (
        <ul className="vc-skipped">
          {skipped.map(round => (
            <Skipped
              key={String(round.seconds)}
              task={task}
              round={round}
              busy={working !== ''}
              onLook={clear}
              onRestore={paid => { void run({ case: 'restoreRound', value: round }, () => w.task.didPutBack(name, f.when(round)), { paid }); }}
            />
          ))}
        </ul>
      )}
      <Facts
        items={[
          [w.task.forLabel, task.who?.kind === 'agent' ? task.who.name : w.common.you],
          repeat !== '' && [w.task.repeats, repeat],
          need !== undefined && need.cores > 0 && [w.parts.processor, need.cores < 1 ? w.size.underOneCore : w.size.cores(need.cores, f.number(need.cores))],
          need !== undefined && need.memoryBytes > 0n && [w.parts.memory, f.bytes(need.memoryBytes)],
          need !== undefined && need.gpuMemoryBytes > 0n && [w.parts.graphicsMemory, peak ? w.task.usedOf(f.bytes(peak), f.bytes(need.gpuMemoryBytes)) : f.bytes(need.gpuMemoryBytes)],
        ]}
      />
      {!over && !always && spec?.files && (spec.files.sendPath || spec.files.returnPath) && (
        <>
          <h3>{w.task.files}</h3>
          {spec.files.sendPath && (
            <p className="vc-files"><FolderInput size={18} aria-hidden="true" /><span><b>{w.task.goesThere}</b>{[spec.files.sendPath, spec.files.sendBytes > 0n && f.bytes(spec.files.sendBytes)].filter(Boolean).join(', ')}</span></p>
          )}
          {spec.files.returnPath && (
            <p className="vc-files"><FolderOutput size={18} aria-hidden="true" /><span><b>{w.task.comesBack(here)}</b>{spec.files.returnPath}</span></p>
          )}
        </>
      )}
    </Panel>
  );
}

