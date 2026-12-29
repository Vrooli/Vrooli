import type { Agreement } from './apply.js';
import { useCompute } from './context.js';
import { AlsoKnow } from './consequences.js';
import { Button, Note, Spinner } from './primitives.js';

/** What to know before the button: what else it costs or does, why it can't be done, and what became of the last press. */
export function SendingNote({ of, worded }: { of: Agreement; worded?: readonly string[] }) {
  return <><AlsoKnow items={of.review?.consequences ?? []} worded={worded} /><Sent of={of} /></>;
}

function Sent({ of: { sending, looked, cannot } }: { of: Agreement }) {
  const { w } = useCompute();
  switch (sending.state) {
    case 'refused': return <div role="alert"><Note hot>{sending.message}</Note></div>;
    case 'unsure': return sending.checking
      ? <Spinner>{w.change.unsure}</Spinner>
      : <div role="alert"><Note hot>{w.change.unsureStill}</Note></div>;
    default: return cannot ? <div role="alert"><Note hot>{cannot}</Note></div> : looked ? <div role="status"><Note>{looked}</Note></div> : null;
  }
}

/** Stands where the main button was once a review is used up. The next press needs a price the person has seen. */
export function LookAgain({ of: { again, looking }, wide }: { of: Agreement; wide?: boolean }) {
  const { w } = useCompute();
  return <Button wide={wide === true} busy={looking} onClick={() => { again?.(); }}>{w.change.again}</Button>;
}
