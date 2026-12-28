import { Code, ConnectError } from '@connectrpc/connect';

/**
 * Nothing is bought twice. A press takes one key for what it is about, writes
 * it down before anything is sent, and keeps it until the answer is known,
 * through lost connections and reloads. Sending again with the same key gets
 * the first result, so trying again is always safe.
 */
const STORE = 'compute.presses';

export interface Press {
  subject: string;
  key: string;
  at: number;
}

/** The key could not be written down, so nothing may be sent. */
export class CannotRemember extends Error {}

function read(): Press[] {
  const raw = sessionStorage.getItem(STORE);
  if (!raw) return [];
  let parsed: unknown;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return [];
  }
  if (!Array.isArray(parsed)) return [];
  return parsed.filter((item: unknown): item is Press =>
    typeof item === 'object' && item !== null
    && 'subject' in item && typeof item.subject === 'string'
    && 'key' in item && typeof item.key === 'string'
    && 'at' in item && typeof item.at === 'number');
}

function write(presses: Press[]): void {
  if (presses.length) sessionStorage.setItem(STORE, JSON.stringify(presses));
  else sessionStorage.removeItem(STORE);
}

/** A new key. crypto.randomUUID is missing on plain http, which is how other devices at home open the app. */
export function newKey(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = ((bytes[6] ?? 0) & 0x0f) | 0x40;
  bytes[8] = ((bytes[8] ?? 0) & 0x3f) | 0x80;
  const hex = Array.from(bytes, byte => byte.toString(16).padStart(2, '0')).join('');
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-');
}

export function openPresses(): Press[] {
  try {
    return read();
  } catch {
    return [];
  }
}

/** The key for this subject. An unanswered earlier press keeps its own. */
export function hold(subject: string): { key: string; earlier: boolean } {
  try {
    const presses = read();
    const open = presses.find(press => press.subject === subject);
    if (open) return { key: open.key, earlier: true };
    const press: Press = { subject, key: newKey(), at: Date.now() };
    write([...presses, press]);
    // Some private windows accept a write and drop it.
    if (!read().some(saved => saved.key === press.key)) throw new CannotRemember();
    return { key: press.key, earlier: false };
  } catch (error) {
    throw error instanceof CannotRemember ? error : new CannotRemember();
  }
}

export function release(key: string): void {
  try {
    write(read().filter(press => press.key !== key));
  } catch {
    // Storage went away. The server still returns the first result for this key.
  }
}

/** The server looked at the request and turned it down, so nothing happened. */
export const wasRefused = (error: unknown): boolean =>
  error instanceof ConnectError
  && [Code.InvalidArgument, Code.FailedPrecondition, Code.Aborted, Code.NotFound, Code.OutOfRange].includes(error.code);

/** Turned away before the request was looked at. It says nothing about an earlier press. */
export const wasTurnedAway = (error: unknown): boolean =>
  error instanceof ConnectError
  && [Code.Unauthenticated, Code.PermissionDenied, Code.ResourceExhausted, Code.Unimplemented].includes(error.code);

/** Sends once per press. `call` must pass the key on. */
export async function sendOnce<T>(subject: string, call: (key: string, earlier: boolean) => Promise<T>): Promise<T> {
  const { key, earlier } = hold(subject);
  try {
    const result = await call(key, earlier);
    release(key);
    return result;
  } catch (error) {
    if (wasRefused(error) || (wasTurnedAway(error) && !earlier)) release(key);
    throw error;
  }
}
