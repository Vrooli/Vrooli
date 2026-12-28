import type { Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { Gate } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Compute } from './context.js';
import { reviewWhy } from './why.js';

export interface Door {
  /** What stands in the way. */
  text: string;
  /** What opens it. */
  action: string;
  open: () => void;
}

interface GateFacts {
  review?: Review | undefined;
  /** What the offer says already, before there is a review. */
  gate?: Gate;
  providerId: string;
  providerName: string;
  /** The server wants a sign-in, whatever the session says. */
  locked?: boolean;
  /** Ending or parking, rather than paying for something. */
  toEnd?: boolean;
  /** Renting something new. */
  toRent?: boolean;
  /** Answering an agent. */
  toAnswer?: boolean;
  /** Whoever is reading this decides, so that an agent must ask is settled. */
  asked?: boolean;
}

/** What stands between the person and this, with the one button that opens it. Nothing when it's open. */
export function doorFor({ review, gate = Gate.UNSPECIFIED, providerId, providerName, toEnd, toRent, toAnswer, asked, locked }: GateFacts, { f, w, go, session, openOver }: Compute): Door | undefined {
  const name = providerName || w.gate.provider;
  const limit = review?.limit;
  const reason = review && reviewWhy(review, w, name);
  const accounts = () => { go({ to: 'accounts' }); };
  const account = () => { go({ to: 'account', providerId, permission: 'rent' }); };
  switch (review?.gate ?? gate) {
    case Gate.NOT_CONNECTED: return { text: w.gate.connect(name), action: w.gate.connectDo(name), open: account };
    case Gate.LOOK_ONLY: return { text: w.gate.look(name), action: toEnd ? w.gate.allowChanges(name) : w.gate.lookDo(name), open: account };
    case Gate.KEY_REFUSED: return { text: w.gate.key(name), action: w.gate.keyDo(name), open: account };
    case Gate.NO_LIMIT_SET: return { text: w.gate.noLimit, action: w.gate.noLimitDo, open: accounts };
    case Gate.OVER_LIMIT: return {
      text: limit?.limit
        ? limit.overBy ? w.gate.overBy(f.money(limit.limit), f.money(limit.overBy)) : w.gate.over(f.money(limit.limit))
        : reason || w.gate.noLimit,
      action: w.gate.overDo,
      open: accounts,
    };
    case Gate.NO_CREDIT: return { text: reason || w.gate.credit, action: w.gate.creditDo, open: accounts };
    case Gate.AGENT_MUST_ASK: if (asked) break; return { text: reason || w.gate.ask, action: w.gate.creditDo, open: accounts };
    default: break;
  }
  // The price is agreed to by the owner. Whatever else stands in the way is settled first.
  const prove = () => { openOver({ kind: 'sign-in' }); };
  const signIn = { text: w.door.needed, action: toAnswer ? w.door.toAnswer : toRent ? w.door.toRent : toEnd ? w.door.toEnd : w.door.toChange, open: prove };
  switch (session?.state) {
    case 'signed_out':
    case 'code_needed': return signIn;
    case 'not_owner': return { text: w.door.notOwner, action: w.door.asOwner, open: prove };
    case 'no_account': return { text: w.door.needed, action: w.door.make, open: prove };
    case 'unavailable': return { text: w.door.away, action: w.door.again, open: prove };
    default: return locked ? signIn : undefined;
  }
}
