import type { OwnerDoor } from '@vrooli/compute-ui';

/** Why a sign-in is asked for. */
export type Purpose = 'see' | 'change';

export interface SignInState {
  /** Something on this page waits for a sign-in. */
  waiting: boolean;
  /** Something waits, also what the app asks for by itself on every page. */
  anyWaiting: boolean;
  /** The last time the panel was asked for. A new id is a new ask. */
  offer: { id: number; purpose: Purpose } | undefined;
}

export interface Call {
  /** Sends the call. It may be sent again: a refusal comes before anything is done. */
  send: () => Promise<Response>;
  changes: boolean;
  /** Asked for by the app itself. It waits too, but opens nothing. */
  background?: boolean | undefined;
  signal?: AbortSignal | null | undefined;
}

const MARK = 'X-Vrooli-Sign-In';

type Proof = 'proven' | 'needed' | 'no-door';

/**
 * One sign-in for every call this app makes. From another device the server
 * refuses what only the owner may see or change, and marks that refusal, because
 * a 401 can also mean something that signing in here doesn't lift.
 *
 * A read then waits, and goes on by itself after the sign-in. A change ends
 * there, for the person to press again. The page opens the panel by itself once,
 * not for each call. After that it only says that it needs a sign-in.
 */
export function createGate(loadDoor: () => Promise<OwnerDoor>) {
  const held = new Set<{ background: boolean; go: () => void }>();
  const waits = new WeakMap<AbortSignal, Promise<void>>();
  const listeners = new Set<() => void>();
  let state: SignInState = { waiting: false, anyWaiting: false, offer: undefined };
  let offered = false;
  let renewing: Promise<Proof> | undefined;

  const publish = (offer = state.offer) => {
    const waiting = [...held].some(one => !one.background);
    const anyWaiting = held.size > 0;
    if (waiting === state.waiting && anyWaiting === state.anyWaiting && offer === state.offer) return;
    state = { waiting, anyWaiting, offer };
    for (const listener of listeners) listener();
  };

  /** Opens the panel, because the person asked for something that needs it. */
  const offer = (purpose: Purpose) => {
    offered = true;
    publish({ id: (state.offer?.id ?? 0) + 1, purpose });
  };
  /** Opens the panel unless it already opened by itself. */
  const offerOnce = () => { if (!offered) offer('see'); };

  const signedIn = () => {
    offered = false;
    for (const one of [...held]) one.go();
  };

  /** A sign-in that only ran out is renewed without asking the person. */
  const renew = (): Promise<Proof> => {
    renewing ??= loadDoor()
      .then(door => door.session())
      .then((session): Proof => (session === undefined ? 'no-door' : session.state === 'proven' ? 'proven' : 'needed'))
      .catch((): Proof => 'no-door')
      .finally(() => { renewing = undefined; });
    return renewing;
  };

  const hold = (signal: AbortSignal | null | undefined, background: boolean): Promise<void> => {
    const wait = new Promise<void>((resolve, reject) => {
      const end = () => {
        held.delete(one);
        signal?.removeEventListener('abort', leave);
        publish();
      };
      const one = { background, go: () => { end(); resolve(); } };
      const leave = () => { end(); reject(new DOMException('The page was left.', 'AbortError')); };
      held.add(one);
      signal?.addEventListener('abort', leave);
      if (signal?.aborted) leave();
      else publish();
    });
    if (signal) {
      const over = wait.catch(() => undefined).finally(() => { waits.delete(signal); });
      waits.set(signal, over);
    }
    return wait;
  };

  return {
    state: () => state,
    subscribe: (listener: () => void) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    offer,
    offerOnce,
    signedIn,

    /** The answer, or nothing when a change needs a sign-in first. */
    pass: async ({ send, changes, background = false, signal }: Call): Promise<Response | undefined> => {
      const answer = await send();
      if (answer.status !== 401 || !answer.headers.has(MARK)) return answer;
      // Something already waits, so the person is known to be signed out.
      const proof = held.size > 0 && !changes ? 'needed' : await renew();
      if (proof === 'no-door') return answer;
      if (proof === 'proven') {
        signedIn();
        return send();
      }
      if (changes) {
        offer('change');
        return undefined;
      }
      await hold(signal, background);
      return send();
    },

    /** Ends when a call with this signal no longer waits for a sign-in. Nothing when it doesn't wait. */
    waitOf: (signal: AbortSignal): Promise<void> | undefined => waits.get(signal),

    /** The person may have signed in in another tab. */
    lookAgain: async () => {
      if (held.size > 0 && await renew() === 'proven') signedIn();
    },
  };
}

/** The owner's sign-in comes with the shared panels, which load when something first needs them. */
export const gate = createGate(async () => (await import('../../features/plan/client')).currentClients().door);

/** Tells the gate about every sign-in that works, from whichever panel it was. */
export function announced(door: OwnerDoor): OwnerDoor {
  const tell = <T extends unknown[]>(ask: (...given: T) => ReturnType<OwnerDoor['signIn']>) => async (...given: T) => {
    const session = await ask(...given);
    if (session.state === 'proven') gate.signedIn();
    return session;
  };
  return { ...door, signIn: tell(door.signIn), createAccount: tell(door.createAccount) };
}
