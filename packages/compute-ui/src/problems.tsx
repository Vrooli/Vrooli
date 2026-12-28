import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import type { Entry } from '@vrooli/proto-types/compute-manager/v1/activity/activity_pb';
import type { Computer } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { ComputerState, Tenure } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import type { LucideIcon } from 'lucide-react';
import { FolderSync, Hand, ServerCrash, ShieldCheck, TriangleAlert, WifiOff } from 'lucide-react';
import type { HTMLAttributes, ReactNode } from 'react';
import { explain, useAgreement } from './apply.js';
import { askTitle, askedFor } from './asked.js';
import { hereName, isRented, providerOf } from './computer.js';
import type { Say } from './computer.js';
import { useSay } from './computers.js';
import type { Compute } from './context.js';
import { useCompute } from './context.js';
import { amountOf, toDate } from './format.js';
import { doorFor } from './gate.js';
import { addsLine, agreedMost } from './price.js';
import { Button, Note, cx } from './primitives.js';
import { useActivity, useComputers, useOperations, useReceipt, useWatcher } from './queries.js';
import { LookAgain, SendingNote } from './sending.js';

type Ways = Pick<Compute, 'open' | 'go'>;
/** Activity can know that something is wrong before, or without, the computer itself. */
type Known = Pick<Computer, 'id' | 'name' | 'tasks' | 'tasksKnown' | 'lastSeenAt'> & { provider: string };

export interface AttentionItem {
  id: string;
  /** Something that should not wait, as opposed to something worth a look. */
  hot: boolean;
  icon: LucideIcon;
  title: string;
  text: string;
  action?: { label: string; run: () => void };
}

interface RowProps {
  item: Omit<AttentionItem, 'id'>;
  /** Stands in for the action when pressing it changes something right here. */
  button?: ReactNode;
  /** What became of that press. */
  children?: ReactNode;
}

export function AttentionRow({ item, button, children }: RowProps) {
  const { icon: Icon, action } = item;
  return (
    <li className={cx(item.hot && 'vc-hot')}>
      <Icon size={20} aria-hidden="true" />
      <div>
        <p><b>{item.title}</b>{item.text && <span>{item.text}</span>}</p>
        {children}
      </div>
      {button ?? (action && <Button look={item.hot ? 'go' : 'plain'} onClick={action.run}>{action.label}</Button>)}
    </li>
  );
}

/** It never started, so the next best one is offered for the same task. */
export function neverStarted({ id, name, provider, tasks }: Known, { w }: Say, { open, go }: Ways): AttentionItem {
  const task = tasks[0];
  return {
    id: `failed-${id}`, hot: true, icon: ServerCrash, title: w.alert.failed(name), text: w.alert.failedText(provider),
    action: { label: w.alert.failedDo, run: () => { if (task) open({ kind: 'plan', taskId: task.id }); else go({ to: 'more' }); } },
  };
}

/** Nothing is heard from it. Its tasks are the only thing a person can still help. */
export function notAnswering({ id, name, tasks, tasksKnown, lastSeenAt }: Known, { f, w }: Say, { open }: Ways): AttentionItem {
  const count = tasks.length;
  const text = [lastSeenAt && w.alert.lastSeen(f.when(lastSeenAt)), count ? w.alert.awayTasks(count, f.number(count)) : tasksKnown && w.alert.awayNone].filter(Boolean).join(' ');
  return {
    id: `away-${id}`, hot: true, icon: WifiOff, title: w.alert.away(name), text,
    ...(count ? { action: { label: w.alert.awayDo, run: () => { open({ kind: 'rescue', computerId: id }); } } } : {}),
  };
}

/** Asks the provider once more to end a rental whose end isn't confirmed. */
export function useEndAgain(computer: Computer | undefined) {
  const compute = useCompute();
  const { say, w } = compute;
  const files = useReceipt(computer?.rental?.rentalId ?? '').data?.receipt?.files;
  // Trying again never needs the files again: they were taken home before the first try.
  const agreement = useAgreement(computer?.stillCharging ? { computerId: computer.id, action: { case: 'endNow', value: { copyFiles: files?.state !== 'copied' } } } : undefined);
  const press = async (): Promise<boolean> => {
    if (!computer || !await agreement.agree()) return false;
    say(w.stuck.didTry(providerOf(computer, w)));
    return true;
  };
  // It costs nothing, so only a sign-in can stand in the way.
  const door = agreement.locked ? doorFor({ locked: true, providerId: '', providerName: '', toEnd: true }, compute) : undefined;
  return { agreement, door, files, press };
}

function StillCharging({ computer }: { computer: Computer }) {
  const { f, w } = useSay();
  const { agreement, door, press } = useEndAgain(computer);
  const since = computer.stillCharging?.since;
  const soFar = computer.rental?.soFar;
  return (
    <AttentionRow
      item={{
        hot: true, icon: TriangleAlert, title: w.alert.stuck(computer.name),
        text: [since && w.alert.since(f.when(since)), soFar && w.alert.soFar(f.money(soFar)), w.stuck.says(providerOf(computer, w))].filter(Boolean).join(' '),
      }}
      button={agreement.again
        ? <LookAgain of={agreement} />
        : door ? <Button look="go" onClick={door.open}>{door.action}</Button>
        : <Button look="go" disabled={!agreement.review} busy={agreement.busy} onClick={() => { void press(); }}>{w.stuck.tryNow}</Button>}
    >
      {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
      <SendingNote of={agreement} />
    </AttentionRow>
  );
}

/** Ending it later is the one thing that still saves the files, so its price is on the button. */
function FilesAtRisk({ computer }: { computer: Computer }) {
  const { f, w } = useSay();
  const compute = useCompute();
  const { rental } = computer;
  const plan = rental?.files;
  const ends = rental?.endsAt;
  const enough = plan?.enoughUntil;
  const helps = enough !== undefined && toDate(enough) > compute.clock() && computer.state !== ComputerState.ENDING;
  const agreement = useAgreement(helps ? { computerId: computer.id, action: { case: 'changeEnd', value: { endsAt: timestampFromDate(toDate(enough)) } } } : undefined);
  const { review } = agreement;
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: rental?.providerId ?? '', providerName: providerOf(computer, w) }, compute) : undefined;
  const adds = agreedMost(review);
  if (!plan) return null;
  const folders = f.list(plan.folders);
  const why = plan.what === 'lost' ? `${w.files.lost} ${plan.riskDetail}`
    : plan.risk === 'too_late' ? (folders && ends ? w.files.tooLateFor(folders, f.when(ends)) : w.files.tooLate)
      : `${plan.risk === 'failing' ? w.files.failing : w.files.cannot} ${plan.riskDetail}`;
  let button: ReactNode;
  if (helps) {
    button = agreement.again ? <LookAgain of={agreement} />
      : door ? <Button look="go" onClick={door.open}>{door.action}</Button>
        : (
          <Button
            look="go"
            disabled={!review}
            busy={agreement.busy}
            onClick={() => { void agreement.agree().then(done => { if (done) compute.say(w.end.endChanged(computer.name, f.when(enough))); }); }}
          >
            {adds ? w.files.moreTimeFor(f.money(adds)) : w.files.moreTime}
          </Button>
        );
  }
  return (
    <AttentionRow
      item={{ hot: true, icon: FolderSync, title: w.files.risk(computer.name), text: [why, helps && w.files.riskUntil(f.when(enough)), !door && addsLine(review, { f, w })].filter(Boolean).join(' ') }}
      button={button}
    >
      {door && <Note hot>{door.text}</Note>}
      {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
      <SendingNote of={agreement} />
    </AttentionRow>
  );
}

function Unwatched({ computer }: { computer: Computer }) {
  const { w } = useSay();
  const { go } = useCompute();
  const here = hereName(useComputers().data?.computers, w);
  return (
    <AttentionRow item={{
      hot: true, icon: ShieldCheck, title: w.alert.unwatchedOne(computer.name, here), text: w.alert.unwatchedText,
      action: { label: w.alert.unwatchedDo, run: () => { go({ to: 'watcher' }); } },
    }}
    />
  );
}

/** Agents that wait for the person's answer about this computer. */
function Asks({ computer, entries }: { computer: Computer; entries: readonly Entry[] }) {
  const say = useSay();
  const { go } = useCompute();
  const operations = useOperations().data?.operations;
  return entries.map(entry => {
    const change = operations?.find(one => one.id === entry.operationId)?.change;
    return (
      <AttentionRow
        key={entry.id}
        item={{
          hot: true, icon: Hand, title: askTitle(entry, say), text: change ? askedFor(change, computer.name, say) : '',
          action: { label: say.w.ask.answer, run: () => { go({ to: 'ask', operationId: entry.operationId }); } },
        }}
      />
    );
  });
}

/** Whether the end as it stands now loses files. More time that was just given counts before it is measured again. */
function losesFiles({ rental, state, tenure }: Computer): boolean {
  const plan = rental?.files;
  if (!plan || plan.what === 'erase' || tenure !== Tenure.UNTIL) return false;
  if (state === ComputerState.STILL_CHARGING || state === ComputerState.NEVER_STARTED) return false;
  const given = plan.risk === 'too_late' && rental.endsAt && plan.enoughUntil && toDate(rental.endsAt) >= toDate(plan.enoughUntil);
  return (plan.risk !== '' || plan.what === 'lost') && !given;
}

/**
 * What is wrong with one computer that costs money or files, and what an
 * agent asks about it, for the top of its own page. What is wrong comes from
 * the computer itself, so it never says something else than the rest of that
 * page. Nothing at all when all is well.
 */
export function ComputerProblems({ computer, ...props }: { computer: Computer } & Omit<HTMLAttributes<HTMLUListElement>, 'children' | 'className'>) {
  const say = useSay();
  const compute = useCompute();
  // Someone who just chose a watcher has nothing left to do.
  const comes = useWatcher().data?.watcher?.state === WatchState.INSTALLING;
  const asks = (useActivity().data?.needsYou ?? []).filter(entry => entry.kind === 'agent_asks' && entry.subjectId === computer.id);
  const { state, rental, tenure } = computer;
  const known = { ...computer, provider: providerOf(computer, say.w) };
  const rows = [
    state === ComputerState.STILL_CHARGING && <StillCharging key="stuck" computer={computer} />,
    state === ComputerState.NEVER_STARTED && <AttentionRow key="failed" item={neverStarted(known, say, compute)} />,
    // A computer you own may sleep. It matters when work waits on it.
    state === ComputerState.NOT_ANSWERING && (isRented(computer) || computer.tasks.length > 0) && <AttentionRow key="away" item={notAnswering(known, say, compute)} />,
    losesFiles(computer) && <FilesAtRisk key="files" computer={computer} />,
    state === ComputerState.ON && tenure === Tenure.UNTIL && rental?.watched === false && !comes && <Unwatched key="unwatched" computer={computer} />,
    asks.length > 0 && <Asks key="asks" computer={computer} entries={asks} />,
  ].filter(Boolean);
  return rows.length ? <ul aria-label={say.w.activity.needs} {...props} className="vc-heads">{rows}</ul> : null;
}
