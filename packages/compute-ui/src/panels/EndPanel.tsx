import type { MessageInitShape } from '@bufbuild/protobuf';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState, Tenure } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import type { ChangeSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { OperationState } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ArrowRightLeft, Check, Power, ReceiptText, ShieldCheck, Snowflake } from 'lucide-react';
import { useState } from 'react';
import { explain, useAgreement, useProblem } from '../apply.js';
import { hereName, isRented, providerOf } from '../computer.js';
import { useSay } from '../computers.js';
import { useFate } from '../consequences.js';
import { FilesNotes, useCopyNote } from '../files.js';
import { useCompute } from '../context.js';
import { amountOf, toDate, toMs } from '../format.js';
import { doorFor } from '../gate.js';
import { Panel, PanelLoading } from '../panel.js';
import { Button, Note, Segments, Spinner, Switch, TextButton } from '../primitives.js';
import { useComputers, useRefresh, useReview } from '../queries.js';
import { LookAgain, SendingNote } from '../sending.js';

export function EndPanel({ computerId, park }: { computerId: string; park?: boolean | undefined }) {
  const { w } = useCompute();
  const query = useComputers();
  const computer = query.data?.computers.find(c => c.id === computerId);
  if (query.isPending) return <PanelLoading title={w.end.endIt} />;
  if (!computer) return <Panel title={w.end.endIt}><p>{query.isError ? w.common.unreachable : w.common.gone}</p></Panel>;
  return <Ending computer={computer} here={hereName(query.data?.computers, w)} startParked={park === true} />;
}

function Ending({ computer, here, startParked }: { computer: Computer; here: string; startParked: boolean }) {
  const say = useSay();
  const { f, w, now } = say;
  const compute = useCompute();
  const { clients, open, openOver, close, say: tell, go } = compute;
  const refresh = useRefresh();
  const fate = useFate();
  const copyNote = useCopyNote();
  const [how, setHow] = useState<'end' | 'park'>(startParked ? 'park' : 'end');
  const [run, setRun] = useState<'finish' | 'stop'>('finish');
  const [copy, setCopy] = useState(true);
  const [offline, setOffline] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [problem, setProblem] = useProblem();

  const rented = isRented(computer);
  const parked = computer.state === ComputerState.PARKED;
  const planned = computer.state === ComputerState.PLANNED;
  const canPark = (computer.tenure === Tenure.KEPT || computer.tenure === Tenure.FOUND) && !parked && !planned;
  const parks = canPark && how === 'park';
  const running = computer.tasks.filter(t => t.state === 'running' && !t.alwaysOn);
  // One of your own is only let go when nothing needs it. What runs may finish first, the rest has to move.
  const inTheWay = rented ? [] : computer.tasks.filter(t => !['done', 'failed', 'stopped'].includes(t.state));
  const blocked = !rented && (!computer.tasksKnown || inTheWay.length > running.length);
  const waits = running.length > 0 && (run === 'finish' || !rented);

  const change = (parkIt: boolean, copyFiles = copy): MessageInitShape<typeof ChangeSchema> => ({
    computerId: computer.id,
    action: waits ? { case: 'endAfterTasks', value: { park: parkIt, copyFiles } }
      : parkIt ? { case: 'park', value: {} }
        : { case: 'endNow', value: { copyFiles } },
  });
  // Taking an owned computer off the list costs nothing, so there is no price to review.
  const wished = useAgreement(rented ? change(parks) : undefined);
  // When its files can't be taken home, it must still be possible to stop paying for it.
  const noCopy = !parks && copy ? wished.cannot : '';
  const without = useAgreement(noCopy ? change(false, false) : undefined);
  const agreement = noCopy ? without : wished;
  const erases = noCopy !== '' && !without.cannot;
  const { review } = agreement;
  const parkReview = useReview(canPark && how !== 'park' ? change(true) : undefined).data ?? (parks ? review : undefined);

  const of = (...kinds: string[]) => review?.consequences.filter(item => kinds.includes(item.kind)) ?? [];
  const sites = of('website_offline');
  const runningIds = new Set(running.map(t => t.id));
  const planning = of('task_moves', 'task_waits', 'task_ends', 'task_stays', 'task_starts_over', 'task_misses', 'task_may_repeat').filter(item => item.kind === 'task_may_repeat' || !runningIds.has(item.subjectId));
  const copied = of('files_copied')[0];
  const deployments = of('deployment_ends');
  const watcher = of('watcher_lost').length > 0 || (!rented && computer.isWatcher);
  const provider = providerOf(computer, w);
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: computer.rental?.providerId ?? '', providerName: provider, toEnd: true }, compute) : undefined;

  const monthly = computer.rental?.price?.monthly;
  const parkedPrice = monthly && parkReview?.monthly && { ...monthly, micros: monthly.micros + parkReview.monthly.micros };
  const back = parkReview?.backIn && toMs(parkReview.backIn);
  const names = (items: readonly { title: string }[]) => f.list(items.map(t => t.title));
  const longest = Math.max(0, ...running.map(t => (t.endsAt ? toDate(t.endsAt).getTime() - now.getTime() : 0)));

  const confirm = async () => {
    if (!rented) {
      setRemoving(true);
      setProblem('');
      try {
        if (waits) await clients.computers.updateComputer({ id: computer.id, removeAfterTasks: true });
        else await clients.computers.removeComputer({ id: computer.id });
        await refresh();
        close();
        if (waits) tell(w.end.didLater(computer.name), { undo: () => clients.computers.updateComputer({ id: computer.id, removeAfterTasks: false }) });
        else {
          go({ to: 'home' });
          tell(w.end.didRemove(computer.name));
        }
      } catch (error) {
        setProblem(explain(error, w));
      } finally {
        setRemoving(false);
      }
      return;
    }
    const operation = await agreement.agree();
    if (!operation) return;
    close();
    const { state, id } = operation;
    const undo = state === OperationState.HELD ? { undo: () => clients.rental.cancelOperation({ id }) } : undefined;
    tell(planned ? w.end.didCancel(computer.name) : waits ? w.end.didLater(computer.name) : parks ? w.end.didPark(computer.name) : w.end.didEnd(computer.name), undo);
  };

  const copies = copy && !parks && !planned && !noCopy;
  const filesShown = rented && !parks && !planned && review !== undefined && !agreement.cannot;
  // What this screen says in its own place, so it isn't said again above the button.
  const worded = ['website_offline', 'tasks_unknown', 'no_tasks', 'deployment_ends', 'watcher_lost', ...(filesShown ? ['files_copied', 'files_erased'] : [])];
  const label = planned ? w.end.cancelIt
    : !rented ? (waits ? w.end.removeWhenDone : w.end.removeIt)
      : waits ? (parks ? w.end.parkWhenDone : w.end.endWhenDone)
        : parks ? w.end.parkIt
          : copies && copied ? w.end.copyThenEnd : w.end.eraseAndEnd;
  const gentle = planned || (waits && !erases) || !rented || parks || (copies && copied !== undefined);
  const rental = computer.rental;
  const saves = review?.monthly && amountOf(review.monthly) < 0 ? { ...review.monthly, micros: -review.monthly.micros } : undefined;

  return (
    <Panel
      title={rented ? w.end.title(computer.name) : w.end.removeTitle(computer.name)}
      footer={(
        <>
          {problem && <div role="alert"><Note hot>{problem}</Note></div>}
          <SendingNote of={agreement} worded={worded} />
          {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
          {rented && (
            <Note icon={ReceiptText}>
              {[
                planned ? w.end.nothingCharged
                  : computer.tenure === Tenure.UNTIL && rental?.soFar && rental.price?.hourly ? w.end.soFarHourly(f.money(rental.soFar), f.money(rental.price.hourly))
                    : saves ? w.end.youStop(f.money(saves)) : '',
                planned ? '' : w.end.doneWhen(provider),
              ].filter(Boolean).join(' ')}
            </Note>
          )}
          {agreement.again ? <LookAgain of={agreement} /> : door
            ? <Button look="go" onClick={door.open}>{door.action}</Button>
            : blocked && computer.tasksKnown ? <Button look="go" icon={ArrowRightLeft} onClick={() => { openOver({ kind: 'rescue', computerId: computer.id }); }}>{w.alert.awayDo}</Button>
            : (
              <Button
                look={gentle ? 'go' : 'danger'}
                disabled={(rented && !review) || blocked || (sites.length > 0 && !offline)}
                busy={agreement.busy || removing}
                onClick={() => { void confirm(); }}
              >
                {label}
              </Button>
            )}
        </>
      )}
    >
      {planned && <p>{w.end.notStarted}</p>}
      {canPark && (
        <div className="vc-two-ways" role="group" aria-label={w.end.how}>
          <button type="button" aria-pressed={how === 'end'} onClick={() => { setHow('end'); }}>
            <Power size={20} aria-hidden="true" /><b>{w.end.endIt}</b><small>{w.end.endNote}</small>
          </button>
          <button type="button" aria-pressed={how === 'park'} onClick={() => { setHow('park'); }}>
            <Snowflake size={20} aria-hidden="true" /><b>{w.end.parkIt}</b>
            <small>{!parkedPrice ? w.end.parkNoteUnknown : back && back > 0 ? w.end.parkNoteBack(f.money(parkedPrice), f.span(back)) : w.end.parkNote(f.money(parkedPrice))}</small>
          </button>
        </div>
      )}
      {!rented && <p>{w.end.ownNote}</p>}
      {rented && !review && !door && !agreement.error && <Spinner>{w.common.loading}</Spinner>}
      {running.length > 0 && !blocked && (
        <>
          <h3>{w.end.running(running.length, names(running))}</h3>
          {rented && <Segments
            label={w.end.whatAbout}
            value={run}
            options={[
              { value: 'finish', label: longest > 0 ? w.end.finish(running.length, f.span(longest)) : w.end.finishOnly(running.length) },
              { value: 'stop', label: w.end.stopNow(running.length) },
            ]}
            onChange={setRun}
          />}
          {rented && run === 'stop' && <Note hot>{parks ? w.end.startsOverBack(running.length) : w.end.startsOver(running.length)}</Note>}
        </>
      )}
      {sites.length > 0 && (
        <>
          <h3>{w.end.siteHere(sites.length, f.list(sites.map(item => item.subject)))}</h3>
          <Note hot>{w.end.offline(sites.length)}</Note>
          {sites.map(site => (
            <Button key={site.subjectId} wide icon={ArrowRightLeft} onClick={() => { open({ kind: 'plan', taskId: site.subjectId, away: true }); }}>
              {sites.length > 1 ? w.end.moveNamed(site.subject) : w.end.moveFirst}
            </Button>
          ))}
          <Switch label={w.end.takeOffline} note={w.end.errorPage} on={offline} onChange={setOffline} />
        </>
      )}
      {of('tasks_unknown').length > 0 && <Note hot>{w.end.tasksUnknown}</Note>}
      {of('no_tasks').length > 0 && <Note icon={Check}>{w.end.noTasks}</Note>}
      {deployments.map(item => <Note key={item.subjectId} hot>{w.end.deployment(item.subject)}</Note>)}
      {planning.length > 0 && (
        <>
          <h3>{w.end.planned}</h3>
          <ul className="vc-fate">{planning.map(item => <li key={item.subjectId}><b>{item.subject}</b>{waits && item.kind !== 'task_may_repeat' ? w.end.finishesFirst : fate(item)}</li>)}</ul>
        </>
      )}
      {!rented && !computer.tasksKnown && <Note hot>{w.end.tasksUnknown} {w.end.removeUnknown}</Note>}
      {blocked && computer.tasksKnown && (
        <>
          <h3>{w.end.removeBlocked}</h3>
          <ul className="vc-fate">{inTheWay.map(t => <li key={t.id}><b>{t.title}</b>{t.alwaysOn ? w.task.allTheTime : t.state === 'running' ? w.state.busy : t.startsAt && f.when(t.startsAt)}</li>)}</ul>
        </>
      )}
      {filesShown && (
        <>
          <h3>{w.end.files}</h3>
          {erases ? (
            <>
              <Note hot>{noCopy}</Note>
              <Note hot>{w.end.filesErasedForGood}</Note>
              <TextButton disabled={wished.looking} onClick={() => { wished.again?.(); }}>{w.end.tryCopyAgain}</TextButton>
            </>
          ) : copied || !copy
            ? (
              <>
                <Switch
                  label={w.end.keepCopy(copied?.destination || here)}
                  note={copied && copied.bytes > 0n && copied.takes ? w.end.copyNote(f.bytes(copied.bytes), f.span(toMs(copied.takes))) : (review.files && copyNote(review.files)) || w.end.copyNoteShort}
                  on={copy}
                  onChange={setCopy}
                />
                {!copy ? <Note hot>{w.end.filesErasedForGood}</Note> : review.files && <FilesNotes plan={review.files} here={here} />}
              </>
            )
            : review.files?.what === 'lost' ? <FilesNotes plan={review.files} here={here} /> : <Note hot>{w.end.filesErased}</Note>}
        </>
      )}
      {watcher && <Note hot icon={ShieldCheck}>{w.end.watcherLost(here)}</Note>}
    </Panel>
  );
}
