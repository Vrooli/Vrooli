import { ApiErrorException } from './api/ApiErrorException';
import { gate } from './signIn/gate';

export const REQUEST_DEADLINE_MS = 15_000;

export type BoundedRequestResult<T> =
  | { kind: 'value'; value: T }
  | { kind: 'timeout' }
  | { kind: 'aborted' };

export type SettledRequest<T> =
  | { status: 'fulfilled'; value: T }
  | { status: 'rejected'; reason: unknown }
  | { status: 'aborted' };

/** One cancellable request contract for every monitoring data source. */
export async function requestWithDeadline<T>(
  controller: AbortController,
  load: (signal: AbortSignal) => Promise<T>,
  deadlineMs = REQUEST_DEADLINE_MS,
): Promise<BoundedRequestResult<T>> {
  if (controller.signal.aborted) return { kind: 'aborted' };

  let deadlineReached = false;
  let timeoutId: ReturnType<typeof setTimeout> | undefined;
  let onAbort: () => void = () => {};
  const aborted = new Promise<BoundedRequestResult<T>>(resolve => {
    onAbort = () => { resolve({ kind: deadlineReached ? 'timeout' : 'aborted' }); };
    controller.signal.addEventListener('abort', onAbort, { once: true });
  });
  const timeout = new Promise<BoundedRequestResult<T>>(resolve => {
    const start = () => {
      timeoutId = setTimeout(() => {
        // The time a person takes to sign in isn't the server's.
        const signIn = gate.waitOf(controller.signal);
        if (signIn) {
          void signIn.then(() => { if (!controller.signal.aborted) start(); });
          return;
        }
        deadlineReached = true;
        controller.abort();
        resolve({ kind: 'timeout' });
      }, deadlineMs);
    };
    start();
  });

  try {
    return await Promise.race([
      load(controller.signal).then(value => ({ kind: 'value' as const, value })),
      aborted,
      timeout,
    ]);
  } finally {
    if (timeoutId !== undefined) clearTimeout(timeoutId);
    controller.signal.removeEventListener('abort', onAbort);
  }
}

/** Turns the shared deadline contract into a typed value-or-error request for UI state machines. */
export async function requestValueWithDeadline<T>(
  controller: AbortController,
  load: (signal: AbortSignal) => Promise<T>,
  deadlineMs = REQUEST_DEADLINE_MS,
): Promise<T> {
  const result = await requestWithDeadline(controller, load, deadlineMs);
  if (result.kind === 'value') return result.value;
  if (result.kind === 'timeout') throw requestTimeoutError(deadlineMs);
  const error = new Error('Request was cancelled.');
  error.name = 'AbortError';
  throw error;
}

/** Keeps independent dashboard reads bounded without letting one reject the group. */
export async function settleRequestWithDeadline<T>(
  controller: AbortController,
  load: (signal: AbortSignal) => Promise<T>,
  deadlineMs = REQUEST_DEADLINE_MS,
): Promise<SettledRequest<T>> {
  try {
    const result = await requestWithDeadline(controller, load, deadlineMs);
    if (result.kind === 'value') return { status: 'fulfilled', value: result.value };
    if (result.kind === 'timeout') return { status: 'rejected', reason: requestTimeoutError(deadlineMs) };
    return { status: 'aborted' };
  } catch (reason) {
    return controller.signal.aborted ? { status: 'aborted' } : { status: 'rejected', reason };
  }
}

export function requestTimeoutError(deadlineMs = REQUEST_DEADLINE_MS): ApiErrorException {
  return new ApiErrorException({
    error: 'Request timed out',
    detail: {
      code: 'network',
      message: `No response after ${deadlineMs / 1000} seconds.`,
      retryable: true,
      recovery: 'wait',
    },
    timestamp: new Date().toISOString(),
  });
}
