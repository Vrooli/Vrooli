import type { MessageInitShape } from '@bufbuild/protobuf';
import type { ChangeSchema } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Basis } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import { ArchiveRestore, CircleCheck, CircleX, FolderOutput, Globe, HardDrive, LoaderCircle, Lock, Server, ShieldCheck, Trash2, TriangleAlert } from 'lucide-react';
import type { LucideIcon } from 'lucide-react';
import type { ReactNode } from 'react';
import { useAgreement } from '../apply.js';
import { useSay } from '../computers.js';
import { useCompute } from '../context.js';
import { amountOf, toDate } from '../format.js';
import { useLeftOut } from '../files.js';
import { doorFor } from '../gate.js';
import { Panel, PanelLoading } from '../panel.js';
import { addsLine, agreedMost } from '../price.js';
import { Button, Note, Progress } from '../primitives.js';
import { useAccounts, useComputers, useReceipt } from '../queries.js';
import { LookAgain, SendingNote } from '../sending.js';
import { filesWhy } from '../why.js';

const HOUR = 3_600_000;
/** What bringing one back is priced for: as long as it ran, within reason. */
const LEAST = HOUR;
const LONGEST = 12 * HOUR;

function Line({ icon: Icon, title, children, on }: { icon: LucideIcon; title: string; children?: ReactNode; on?: boolean }) {
  return <li className={on ? 'vc-on' : undefined}><Icon size={18} aria-hidden="true" /><span><b>{title}</b>{children}</span></li>;
}

/** The proof: what it cost, where the files are, and that everything it had is really gone. */
export function ReceiptPanel({ rentalId }: { rentalId: string }) {
  const { f, w } = useSay();
  const compute = useCompute();
  const { go, say } = compute;
  const leftOut = useLeftOut();
  const query = useReceipt(rentalId);
  const receipt = query.data?.receipt;
  const accounts = useAccounts().data?.accounts;
  const back = useComputers().data?.computers.find(c => c.rental?.rentalId === rentalId);

  // Without a "most it could be" it was kept by the month, and comes back that way.
  const monthly = receipt !== undefined && receipt.atMost === undefined;
  const ran = receipt?.startedAt && receipt.endedAt ? toDate(receipt.endedAt).getTime() - toDate(receipt.startedAt).getTime() : HOUR;
  const again = Math.max(LEAST, Math.min(LONGEST, Math.round(ran / HOUR) * HOUR));
  const change: MessageInitShape<typeof ChangeSchema> | undefined = receipt?.canBringBack && !back
    ? { computerId: rentalId, action: { case: 'bringBack', value: monthly ? { keep: true } : { duration: { seconds: BigInt(again / 1000), nanos: 0 } } } }
    : undefined;
  const agreement = useAgreement(change);
  const { review } = agreement;

  if (query.isPending) return <PanelLoading title={w.receipt.rented} />;
  if (!receipt) return <Panel title={w.receipt.rented}><p>{w.receipt.notFound}</p></Panel>;

  const provider = receipt.providerName || w.gate.provider;
  const cost = receipt.cost && amountOf(receipt.cost);
  const most = receipt.atMost && amountOf(receipt.atMost);
  const under = receipt.cost && receipt.atMost && receipt.atMost.micros > receipt.cost.micros
    ? { ...receipt.atMost, micros: receipt.atMost.micros - receipt.cost.micros } : undefined;
  const files = receipt.files;
  // An address has no files to miss.
  const stayed = [
    { icon: HardDrive, note: w.files.disksLeftNote, items: files?.disks.filter(d => d.kind !== 'address') ?? [] },
    { icon: Globe, note: '', items: files?.disks.filter(d => d.kind === 'address') ?? [] },
  ].filter(({ items }) => items.length > 0).map(({ icon, note, items }) => {
    const known = items.flatMap(d => (d.monthly ? [d.monthly] : []));
    // Only a sum of prices that are all known is a price.
    const monthly = known[0] && known.length === items.length ? w.files.disksLeftCost(f.money({ ...known[0], micros: known.reduce((sum, m) => sum + m.micros, 0n) })) : '';
    return { icon, names: f.list(items.map(d => d.name || d.id)), text: [note, monthly].filter(Boolean).join(' ') };
  });
  // It was rented for tasks and could not run any.
  const unused = receipt.endedBy === 'cannot_take_tasks';
  const waiting = receipt.gone.filter(item => !item.confirmedGoneAt).map(item => (item.kind === 'disk' ? w.receipt.disk : item.kind === 'address' ? w.receipt.address : w.receipt.server));
  const goneAt = receipt.gone.flatMap(item => (item.confirmedGoneAt ? [item.confirmedGoneAt] : [])).sort((a, b) => Number(b.seconds - a.seconds))[0];
  const door = review || agreement.locked ? doorFor({
    review, locked: agreement.locked, providerId: accounts?.find(a => a.providerName === receipt.providerName)?.providerId ?? '', providerName: provider,
  }, compute) : undefined;
  const adds = agreedMost(review);
  const price = monthly ? review?.monthly && w.receipt.bringBackMonthly(f.money(review.monthly)) : adds && w.receipt.bringBackFor(f.money(adds), f.span(again));

  return (
    <Panel
      title={receipt.computerName}
      footer={back
        ? <Button icon={Server} onClick={() => { go({ to: 'computer', id: back.id }); }}>{w.computer.open(back.name)}</Button>
        : receipt.canBringBack && (
          <>
            <SendingNote of={agreement} />
            {door ? <Note icon={Lock}>{door.text}</Note> : !monthly && adds && <Note icon={ShieldCheck}>{addsLine(review, { f, w })}</Note>}
            {agreement.again ? <LookAgain of={agreement} /> : door
              ? <Button onClick={door.open}>{door.action}</Button>
              : (
                <Button
                  icon={ArchiveRestore}
                  disabled={!review}
                  busy={agreement.busy}
                  onClick={() => {
                    void agreement.agree().then(operation => {
                      if (!operation) return;
                      go(operation.computerId ? { to: 'computer', id: operation.computerId } : { to: 'home' });
                      say(w.receipt.didBringBack(receipt.computerName));
                    });
                  }}
                >
                  {price ?? w.receipt.bringBack}
                </Button>
              )}
          </>
        )}
    >
      <p className="vc-sum">
        <b>{receipt.cost ? f.money(receipt.cost) : w.common.unknown}</b>
        {under && <span>{w.receipt.under(f.money(under))}</span>}
      </p>
      {cost !== undefined && most !== undefined && most > 0 && <Progress value={cost / most} />}
      {receipt.basis === Basis.OUR_COUNT && <p>{w.receipt.counted}</p>}
      <ul className="vc-proof">
        <Line icon={Server} title={w.receipt.rented}>{receipt.startedAt ? w.receipt.rentedAt(f.when(receipt.startedAt), provider) : w.receipt.rentedFrom(provider)}</Line>
        {receipt.taskTitles.map(title => <Line key={title} icon={unused ? CircleX : CircleCheck} title={title}>{unused ? w.receipt.taskNever : receipt.endedBy === 'tasks_done' ? w.receipt.taskFinished : w.receipt.taskDone}</Line>)}
        {files?.state === 'copied' && <Line icon={FolderOutput} title={w.receipt.filesKept}>{files.keptUntil ? w.receipt.filesKeptUntil(files.place, f.day(files.keptUntil)) : w.receipt.filesKeptAt(files.place)}{files.folders.length > 0 && <small>{f.list(files.folders)}</small>}{files.leftOut.length > 0 && <small>{leftOut(files.leftOut)}</small>}</Line>}
        {files?.state === 'waiting' && <Line icon={LoaderCircle} on title={w.receipt.filesWaiting}>{w.receipt.filesWaitingAt(files.place)}</Line>}
        {files?.state === 'erased' && <Line icon={Trash2} title={w.receipt.filesErased}>{w.receipt.filesErasedNote}</Line>}
        {files?.state === 'lost' && <Line icon={TriangleAlert} title={w.receipt.filesLost}>{filesWhy(files, { f, w }) || w.receipt.filesLostNote}</Line>}
        {stayed.map(({ icon, names, text }) => <Line key={names} icon={icon} title={w.files.disksLeft(names, provider)}>{text}</Line>)}
        {files?.state === 'none' && <Line icon={FolderOutput} title={w.receipt.noFiles}>{w.receipt.noFilesNote}</Line>}
        {receipt.reallyGone && goneAt
          ? <Line icon={ShieldCheck} title={w.receipt.reallyGone}>{[w.receipt.confirmed(provider, f.when(goneAt)), !files?.disks.length && w.receipt.nothingLeft].filter(Boolean).join(' ')}</Line>
          : <Line icon={LoaderCircle} on title={w.receipt.notYet}>{waiting.length > 0 && w.receipt.waitingFor(f.list([...new Set(waiting)]))}</Line>}
      </ul>
    </Panel>
  );
}

