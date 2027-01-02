import { CircleCheck, LoaderCircle } from 'lucide-react';
import { explain } from '../apply.js';
import { providerOf } from '../computer.js';
import { useSay } from '../computers.js';
import { useCompute } from '../context.js';
import { Panel, PanelLoading } from '../panel.js';
import { Button, Note } from '../primitives.js';
import { useEndAgain } from '../problems.js';
import { useComputers } from '../queries.js';
import { LookAgain, SendingNote } from '../sending.js';
import { stuckWhy } from '../why.js';

/** The end was asked for and isn't confirmed, so the cost is still adding up. */
export function StuckPanel({ computerId }: { computerId: string }) {
  const { f, w } = useSay();
  const { close, go } = useCompute();
  const query = useComputers();
  const computer = query.data?.computers.find(c => c.id === computerId);
  const stuck = computer?.stillCharging;
  const { agreement, door, files, press } = useEndAgain(computer);

  if (query.isPending) return <PanelLoading title={w.stuck.title} />;
  if (!computer || !stuck) return <Panel title={w.stuck.title}><p>{w.common.gone}</p></Panel>;
  const provider = providerOf(computer, w);
  const rental = computer.rental;
  const kinds = stuck.remaining.map(kind => (kind === 'disk' ? w.receipt.disk : kind === 'address' ? w.receipt.address : w.receipt.server));

  return (
    <Panel
      title={w.stuck.title}
      footer={(
        <>
          {agreement.error && <div role="alert"><Note hot>{explain(agreement.error, w)}</Note></div>}
          <SendingNote of={agreement} />
          <div className="vc-two">
            {agreement.again ? <LookAgain of={agreement} /> : door ? <Button look="go" onClick={door.open}>{door.action}</Button> : <Button
              look="go"
              disabled={!agreement.review}
              busy={agreement.busy}
              onClick={() => { void press().then(done => { if (done) close(); }); }}
            >
              {w.stuck.tryNow}
            </Button>}
            {rental?.providerUrl && <Button onClick={() => { go({ to: 'url', href: rental.providerUrl }); }}>{w.stuck.openProvider(provider)}</Button>}
          </div>
        </>
      )}
    >
      <p className="vc-for">
        <b>{computer.name}</b>
        {[stuckWhy(stuck, w, provider) || w.stuck.says(provider), rental?.price?.hourly && w.stuck.adds(f.money(rental.price.hourly))].filter(Boolean).join(' ')}
      </p>
      <ul className="vc-proof">
        {files?.state === 'copied' && <li><CircleCheck size={18} aria-hidden="true" /><span><b>{w.receipt.filesKept}</b>{w.receipt.filesKeptAt(files.place)}</span></li>}
        <li className="vc-on">
          <LoaderCircle size={18} aria-hidden="true" />
          <span>
            <b>{w.stuck.tryingAgain}</b>
            {[
              stuck.lastTryAt && (stuck.tries > 0 ? w.stuck.tries(stuck.tries, f.number(stuck.tries), f.when(stuck.lastTryAt)) : w.stuck.lastTry(f.when(stuck.lastTryAt))),
              stuck.nextTryAt && w.stuck.next(f.when(stuck.nextTryAt)),
            ].filter(Boolean).join(w.common.period)}
          </span>
        </li>
      </ul>
      {kinds.length > 0 && <p>{w.stuck.remaining(f.list(kinds))}</p>}
      <p>{w.stuck.ifNot(provider)}</p>
    </Panel>
  );
}
