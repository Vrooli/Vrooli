import { equals } from '@bufbuild/protobuf';
import type { MessageInitShape } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { useQueryClient } from '@tanstack/react-query';
import type { ListOperationsResponse, Operation, Review } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { ChangeSchema, Gate, OperationState } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import type { Money } from '@vrooli/proto-types/compute-manager/v1/shared/money_pb';
import { useCallback, useEffect, useRef, useState } from 'react';
import { useCompute } from './context.js';
import { toDate } from './format.js';
import { agreedMost } from './price.js';
import { CannotRemember, openPresses, release, sendOnce, wasRefused, wasTurnedAway } from './press.js';
import { canAgree, isLocked, isMissing, isUnsigned, keys, refresh, useReview } from './queries.js';
import { operationWhy, refusalWhy, reviewWhy } from './why.js';
import type { Words } from './words/index.js';

/** A failure, in words a person can use. */
export function explain(error: unknown, w: Words): string {
  if (error instanceof CannotRemember) return w.change.noStorage;
  if (!(error instanceof ConnectError)) return w.common.failed;
  const why = refusalWhy(error, w);
  if (why) return why;
  switch (error.code) {
    case Code.Unauthenticated: return w.common.signIn;
    case Code.Unimplemented: return w.common.unserved;
    case Code.Aborted: return w.change.priceMoved;
    case Code.InvalidArgument:
    case Code.FailedPrecondition:
    case Code.NotFound:
    case Code.OutOfRange:
    // Known who it is, and still not allowed. The server says why.
    case Code.PermissionDenied:
    case Code.ResourceExhausted: return error.rawMessage ? error.rawMessage.charAt(0).toUpperCase() + error.rawMessage.slice(1) : w.change.refused;
    default: return w.common.unreachable;
  }
}

/** A press on a task that got no yes. System Monitor says why it can't act now, such as a computer that has only just stopped answering. */
export function explainTask(error: unknown, w: Words): string {
  if (!(error instanceof ConnectError) || error.code !== Code.Unavailable) return explain(error, w);
  // A bare status is what stood in front of System Monitor, not what it said.
  const said = /^HTTP \d/.test(error.rawMessage) ? '' : error.rawMessage;
  return said ? said.charAt(0).toUpperCase() + said.slice(1) : w.common.monitorSilent;
}

/** What went wrong with the last press. A sign-in since then settles it. */
export function useProblem(): [string, (text: string) => void] {
  const proven = useCompute().session?.state === 'proven';
  const [problem, setProblem] = useState('');
  useEffect(() => { if (proven) setProblem(''); }, [proven]);
  return [problem, setProblem];
}

/** The review no longer holds, and nothing was done. Someone who agreed to it sees the new one before pressing again. */
export const wasMoved = (error: unknown): boolean => error instanceof ConnectError && error.code === Code.Aborted;

/** What a press is about. While one is unanswered, the same subject can't be sent afresh. */
function subjectOf(review: Review): string {
  const action = review.change?.action.case ?? 'change';
  return `${action}:${review.change?.computerId ?? ''}`;
}

export type Sending =
  | { state: 'idle' }
  | { state: 'sending' }
  /** Sent, and no answer came back. */
  | { state: 'unsure'; checking: boolean }
  | { state: 'refused'; message: string };

/** Whether this operation is the change the person just agreed to, and not one they asked for before. */
const isFor = (operation: Operation, review: Review): boolean =>
  !operation.change || !review.change || equals(ChangeSchema, operation.change, review.change);

const CHECKS_MS = [1500, 3000, 6000];
const wait = (ms: number) => new Promise(resolve => setTimeout(resolve, ms));

/** Puts a new operation in the open list at once, so its end is noticed even if it comes quickly. */
export function useFollow(): (operation: Operation) => void {
  const client = useQueryClient();
  return useCallback(operation => {
    if ([OperationState.WORKING, OperationState.HELD, OperationState.RETRYING].includes(operation.state)) {
      client.setQueryData<ListOperationsResponse>(keys.operations, old =>
        old && { ...old, operations: [operation, ...old.operations.filter(o => o.id !== operation.id)] });
    }
    void refresh(client);
  }, [client]);
}

/** How long an agreed button stays as it was, while the next page loads. */
const LINGER_MS = 2000;

const priceOf = (review: Review): Money | undefined => agreedMost(review) ?? review.monthly ?? review.about;

export interface Agreement {
  /** What the person sees and agrees to. It stays the same until they look again. */
  review: Review | undefined;
  /** The person has to sign in before there is something to agree to. */
  locked: boolean;
  /** Why there is nothing to agree to. */
  error: Error | null;
  /** Why the server would refuse this one, whoever asks. */
  cannot: string;
  sending: Sending;
  busy: boolean;
  /** Applies the review once, and finds out what happened when the answer is lost. */
  agree: () => Promise<Operation | undefined>;
  /** For a review that travels with a task: it was turned down, so it can't be used again. */
  turnedDown: (error: unknown) => void;
  /** Set when this review is used up. Only the person asks for the next one, and then presses again. */
  again: (() => void) | undefined;
  looking: boolean;
  /** After looking again: what became of the price. */
  looked: string;
  /** Forgets what was said about the last press. */
  reset: () => void;
}

/** One change, its price, and one press for each review. */
export function useAgreement(change: MessageInitShape<typeof ChangeSchema> | undefined): Agreement {
  const { clients, f, w, clock } = useCompute();
  const client = useQueryClient();
  const follow = useFollow();
  const query = useReview(change);
  const review = query.data;
  const [sending, setSending] = useState<Sending>({ state: 'idle' });
  const [spent, setSpent] = useState(false);
  const [old, setOld] = useState<Review>();
  const [before, setBefore] = useState<Review>();
  const [looking, setLooking] = useState(false);
  const [moved, setMoved] = useState(false);
  const busy = useRef(false);
  const lingering = useRef<ReturnType<typeof setTimeout>>(undefined);
  const mounted = useRef(true);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
      clearTimeout(lingering.current);
    };
  }, []);

  // A price is only good for some minutes. One nobody can agree to yet is asked for again by itself.
  useEffect(() => {
    if (!review?.expiresAt || !canAgree(review)) return undefined;
    const timer = setTimeout(() => { setOld(review); }, Math.max(0, toDate(review.expiresAt).getTime() - clock().getTime()));
    return () => { clearTimeout(timer); };
  }, [review, clock]);

  const find = useCallback(async (key: string): Promise<Operation | undefined> => {
    try {
      const { operation } = await clients.rental.getOperation({ ref: { case: 'idempotencyKey', value: key } });
      return operation;
    } catch (error) {
      if (isMissing(error)) return undefined;
      throw error;
    }
  }, [clients]);

  const proven = useCompute().session?.state === 'proven';
  useEffect(() => {
    // Turned away for want of a sign-in, which has happened now. A used one stays used.
    if (proven && !spent) setSending(now => (now.state === 'refused' ? { state: 'idle' } : now));
  }, [proven, spent]);

  const look = async (movedNow = false): Promise<boolean> => {
    setLooking(true);
    // The prices around it moved for the same reason.
    void refresh(client);
    const { data, isError } = await query.refetch();
    if (!mounted.current) return false;
    setLooking(false);
    if (isError || !data) return false;
    setMoved(movedNow);
    setBefore(review);
    setOld(undefined);
    setSpent(false);
    setSending({ state: 'idle' });
    return true;
  };

  const turnedDown = (error: unknown) => {
    if (!review || !wasRefused(error)) return;
    setSpent(true);
    if (wasMoved(error)) void look(true);
  };

  const agree = async (): Promise<Operation | undefined> => {
    if (busy.current || spent || !review?.digest) return undefined;
    busy.current = true;
    const show = (next: Sending) => { if (mounted.current) setSending(next); };
    const refuse = (message: string) => {
      show({ state: 'refused', message });
      if (mounted.current) setSpent(true);
      busy.current = false;
      return undefined;
    };
    const done = (operation: Operation): Operation | undefined => {
      follow(operation);
      if (operation.state === OperationState.REFUSED) return refuse(operationWhy(operation, w) || w.change.refused);
      if (!isFor(operation, review)) return refuse(w.change.earlier);
      // A second press while the next page loads would be a second rental.
      if (mounted.current) lingering.current = setTimeout(() => {
        lingering.current = undefined;
        busy.current = false;
        setSending({ state: 'idle' });
        setSpent(true);
      }, LINGER_MS);
      return operation;
    };
    let used = '';
    setBefore(undefined);
    show({ state: 'sending' });
    try {
      const operation = await sendOnce(subjectOf(review), async (key, earlier) => {
        used = key;
        // An earlier press may have gone through after all. Then that is the answer.
        const first = earlier ? await find(key) : undefined;
        if (first) return first;
        const { operation: made } = await clients.rental.applyChange({ digest: review.digest, idempotencyKey: key });
        if (!made) throw new ConnectError('No operation came back', Code.Unknown);
        return made;
      });
      return done(operation);
    } catch (error) {
      if (wasMoved(error)) {
        const shown = await look(true);
        if (!shown) return refuse(explain(error, w));
        busy.current = false;
        return undefined;
      }
      if (wasRefused(error)) return refuse(explain(error, w));
      if (error instanceof CannotRemember || wasTurnedAway(error)) {
        show({ state: 'refused', message: explain(error, w) });
        busy.current = false;
        return undefined;
      }
      show({ state: 'unsure', checking: true });
      for (const ms of CHECKS_MS) {
        await wait(ms);
        try {
          const found = await find(used);
          if (found) {
            release(used);
            return done(found);
          }
        } catch {
          // Still out of reach. Ask again.
        }
      }
      show({ state: 'unsure', checking: false });
      busy.current = false;
      return undefined;
    }
  };

  const was = before && priceOf(before);
  const is = before && review && priceOf(review);
  // Another choice since then has its own price, and nothing to compare it with.
  const same = before?.change && review?.change ? equals(ChangeSchema, before.change, review.change) : false;
  const expired = old !== undefined && old === review;
  const cannot = review?.gate === Gate.CANNOT ? reviewWhy(review, w) || w.change.refused : '';
  const price = !same ? '' : was && is && was.micros !== is.micros ? w.change.was(f.money(was), f.money(is)) : w.change.same;
  return {
    review,
    // Asked for again after the sign-in, and until that answer is here there is nothing to press.
    locked: !query.isFetching && (review ? isUnsigned(review) : isLocked(query.error)),
    error: query.isError && !review && !isLocked(query.error) ? query.error : null,
    cannot, sending, busy: sending.state === 'sending', agree, turnedDown,
    again: change && (spent || expired || cannot) && sending.state !== 'sending' ? () => { void look(); } : undefined,
    looking,
    looked: expired && !spent ? w.change.old : spent ? '' : [moved && before && w.change.moved, price].filter(Boolean).join(' '),
    reset: () => {
      if (busy.current && lingering.current === undefined) return;
      clearTimeout(lingering.current);
      lingering.current = undefined;
      busy.current = false;
      setSpent(false);
      setSending({ state: 'idle' });
      setBefore(undefined);
    },
  };
}

/** A review lasts minutes. After this, an unanswered request can no longer be acted on. */
const FORGET_MS = 30 * 60_000;

/** After a reload, looks up every press that never got its answer. */
export function useRecoverPresses(): void {
  const { clients, say, w } = useCompute();
  const follow = useFollow();
  const ran = useRef(false);
  useEffect(() => {
    if (ran.current) return;
    ran.current = true;
    for (const press of openPresses()) {
      if (press.subject.startsWith('plan:')) continue;
      clients.rental.getOperation({ ref: { case: 'idempotencyKey', value: press.key } }).then(({ operation }) => {
        if (!operation) return;
        release(press.key);
        follow(operation);
        if (operation.state !== OperationState.REFUSED) say(w.change.went);
      }).catch((error: unknown) => {
        if (isMissing(error) && Date.now() - press.at > FORGET_MS) release(press.key);
      });
    }
  }, [clients, follow, say, w]);
}
