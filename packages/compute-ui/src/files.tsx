import type { Computer, FilesPlan } from '@vrooli/proto-types/compute-manager/v1/computers/computers_pb';
import { Clock, FolderOutput, TriangleAlert } from 'lucide-react';
import { useState } from 'react';
import { explain, useAgreement } from './apply.js';
import { hereName, providerOf } from './computer.js';
import { useSay } from './computers.js';
import { useCompute } from './context.js';
import { amountOf, toMs } from './format.js';
import { doorFor } from './gate.js';
import { addsLine, agreedMost } from './price.js';
import { Button, Note, Spinner, Switch } from './primitives.js';
import { useComputers } from './queries.js';
import { LookAgain, SendingNote } from './sending.js';

/** The names of what a copy never holds. */
export function useLeftOut(): (kinds: readonly string[]) => string {
  const { f, w } = useSay();
  const names: Record<string, string | undefined> = {
    home: w.files.home, programs: w.files.programs, databases: w.files.databases, system: w.files.system, added_disks: w.files.addedDisks,
  };
  return kinds => {
    const known = kinds.flatMap(kind => names[kind] ?? []);
    return known.length ? w.files.leftOut(f.list(known)) : '';
  };
}

/**
 * What a person would otherwise find out too late: what isn't copied, and what
 * could go wrong. `riskSaid` is for a page that leads with that already.
 */
export function FilesNotes({ plan, here, keeperSaid, riskSaid }: { plan: FilesPlan; here: string; keeperSaid?: boolean; riskSaid?: boolean }) {
  const { f, w } = useSay();
  const leftOut = useLeftOut();
  if (plan.what === 'erase') return <Note hot>{w.end.filesErasedForGood}</Note>;
  if (plan.what === 'lost') return riskSaid ? null : <Note hot icon={TriangleAlert}>{w.files.lost} {plan.riskDetail}</Note>;
  // The box around it already says who keeps the files. It never says that they'd be lost.
  const off = keeperSaid && plan.whileOff?.where === 'watcher' ? undefined : plan.whileOff;
  const whenOff = !off ? ''
    : off.where === 'lost' ? w.files.offLost(here)
      : off.where === 'provider' && off.perDay && amountOf(off.perDay) > 0 ? w.files.offPaid(here, off.place, f.money(off.perDay))
        : w.files.offKept(here, off.place);
  const risks: Record<string, string | undefined> = { too_late: w.files.tooLate, failing: w.files.failing, cannot: w.files.cannot };
  const missing = leftOut(plan.leftOut);
  return (
    <>
      {plan.risk && !riskSaid && <Note hot icon={TriangleAlert}>{risks[plan.risk] ?? w.files.cannot} {plan.riskDetail}</Note>}
      {(plan.folders.length > 0 || missing) && (
        <Note icon={FolderOutput}>{[plan.folders.length > 0 && w.files.only(f.list(plan.folders)), missing].filter(Boolean).join(' ')}</Note>
      )}
      {whenOff && <Note hot={off?.where === 'lost'}>{whenOff}</Note>}
    </>
  );
}

/** How big the copy is and how long it takes, once the computer has been measured. */
export function useCopyNote(): (plan: FilesPlan) => string {
  const { f, w } = useSay();
  return plan => [
    plan.bytes !== undefined && (plan.takes ? w.files.size(f.bytes(plan.bytes), f.span(toMs(plan.takes))) : f.bytes(plan.bytes)),
    plan.keptFor && w.files.keptFor(f.number(Math.round(toMs(plan.keptFor) / 86_400_000)), Math.round(toMs(plan.keptFor) / 86_400_000)),
  ].filter(Boolean).join(w.common.period);
}

/** What happens to the files when this rental ends, and changing that. Nothing changes before it is agreed to. */
export function FilesAtEnd({ computer }: { computer: Computer }) {
  const { f, w } = useSay();
  const compute = useCompute();
  const here = hereName(useComputers().data?.computers, w);
  const copyNote = useCopyNote();
  const [draft, setDraft] = useState<{ copyFiles: boolean }>();
  const agreement = useAgreement(draft && { computerId: computer.id, action: { case: 'changeEnd', value: draft } });
  const rental = computer.rental;
  const plan = rental?.files;
  if (!plan || !rental) return null;
  const { reset, busy, error } = agreement;
  const review = draft ? agreement.review : undefined;
  const copies = draft?.copyFiles ?? plan.what !== 'erase';
  const shown = review?.files ?? plan;
  const adds = agreedMost(review);
  const door = review || agreement.locked ? doorFor({ review, locked: agreement.locked, providerId: rental.providerId, providerName: providerOf(computer, w) }, compute) : undefined;
  const label = adds ? w.until.payMore(f.money(adds))
    : copies ? w.files.keepThem : w.files.eraseThem;
  const agree = async () => {
    if (!await agreement.agree()) return;
    compute.say(copies ? w.files.didKeep : w.files.didErase);
    setDraft(undefined);
  };
  return (
    <section className="vc-files-end">
      <Switch
        label={w.end.keepCopy(plan.place || here)}
        note={copies ? copyNote(shown) : ''}
        on={copies}
        disabled={busy}
        onChange={on => {
          reset();
          setDraft(on === (plan.what !== 'erase') ? undefined : { copyFiles: on });
        }}
      />
      {(copies || !draft) && <FilesNotes plan={shown} here={here} keeperSaid riskSaid={!draft} />}
      {draft && (
        <>
          {draft.copyFiles === false && <Note hot>{w.end.filesErasedForGood}</Note>}
          {error ? <div role="alert"><Note hot>{explain(error, w)}</Note></div> : !review && !door && <Spinner>{w.plan.pricing}</Spinner>}
          {door ? <Note hot>{door.text}</Note> : adds && <Note icon={Clock}>{addsLine(review, { f, w })}</Note>}
          <SendingNote of={agreement} />
          <div className="vc-pair">
            {agreement.again ? <LookAgain of={agreement} /> : door
              ? <Button look="go" onClick={door.open}>{door.action}</Button>
              : <Button look={draft.copyFiles === false ? 'danger' : 'go'} disabled={!review} busy={busy} onClick={() => { void agree(); }}>{label}</Button>}
            <Button onClick={() => { reset(); setDraft(undefined); }}>{w.common.cancel}</Button>
          </div>
        </>
      )}
    </section>
  );
}
