import { create, equals } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { useQuery } from '@tanstack/react-query';
import { Gate, OperationState, Stock } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Need, Placement, Shortage, Task, TaskKind, TaskSpec, When } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { NeedBasis, NeedSchema, RepeatRule, RepeatSchema, TaskSpecSchema, TaskState, WhenSchema } from '@vrooli/proto-types/system-monitor/v1/tasks/tasks_pb';
import { ChevronDown, ChevronUp, CircleCheck, Clock, FolderInput, FolderOutput, Gauge, Lock, Server, ShieldCheck, Wallet } from 'lucide-react';
import { useDeferredValue, useEffect, useRef, useState } from 'react';
import type { ReactNode } from 'react';
import { explain, explainTask, useAgreement, useProblem, wasMoved } from '../apply.js';
import { LookAgain, SendingNote } from '../sending.js';
import type { Agreement } from '../apply.js';
import { splitCommand } from '../command.js';
import { hereName } from '../computer.js';
import type { Say } from '../computer.js';
import { useSay } from '../computers.js';
import type { PanelRequest, ToastUndo } from '../context.js';
import { useCompute } from '../context.js';
import { amountOf, toDate } from '../format.js';
import { doorFor } from '../gate.js';
import { KindChips, NeedSteppers } from '../needs.js';
import { Locked } from '../locked.js';
import { Panel, PanelLoading } from '../panel.js';
import { sendOnce, wasRefused, wasTurnedAway, CannotRemember } from '../press.js';
import { agreedMonthly, agreedMost } from '../price.js';
import { Button, Field, HardwarePicture, Note, Pick, Segments, Spinner, TextButton, cx } from '../primitives.js';
import { isLocked, useAgents, useComputers, usePlaces, useRefresh, useTask, useTaskKinds, useWatcher } from '../queries.js';
import { basisWord, isAgents, isAlwaysOn, isOver, needFrom, needsLine, needsOf, stepUp, titleOf } from '../task.js';
import type { Needs } from '../task.js';
import { PickTime } from '../when.js';
import { operationWhy } from '../why.js';
import { WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';

type PlanRequest = Extract<PanelRequest, { kind: 'plan' }>;
type Soon = 'soon' | 'night' | 'at';

const HOUR = 3_600_000;
const GUESS: Needs = { cores: 4, memoryGb: 16, graphicsGb: 0, minutes: 60 };
const OFFERS_AT_FIRST = 1;
const OFFERS_MORE = 4;

/** Eleven tonight, or right away when it is already later than that. */
function tonight(now: Date, startOfDay: (moment: Date) => Date): Date {
  const eleven = new Date(startOfDay(now).getTime() + 23 * HOUR);
  return eleven > now ? eleven : now;
}

/** Six this evening while that is ahead, and nine tomorrow morning after. */
function usualTime(now: Date, startOfDay: (moment: Date) => Date): Date {
  const day = startOfDay(now).getTime();
  return day + 18 * HOUR > now.getTime() + HOUR / 2 ? new Date(day + 18 * HOUR) : new Date(day + 33 * HOUR);
}

/** The real reason a computer can't run it. */
function shortWord(short: Shortage | undefined, { f, w }: Say): string {
  if (!short) return w.short.other;
  switch (short.kind) {
    case 'cores': return w.short.cores(f.number(short.needs), short.has < 1 ? w.size.underOneCore : w.size.cores(Math.floor(short.has), f.number(Math.floor(short.has))));
    case 'memory': return w.short.memory(f.bytes(short.needs), f.bytes(short.has));
    case 'gpu_memory': return w.short.gpu_memory(f.bytes(short.needs), f.bytes(short.has));
    case 'time': return short.at ? w.short.timeAt(f.when(short.at)) : w.short.time;
    case 'program': return short.detail ? w.short.program(short.detail) : w.short.programUnnamed;
    case 'memory_pressure':
    case 'choice':
    case 'unknown':
    case 'graphics_card':
    case 'permission':
    case 'joined':
    case 'answering':
    case 'leaving':
    case 'agents':
    case 'set_to_never':
    case 'ends_first':
    case 'ends_and_repeats': return w.short[short.kind];
    default: return w.short.other;
  }
}

/** Runs it for five minutes somewhere it fits, and says what it really used. */
function useTrial(spec: TaskSpec, computerId: string | undefined, onMeasured: (need: Need) => void) {
  const { clients, w } = useCompute();
  const [trialId, setTrialId] = useState('');
  const [problem, setProblem] = useProblem();
  const query = useQuery({
    queryKey: ['compute', 'trial', trialId],
    queryFn: ({ signal }) => clients.tasks.getTrial({ id: trialId }, { signal }),
    enabled: trialId !== '',
    refetchInterval: 2000,
  });
  const trial = query.data?.trial;
  const tell = useRef(onMeasured);
  useEffect(() => { tell.current = onMeasured; });
  useEffect(() => {
    if (!trial) return;
    if (trial.state === 'measured' && trial.measured) {
      tell.current(trial.measured);
      setTrialId('');
    } else if (trial.state === 'failed') {
      setProblem(trial.failure?.detail || w.plan.tryFailed);
      setTrialId('');
    }
  }, [trial, w]);
  return {
    trying: trialId !== '',
    problem,
    start: computerId === undefined ? undefined : () => {
      setProblem('');
      sendOnce(`trial:${spec.kindId}`, key => clients.tasks.startTrial({ idempotencyKey: key, spec, computerId }))
        .then(({ trial: made }) => { setTrialId(made?.id ?? ''); })
        .catch((error: unknown) => { setProblem(explain(error, w)); });
    },
  };
}

export function PlanPanel({ request }: { request: PlanRequest }) {
  const { w } = useCompute();
  const kinds = useTaskKinds();
  const old = useTask(request.taskId ?? '');
  const title = request.taskId ? w.plan.findTitle : w.plan.title;
  if ((!kinds.data && isLocked(kinds.error)) || (!old.data && isLocked(old.error))) return <Panel title={title}><Locked /></Panel>;
  if (kinds.isError || (request.taskId && old.isError)) return <Panel title={title}><p role="alert">{w.common.monitorUnreachable}</p></Panel>;
  if (!kinds.data || (request.taskId && !old.data)) return <PanelLoading title={title} />;
  return <Planner request={request} kinds={kinds.data.kinds} old={old.data?.task} />;
}

function startingNeed(request: PlanRequest, kind: TaskKind | undefined, old: Task | undefined): Need {
  const base = old?.spec?.need ?? kind?.need ?? needFrom(GUESS, NeedBasis.GUESS);
  if (request.needs) return needFrom(request.needs, NeedBasis.TYPED);
  if (!request.bigger) return base;
  // What it reached says more than the next size up.
  if (old?.suggested) return needFrom({ ...needsOf(base), ...needsOf(old.suggested), minutes: needsOf(old.suggested).minutes || needsOf(base).minutes }, NeedBasis.TYPED);
  const needs = needsOf(base);
  return needFrom(old?.failure?.kind === 'out_of_memory'
    ? { ...needs, memoryGb: stepUp('memoryGb', needs.memoryGb) ?? needs.memoryGb }
    : { ...needs, graphicsGb: stepUp('graphicsGb', needs.graphicsGb) ?? needs.graphicsGb }, NeedBasis.TYPED);
}

function Planner({ request, kinds, old }: { request: PlanRequest; kinds: readonly TaskKind[]; old: Task | undefined }) {
  const say = useSay();
  const { f, w, now } = say;
  const compute = useCompute();
  const { clients, close, say: tell } = compute;
  const refresh = useRefresh();
  const computers = useComputers().data?.computers;
  const watcher = useWatcher().data?.watcher;
  const here = hereName(computers, w);

  const [kindId, setKindId] = useState(() => (old ? old.spec?.kindId ?? '' : request.kindId ?? kinds[0]?.id ?? ''));
  const kind = kinds.find(k => k.id === kindId);
  const [inputs, setInputs] = useState<Record<string, string>>(() => ({ ...old?.spec?.inputs }));
  const [need, setNeed] = useState<Need>(() => startingNeed(request, kind, old));
  const [name, setName] = useState('');
  const [command, setCommand] = useState('');
  const [sendPath, setSendPath] = useState('');
  const [returnPath, setReturnPath] = useState('');
  const planned = old?.startsAt && toDate(old.startsAt) > now ? toDate(old.startsAt) : undefined;
  const [when, setWhen] = useState<Soon>(planned ? 'at' : 'soon');
  const [at, setAt] = useState<Date>(() => planned ?? usualTime(now, f.startOfDay));
  const [rule, setRule] = useState<RepeatRule>(old?.spec?.repeat?.rule ?? RepeatRule.UNSPECIFIED);
  const [picked, setPicked] = useState(request.offerId);
  const [others, setOthers] = useState(request.rent === true);
  const [tune, setTune] = useState(false);
  const [sending, setSending] = useState(false);
  const [problem, setProblem] = useProblem();
  const busy = useRef(false);

  const typed = !old && kindId === '';
  const always = old ? isAlwaysOn(old) : kind?.alwaysOn === true;
  const repeats = !always && rule !== RepeatRule.UNSPECIFIED;
  const failed = old?.state === TaskState.FAILED;

  // A typed command has no past to go by until the server has looked at it.
  const typedCommand = useDeferredValue(command.trim());
  const estimate = useQuery({
    queryKey: ['compute', 'estimate', typedCommand],
    queryFn: ({ signal }) => clients.tasks.estimate({ command: { argv: splitCommand(typedCommand) } }, { signal }),
    enabled: typed && typedCommand !== '',
  });
  const estimated = estimate.data?.need;
  useEffect(() => {
    if (typed && estimated) setNeed(own => (own.basis === NeedBasis.TYPED || own.basis === NeedBasis.MEASURED ? own : estimated));
  }, [typed, estimated]);

  const start: When = create(WhenSchema, {
    start: when === 'soon' ? { case: 'now', value: true }
      : { case: 'at', value: timestampFromDate(when === 'night' ? tonight(now, f.startOfDay) : at) },
  });
  const missing = old ? undefined : kind?.inputs.find(input => input.required && !inputs[input.id]);
  const base: TaskSpec = old?.spec ?? create(TaskSpecSchema, {
    kindId,
    inputs,
    title: name.trim() || (typed ? command.trim() : kind?.name) || w.plan.somethingElse,
    command: typed ? { argv: splitCommand(command) } : undefined,
    files: typed && (sendPath || returnPath) ? { sendPath, returnPath } : undefined,
    alwaysOn: always,
  });
  const spec: TaskSpec = {
    ...base,
    need,
    when: always ? undefined : start,
    repeat: repeats ? create(RepeatSchema, { rule, timeZone: f.timeZone, skipped: old?.spec?.repeat?.skipped ?? [] }) : undefined,
  };

  const query = usePlaces({ spec, taskId: failed ? '' : old?.id ?? '', includeOffers: true });
  const placements = query.data?.placements ?? [];
  const settled = !query.isPlaceholderData;
  const own = placements.filter(p => p.fits && !p.offer);
  const offers = placements.filter(p => p.offer && p.offer.stock !== Stock.SOLD_OUT);
  const soldOut = placements.find(p => p.offer?.stock === Stock.SOLD_OUT)?.offer;
  const cannot = placements.filter(p => !p.fits && !p.offer);
  const all = [...own, ...offers];
  const stay = old?.computerId && !failed ? old.computerId : '';
  const wish = request.computerId;
  // A person who asked for a computer, or to rent, gets that. Otherwise a task stays where it is, unless that is
  // going, and what costs money is chosen only when nothing else fits.
  const elsewhere = request.away ? all.filter(p => p.id !== stay) : all;
  const costsNothing = elsewhere.filter(p => !p.offer && !p.rentalChange);
  const asked: Placement | undefined = all.find(p => p.id === picked)
    ?? own.find(p => p.id === wish)
    ?? (request.rent ? offers[0] : undefined)
    ?? (request.away ? undefined : own.find(p => p.id === stay));
  const free = costsNothing.find(p => p.suggested) ?? costsNothing[0];
  // Held up for minutes, not too small. Paying instead of waiting is for the person to choose.
  const held = asked || free ? [] : cannot.filter(p => p.short.length > 0 && p.short.every(one => one.kind === 'memory_pressure'));
  const chosen = asked ?? free ?? (held.length ? undefined : elsewhere.find(p => p.suggested) ?? elsewhere[0] ?? all[0]);
  const refused = wish && !picked ? cannot.find(p => p.id === wish && !held.includes(p)) : undefined;
  const shownOffers = offers.filter((p, i) => i < (others ? OFFERS_MORE : OFFERS_AT_FIRST) || p.id === chosen?.id);

  const paid = chosen?.rentalChange !== undefined;
  const starts = chosen?.startsAt ? toDate(chosen.startsAt) : now;
  const rental = chosen?.rentalChange?.action;
  const rounds = rental?.case === 'rent' ? rental.value.rounds.length : 0;
  const agreed = useAgreement(paid && settled ? chosen.rentalChange : undefined);
  const look = agreed.again;
  const agreement: Agreement = { ...agreed, again: look && (() => { setProblem(''); look(); }) };
  const { review } = agreement;

  const measuredOn = own.find(p => p.about === undefined || amountOf(p.about) === 0)?.id;
  const trial = useTrial(spec, measuredOn, setNeed);
  const guess = need.basis === NeedBasis.GUESS;

  const chooseKind = (id: string) => {
    const next = kinds.find(k => k.id === id);
    setKindId(id);
    setInputs(Object.fromEntries((next?.inputs ?? []).flatMap(input => (input.type === 'choice' && input.choices[0] ? [[input.id, input.choices[0].id]] : []))));
    setNeed(next?.inputs.find(input => input.type === 'choice')?.choices[0]?.need ?? next?.need ?? needFrom(GUESS, NeedBasis.GUESS));
    setPicked(undefined);
    setProblem('');
  };

  const changed = when !== (planned ? 'at' : 'soon') || rule !== (old?.spec?.repeat?.rule ?? RepeatRule.UNSPECIFIED) || (old?.spec?.need !== undefined && !equals(NeedSchema, need, old.spec.need));
  const agent = old && isAgents(old) ? old.who : undefined;
  const allowance = useAgents(agent !== undefined).data?.allowances.find(a => a.agentId === agent?.id);
  const asking = old?.state === TaskState.WAITING_FOR_ANSWER && old.operationId !== '';
  const left = allowance?.weekly && allowance.spentThisWeek ? Math.max(0, amountOf(allowance.weekly) - amountOf(allowance.spentThisWeek)) : undefined;
  const cost = chosen?.about ? amountOf(chosen.about) : 0;
  const beyond = agent !== undefined && paid && (asking || (left !== undefined && allowance?.askAbove !== undefined && cost > Math.min(left, amountOf(allowance.askAbove))));

  const door = review || agreement.locked ? doorFor({
    review, locked: agreement.locked,
    asked: true,
    providerId: chosen?.offer?.providerId ?? computers?.find(c => c.id === chosen?.id)?.rental?.providerId ?? '',
    providerName: chosen?.offer?.providerName ?? computers?.find(c => c.id === chosen?.id)?.rental?.providerName ?? '',
    toRent: chosen?.offer !== undefined,
  }, compute) : undefined;
  const overLimit = review?.gate === Gate.OVER_LIMIT;

  /** One press, sent once. The task and its computer are made together or not at all. */
  const send = async (work: () => Promise<string | [string, ToastUndo | undefined]>) => {
    if (busy.current) return;
    busy.current = true;
    setSending(true);
    setProblem('');
    try {
      const done = await work();
      const [said, undo] = typeof done === 'string' ? [done, undefined] : done;
      await refresh();
      close();
      tell(said, undo);
    } catch (error) {
      const known = error instanceof CannotRemember || wasRefused(error) || wasTurnedAway(error);
      if (!paid || !wasMoved(error)) setProblem(known ? explainTask(error, w) : w.change.unsureStill);
      agreement.turnedDown(error);
      void refresh();
    } finally {
      busy.current = false;
      setSending(false);
    }
  };

  const plan = () => {
    if (!chosen || (paid && !review?.digest)) return;
    if (stay && chosen.id === stay) {
      close();
      return;
    }
    const digest = paid ? review?.digest ?? '' : '';
    // Empty with a digest means the computer that the review rents.
    const computerId = chosen.offer ? '' : chosen.id;
    const placeName = chosen.offer?.name ?? chosen.computerName;
    void send(async () => {
      // A yes does what the agent asked for. With another time or size it is the person's own plan, at the price shown.
      if (asking && chosen.offer && !changed) {
        const { operation } = await sendOnce(`answer:${old.operationId}`, () => clients.rental.answerRequest({ operationId: old.operationId, approve: true, offerId: chosen.offer?.id ?? '' }));
        // A yes that came too late is no failure, and nothing was rented.
        if (operation?.state === OperationState.REFUSED) return operationWhy(operation, w) || w.change.refused;
        return w.plan.approved(agent?.name ?? '');
      }
      // Only a plan that cost nothing is taken back with one press.
      let undo: ToastUndo | undefined;
      if (old && !failed) {
        await sendOnce(`task:${old.id}:move`, key => clients.tasks.updateTask({
          id: old.id,
          idempotencyKey: key,
          rentalDigest: digest,
          action: { case: 'move', value: { computerId, when: always ? undefined : start, need } },
        }));
      } else {
        const { task } = await sendOnce(`plan:${spec.title}:${chosen.id}`, key => clients.tasks.planTask({ idempotencyKey: key, spec, computerId, rentalDigest: digest }));
        if (task && !paid) {
          undo = { undo: () => sendOnce(`task:${task.id}:cancel`, key => clients.tasks.updateTask({ id: task.id, idempotencyKey: key, action: { case: 'cancel', value: true } })) };
        }
      }
      if (chosen.offer) {
        if (always) return w.plan.rentedKept(placeName);
        return starts.getTime() > now.getTime() + HOUR / 4 ? w.plan.rentedLater(placeName, f.when(starts)) : w.plan.rented(placeName);
      }
      return old && !failed ? w.task.didMove(titleOf(old), placeName) : [w.plan.planned(placeName, always || starts <= now ? w.plan.startingNow : f.when(starts)), undo];
    });
  };

  const priceOf = (p: Placement): string => {
    const monthly = p.offer?.price?.monthly;
    if (always && p.offer && monthly) return w.computer.aMonth(f.money(monthly));
    if (p.about && amountOf(p.about) > 0) return f.money(p.about);
    return computers?.find(c => c.id === p.id)?.rental ? w.plan.paidFor : w.plan.free;
  };
  const lineOf = (p: Placement): string => {
    if (always) return p.offer ? w.plan.newFrom(p.offer.providerName) : w.plan.staysOn;
    const end = p.endsAt ? f.when(p.endsAt) : '';
    if (p.offer) return w.plan.newDone(p.offer.providerName, end);
    const begins = p.startsAt && toDate(p.startsAt).getTime() > now.getTime() + 60_000 ? p.startsAt : undefined;
    return begins ? w.plan.startsDone(f.when(begins), end) : w.plan.startsNowDone(end);
  };
  const row = (p: Placement) => (
    <li key={p.id}>
      <button type="button" className="vc-opt" aria-pressed={p.id === chosen?.id} onClick={() => { setPicked(p.id); setProblem(''); agreement.reset(); }}>
        <HardwarePicture kind={p.offer?.hardware?.picture ?? computers?.find(c => c.id === p.id)?.hardware?.picture} />
        <span>
          <b>{p.offer ? w.plan.rentName(p.offer.name) : p.computerName}</b>
          <small>{[p.id === stay && w.plan.hereNow, lineOf(p)].filter(Boolean).join(' ')}</small>
        </span>
        <span className="vc-r">
          <strong>{priceOf(p)}</strong>
          {!always && p.cheapest && <i>{w.plan.cheapest}</i>}
          {!always && p.soonest && <i>{w.plan.soonest}</i>}
        </span>
      </button>
    </li>
  );

  const bound = agreedMost(review);
  const total = bound && f.money(bound);
  const about = review?.about && amountOf(review.about) > 0 ? f.money(review.about) : '';
  // A later round can cost a little more than the first. The promise is the highest of them.
  const highest = review?.atMost && review.rounds?.atMostEach && review.rounds.atMostEach.micros > review.atMost.micros ? review.rounds.atMostEach : review?.atMost;
  const most = highest && amountOf(highest) > 0 ? f.money(highest) : '';
  const sayMost = about && about !== most ? (rounds ? w.price.aboutMostEach : w.price.aboutMost)(about, most) : (rounds ? w.plan.atMostEach : w.plan.atMost)(most);
  const monthly = agreedMonthly(review);
  const watched = watcher?.state === WatchState.WATCHING;
  const month = f.month(now);

  let foot: ReactNode;
  if (problem) foot = <div role="alert"><Note hot>{problem}</Note></div>;
  else if (!chosen || chosen.id === stay) foot = undefined;
  else if (paid && !review && !door) foot = agreement.error ? <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div> : <Spinner>{w.plan.pricing}</Spinner>;
  else if (overLimit && door) foot = <Note hot>{door.text} <TextButton onClick={door.open}>{door.action}</TextButton></Note>;
  else if (door) foot = <Note icon={Lock}>{most && !always && <b>{sayMost} </b>}{door.text}</Note>;
  else if (chosen.offer && always) {
    foot = (
      <Note icon={Server}>
        <b>{monthly && w.plan.monthlyUntil(f.money(monthly))}</b> {about && w.plan.restOf(about, month)}
      </Note>
    );
  } else if (chosen.offer && most) {
    foot = (
      <Note icon={ShieldCheck}>
        <b>{sayMost}</b> {rounds > 0 && total && `${w.plan.rounds(rounds, f.number(rounds), total)} `}{w.plan.endsWithTask}{!watched && !review?.consequences.some(item => item.kind === 'only_while_on') && ` ${w.plan.onlyWhileOn(here)}`}
      </Note>
    );
  } else if (paid && most) {
    foot = <Note icon={Clock}><b>{sayMost}</b> {review?.endsAt && w.plan.staysUntil(chosen.computerName, f.when(review.endsAt))}</Note>;
  } else {
    const paidFor = computers?.find(c => c.id === chosen.id)?.rental !== undefined;
    foot = <Note icon={CircleCheck}>{(paidFor ? w.plan.footPaid : w.plan.footFree)(chosen.computerName, always ? w.plan.alwaysOn : starts <= now ? w.plan.startingNow : f.when(starts))}</Note>;
  }

  const cta = !chosen ? held.length ? w.plan.chooseWhere : w.plan.noFit
    : chosen.id === stay ? w.plan.keepHere
      : monthly ? (beyond ? w.plan.approveMonthly : w.plan.rentMonthly)(f.money(monthly))
        : total ? (beyond ? w.plan.approve : !chosen.offer ? w.plan.planFor : rounds ? w.plan.rentForAll : w.plan.rentFor)(total)
          : chosen.offer ? w.plan.rentName(chosen.offer.name)
            : old && !failed && stay ? w.plan.moveTo(chosen.computerName)
              : w.plan.planOn(chosen.computerName);
  const ready = chosen !== undefined && settled && (!paid || review !== undefined) && !overLimit && !(typed && !command.trim()) && !missing;

  const line = needsLine(need, always, say);
  const source = old && need.basis !== NeedBasis.TYPED ? w.plan.measuredLast : request.bigger && need.basis === NeedBasis.TYPED ? w.plan.moreThanLast : basisWord(need, say);
  const setNeeds = (needs: Needs) => { setNeed(needFrom(needs, NeedBasis.TYPED)); setPicked(undefined); };
  const takes = old ? old.spec?.files?.sendPath : kind?.takes;
  const gives = old ? old.spec?.files?.returnPath : kind?.gives;

  return (
    <Panel
      title={old ? (stay ? w.plan.moveTitle : w.plan.findTitle) : w.plan.title}
      footer={(
        <>
          <SendingNote of={agreement} />
          {foot}
          {agent && paid && allowance?.askAbove && left !== undefined && !overLimit && (
            <Note icon={Wallet} hot={beyond}>
              {w.plan.agentLeft(agent.name, f.money({ $typeName: 'vrooli.compute_manager.v1.shared.Money', currency: allowance.askAbove.currency, micros: BigInt(Math.round(left * 1e6)) }), f.money(allowance.askAbove))}
            </Note>
          )}
          {missing && chosen && <Note>{w.plan.required(missing.label)}</Note>}
          {agreement.again ? <LookAgain of={agreement} /> : door && !overLimit
            ? <Button look="go" onClick={door.open}>{door.action}</Button>
            : <Button look="go" disabled={!ready} busy={sending} onClick={plan}>{cta}</Button>}
          {asking && (
            <Button
              disabled={sending}
              onClick={() => {
                void send(async () => {
                  await sendOnce(`answer:${old.operationId}`, () => clients.rental.answerRequest({ operationId: old.operationId, approve: false }));
                  return w.plan.saidNo(agent?.name ?? '');
                });
              }}
            >
              {w.plan.sayNo}
            </Button>
          )}
        </>
      )}
    >
      {old ? (
        <>
          <p className="vc-for">
            <b>{titleOf(old)}</b>
            {agent && `${w.task.forLabel} ${agent.name}${w.common.period}`}{line}{w.common.period}<span className="vc-src">{source}</span>
          </p>
          {!isOver(old) || failed ? <TextButton icon={tune ? ChevronUp : ChevronDown} aria-expanded={tune} onClick={() => { setTune(!tune); }}>{w.plan.changeNeeds}</TextButton> : null}
          {tune && <NeedSteppers needs={needsOf(need)} withTime={!always} onChange={setNeeds} />}
        </>
      ) : (
        <>
          <h3 className="vc-first">{w.plan.what}</h3>
          <KindChips kinds={kinds} value={kindId} onChange={chooseKind} />
          {kind?.inputs.map(input => (input.type === 'choice'
            ? (
              <Pick
                key={input.id}
                label={input.label}
                value={inputs[input.id] ?? ''}
                options={input.choices.map(choice => ({ value: choice.id, label: choice.name }))}
                onChange={value => {
                  setInputs({ ...inputs, [input.id]: value });
                  const own_ = input.choices.find(choice => choice.id === value)?.need;
                  if (own_) setNeed(own_);
                  setPicked(undefined);
                }}
              />
            )
            : <Field key={input.id} label={input.label} value={inputs[input.id] ?? ''} onChange={value => { setInputs({ ...inputs, [input.id]: value }); }} />))}
          {typed && <Field label={w.plan.command} value={command} placeholder={w.plan.commandHint} maxLength={2000} onChange={setCommand} />}
          {!typed && tune && <Field label={w.plan.name} value={name} placeholder={kind?.name ?? ''} maxLength={60} onChange={setName} />}
          <div className="vc-need">
            <p><b>{line}</b><span className={cx('vc-src', guess && 'vc-guess')}>{source}</span></p>
            <div>
              {trial.trying ? <Spinner>{w.plan.trying}</Spinner>
                : guess && trial.start && (!typed || command.trim() !== '') && <TextButton icon={Gauge} onClick={trial.start}>{w.plan.tryIt}</TextButton>}
              <TextButton icon={tune ? ChevronUp : ChevronDown} aria-expanded={tune} onClick={() => { setTune(!tune); }}>{tune ? w.common.done : w.plan.change}</TextButton>
            </div>
          </div>
          {trial.problem && <div role="alert"><Note hot>{trial.problem}</Note></div>}
          {tune && <NeedSteppers needs={needsOf(need)} withTime={!always} onChange={setNeeds} />}
        </>
      )}

      {!always && (
        <>
          <h3>{w.plan.when}</h3>
          <Segments
            label={w.plan.when}
            value={when}
            options={[{ value: 'soon', label: w.plan.soon }, { value: 'night', label: w.plan.night }, { value: 'at', label: w.plan.atTime }]}
            onChange={value => { setWhen(value); setPicked(undefined); }}
          />
          {when === 'at' && <PickTime value={at} onChange={value => { setAt(value); setPicked(undefined); }} />}
          {!stay && (
            <Pick
              label={w.plan.repeat}
              value={String(rule)}
              options={[
                { value: String(RepeatRule.UNSPECIFIED), label: w.plan.never },
                { value: String(RepeatRule.DAILY), label: w.task.daily },
                { value: String(RepeatRule.WEEKDAYS), label: w.task.weekdays },
                { value: String(RepeatRule.WEEKLY), label: w.task.weekly },
              ]}
              onChange={value => { setRule([RepeatRule.DAILY, RepeatRule.WEEKDAYS, RepeatRule.WEEKLY].find(r => String(r) === value) ?? RepeatRule.UNSPECIFIED); }}
            />
          )}
        </>
      )}

      <h3>{w.plan.where}</h3>
      {refused && <Note hot>{w.plan.cantRun(refused.computerName, shortWord(refused.short[0], say))}</Note>}
      {held.length > 0 && <div role="status" className="vc-held"><Note icon={Clock}>{w.plan.held(f.list(held.map(p => p.computerName)))}</Note></div>}
      {query.isError && !query.data && <p role="alert">{explain(query.error, w)}</p>}
      {query.isPending && <Spinner>{w.plan.finding}</Spinner>}
      {query.data && (
        <div aria-busy={!settled}>
          <ul className="vc-opts">{own.map(row)}{shownOffers.map(row)}</ul>
          {soldOut && <p className="vc-soldout">{w.plan.soldOut(soldOut.name, soldOut.providerName)}</p>}
          {!all.length && <p className="vc-none">{w.plan.nothingFits}</p>}
          {offers.length > OFFERS_AT_FIRST && (
            <TextButton icon={others ? ChevronUp : ChevronDown} aria-expanded={others} onClick={() => { setOthers(!others); }}>{others ? w.plan.fewerToRent : w.plan.moreToRent}</TextButton>
          )}
          {cannot.length > 0 && (
            <details className="vc-bad">
              <summary>{w.plan.cannot(cannot.length, f.number(cannot.length))}<ChevronDown size={18} aria-hidden="true" /></summary>
              <ul>{cannot.map(p => <li key={p.id}><b>{p.computerName}</b>{shortWord(p.short[0], say)}</li>)}</ul>
            </details>
          )}
        </div>
      )}

      <h3>{w.task.files}</h3>
      {typed ? (
        <div className="vc-fields">
          <Field label={w.plan.sendFolder} value={sendPath} placeholder={w.plan.folderHint} maxLength={1000} onChange={setSendPath} />
          <Field label={w.plan.returnFolder} value={returnPath} placeholder={w.plan.folderHint} maxLength={1000} onChange={setReturnPath} />
        </div>
      ) : (
        <>
          <p className="vc-files"><FolderInput size={18} aria-hidden="true" /><span><b>{w.task.goesThere}</b>{takes || w.plan.nothing}</span></p>
          {!always && <p className="vc-files"><FolderOutput size={18} aria-hidden="true" /><span><b>{w.task.comesBack(here)}</b>{gives || w.plan.results}</span></p>}
        </>
      )}
    </Panel>
  );
}
