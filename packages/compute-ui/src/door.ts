import type { DescMethod } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import type { Transport } from '@connectrpc/connect';
import { RentalService } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { SignInReason } from './context.js';

/** What the server says about who is asking. It lists the states, and a new one is shown as signed out. */
export interface Session {
  state: 'proven' | 'signed_out' | 'not_owner' | 'code_needed' | 'unavailable' | 'no_account';
  /** Sent back with the code. */
  challenge: string;
  error: string;
  /** This visit proves the owner without a password, so a new one may be set. */
  newPassword: boolean;
  /** The account a new password was set for. */
  email: string;
  /** What to do about a forgotten password. */
  forgot: string;
}

export interface Credentials {
  email?: string;
  password?: string;
  code?: string;
  challenge?: string;
}

type Needed = (session: Session | undefined, reason: SignInReason) => void;

/** The owner's own sign-in, for what only the owner may do. */
export interface OwnerDoor {
  /** Who is asking now. A proof lasts minutes, so asking also renews it. Undefined when this server has no door. */
  session: () => Promise<Session | undefined>;
  signIn: (credentials: Credentials) => Promise<Session>;
  /** Makes the first account, which owns this installation. */
  createAccount: (credentials: Credentials) => Promise<Session>;
  setPassword: (password: string) => Promise<Session>;
  /** Hears when something needed a proof that wasn't there. */
  onNeeded: (listener: Needed) => () => void;
  /** Asked for on this app's own computer too, and not only from another one. */
  everywhere: boolean;
  /** Called by the clients. */
  needed: Needed;
}

const STATES: readonly string[] = ['proven', 'signed_out', 'not_owner', 'code_needed', 'unavailable', 'no_account'];
const text = (value: unknown): string => (typeof value === 'string' ? value : '');

export function toSession(answer: unknown): Session | undefined {
  if (typeof answer !== 'object' || answer === null || !('state' in answer) || typeof answer.state !== 'string') return undefined;
  const read = answer as Record<string, unknown>;
  return {
    state: STATES.includes(answer.state) ? answer.state as Session['state'] : 'signed_out',
    challenge: text(read.challenge), error: text(read.error), newPassword: read.new_password === true, email: text(read.email), forgot: text(read.forgot),
  };
}

const AWAY: Session = { state: 'unavailable', challenge: '', error: '', newPassword: false, email: '', forgot: '' };

/** The parts of a door that don't depend on where its answers come from. */
export function doorOver(ask: (method: 'GET' | 'POST', action: string, sent?: Record<string, string>) => Promise<Session | undefined>, { everywhere = false }: { everywhere?: boolean } = {}): OwnerDoor {
  const listeners = new Set<Needed>();
  const post = async (action: string, sent: Record<string, string>) => await ask('POST', action, sent) ?? AWAY;
  const filled = (credentials: Credentials) => Object.fromEntries(Object.entries(credentials).filter((entry): entry is [string, string] => typeof entry[1] === 'string' && entry[1] !== ''));
  return {
    everywhere,
    session: () => ask('POST', 'session', {}),
    signIn: credentials => post('sign-in', filled(credentials)),
    createAccount: credentials => post('account', filled(credentials)),
    setPassword: password => post('password', { password }),
    onNeeded: listener => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    needed: (session, reason) => { for (const listener of listeners) listener(session, reason); },
  };
}

/** The door at the app's own address. Say `everywhere` when the app asks for it on its own computer too. */
export function createDoor(base = '', options: { everywhere?: boolean } = {}): OwnerDoor {
  return doorOver(async (method, action, sent) => {
    let response: Response;
    try {
      response = await fetch(`${base.replace(/\/$/, '')}/api/v1/auth/${action}`, {
        method, credentials: 'same-origin', ...(sent ? { headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(sent) } : {}),
      });
    } catch {
      return AWAY;
    }
    if (response.status === 404) return undefined;
    try {
      return toSession(await response.json()) ?? AWAY;
    } catch {
      return AWAY;
    }
  }, options);
}

const LOOKS = /^(Get|List|Review|Find|Estimate|Check)/;
export const looksOnly = (method: DescMethod): boolean => LOOKS.test(method.name);

/**
 * A change that is turned away for want of proof renews the sign-in and sends
 * the very same request once more. When only a person can prove it, the door
 * opens and the request ends as turned away, for them to press again.
 */
export function throughDoor(transport: Transport, door: OwnerDoor): Transport {
  return {
    stream: transport.stream.bind(transport),
    unary: async (method, signal, timeoutMs, header, input, contextValues) => {
      const send = () => transport.unary(method, signal, timeoutMs, header, input, contextValues);
      try {
        return await send();
      } catch (error) {
        const code = error instanceof ConnectError ? error.code : undefined;
        if (looksOnly(method) || (code !== Code.Unauthenticated && code !== Code.PermissionDenied)) throw error;
        const session = await door.session();
        if (code === Code.Unauthenticated && session?.state === 'proven') return send();
        // Refused for another reason than who is asking.
        if (session === undefined || session.state === 'proven') throw error;
        door.needed(session, method.parent.typeName === RentalService.typeName ? 'spend' : 'change');
        // It waits for a sign-in, whatever the server called it.
        throw new ConnectError(error instanceof ConnectError ? error.rawMessage : '', Code.Unauthenticated);
      }
    },
  };
}
