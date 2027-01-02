import type { MessageInitShape } from '@bufbuild/protobuf';
import type { ChangeSchema, Offer } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Gate, Stock } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { WatchState } from '@vrooli/proto-types/compute-manager/v1/watch/watch_pb';
import { useId, useState } from 'react';
import { explain, useAgreement } from './apply.js';
import { hereName, specs, whence } from './computer.js';
import { useSay } from './computers.js';
import { useCompute } from './context.js';
import { FilesNotes, useCopyNote } from './files.js';
import { doorFor } from './gate.js';
import { Button, Facts, HardwarePicture, Note, Spinner, Switch } from './primitives.js';
import { useComputers, useWatcher } from './queries.js';
import { LookAgain, SendingNote } from './sending.js';

interface OfferListProps {
  offers: readonly Offer[];
  /** Rented with no end, at the monthly price. */
  keep: boolean;
  /** How long it is for otherwise. */
  durationMs: number;
  /** The offer that is open. */
  openId: string | undefined;
  onOpen: (id: string | undefined) => void;
}

/** What can be rented, best first. One opens at a time, with the whole price before the button. */
export function OfferList({ offers, keep, durationMs, openId, onOpen }: OfferListProps) {
  const { w } = useCompute();
  const best = offers.find(offer => offer.stock !== Stock.SOLD_OUT);
  if (!offers.length) return <p className="vc-none">{w.offers.nothing}</p>;
  return (
    <ul className="vc-offers">
      {offers.map(offer => (
        <OfferRow
          key={offer.id}
          offer={offer}
          best={offer === best}
          keep={keep}
          durationMs={durationMs}
          open={offer.id === openId && offer.stock !== Stock.SOLD_OUT}
          onToggle={() => { onOpen(offer.id === openId ? undefined : offer.id); }}
        />
      ))}
    </ul>
  );
}

interface OfferRowProps {
  offer: Offer;
  best: boolean;
  keep: boolean;
  durationMs: number;
  open: boolean;
  onToggle: () => void;
}

function OfferRow({ offer, best, keep, durationMs, open, onToggle }: OfferRowProps) {
  const say = useSay();
  const { f, w } = say;
  const id = useId();
  const soldOut = offer.stock === Stock.SOLD_OUT;
  const price = keep ? offer.price?.monthly : offer.about;
  // A server that names offers by what they are writes the memory in the name.
  // Then the name says what the specs would, and the provider's own name for the
  // size moves below it. A raw name keeps the specs.
  const memory = offer.hardware?.memoryBytes;
  const readable = Boolean(memory && offer.name.includes(f.bytes(memory)));
  const from = whence(offer, say);
  return (
    <li className="vc-offer" data-open={open || undefined}>
      <button type="button" className="vc-o" aria-expanded={open} aria-controls={open ? id : undefined} disabled={soldOut} onClick={onToggle}>
        <HardwarePicture kind={offer.hardware?.picture} />
        <span className="vc-n">
          <b>{offer.name}</b>{best && <i>{w.offers.best}</i>}
          {!readable && <small>{specs(offer.hardware, say)}</small>}
          <small>{[readable ? f.dots([from, offer.size]) : from, offer.stock === Stock.UNKNOWN && w.offers.stockUnknown].filter(Boolean).join(w.common.period)}</small>
        </span>
        <span className="vc-p">
          {soldOut
            ? <><strong className="vc-so">{w.offers.soldOut}</strong>{offer.stockCheckedAt && <small>{w.offers.checked(f.when(offer.stockCheckedAt))}</small>}</>
            : <><strong>{price ? f.money(price) : w.common.unknown}</strong><small>{keep ? w.offers.aMonth : w.offers.forSpan(f.span(durationMs))}</small></>}
        </span>
      </button>
      {open && <Deal id={id} offer={offer} keep={keep} durationMs={durationMs} />}
    </li>
  );
}

function Deal({ id, offer, keep, durationMs }: { id: string; offer: Offer; keep: boolean; durationMs: number }) {
  const { f, w, now } = useSay();
  const compute = useCompute();
  const { go, say } = compute;
  const here = hereName(useComputers().data?.computers, w);
  const watched = useWatcher().data?.watcher?.state === WatchState.WATCHING;
  const copyNote = useCopyNote();
  const [copy, setCopy] = useState(true);
  const change: MessageInitShape<typeof ChangeSchema> = {
    action: {
      case: 'rent',
      value: { offerId: offer.id, name: offer.name, term: keep ? { case: 'keep', value: true } : { case: 'duration', value: { seconds: BigInt(Math.round(durationMs / 1000)), nanos: 0 } }, ...(copy ? {} : { copyFiles: false }) },
    },
  };
  const agreement = useAgreement(change);
  const { review, error } = agreement;
  const door = doorFor({ review, locked: agreement.locked, gate: offer.gate, providerId: offer.providerId, providerName: offer.providerName, toRent: true }, compute);
  const over = (review?.gate ?? offer.gate) === Gate.OVER_LIMIT;
  const fullHour = !keep && review?.consequences.some(item => item.kind === 'billed_by_full_hour');
  // The review says this itself, above the button.
  const onlyWhileOn = review?.consequences.some(item => item.kind === 'only_while_on') === true;
  const notes = [
    keep ? w.offers.bills(offer.providerName) : onlyWhileOn ? '' : watched ? w.offers.onTime(here) : w.offers.onlyWhileOn(here),
    fullHour && w.offers.fullHour,
    offer.price?.taxBasis === 'before tax' && w.offers.beforeTax,
  ].filter(Boolean).join(' ');

  return (
    <div className="vc-deal" id={id}>
      {review ? (
        <Facts
          items={keep ? [
            review.about && [w.offers.restOf(f.month(now)), f.money(review.about)],
            review.monthly && [w.offers.thenEach, f.money(review.monthly)],
            [w.offers.ends, w.offers.whenYouSay],
          ] : [
            review.readyAbout && [w.offers.readyAbout, f.when(review.readyAbout)],
            review.endsAt && [w.offers.ends, f.when(review.endsAt)],
            review.atMost && [w.offers.atMost, f.money(review.atMost)],
          ]}
        />
      ) : error ? <div role="alert"><Note hot>{explain(error, w)}</Note></div> : !door && <Spinner>{w.plan.pricing}</Spinner>}
      {!keep && review?.files && (
        <>
          <Switch label={w.end.keepCopy(review.files.place || here)} note={copy ? copyNote(review.files) : ''} on={copy} onChange={setCopy} />
          <FilesNotes plan={review.files} here={here} />
        </>
      )}
      <SendingNote of={agreement} worded={['billed_by_full_hour']} />
      <div className="vc-acts">
        <p>{door ? door.text : notes}</p>
        {agreement.again ? <LookAgain of={agreement} /> : door
          ? <Button look={over ? 'plain' : 'go'} onClick={door.open}>{door.action}</Button>
          : (
            <Button
              look="go"
              disabled={!review?.digest}
              busy={agreement.busy}
              onClick={() => {
                void agreement.agree().then(operation => {
                  if (!operation) return;
                  go(operation.computerId ? { to: 'computer', id: operation.computerId } : { to: 'home' });
                  say(w.offers.renting(offer.name));
                });
              }}
            >
              {w.offers.rent}
            </Button>
          )}
      </div>
    </div>
  );
}
