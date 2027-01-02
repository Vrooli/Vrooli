import { Code, ConnectError } from '@connectrpc/connect';
import type { Transport } from '@connectrpc/connect';
import { looksOnly } from './door.js';

/** Long enough to be quiet, short enough that an update shows by itself. */
const ASK_AGAIN_MS = 5 * 60_000;

/** The app that should answer runs a version that doesn't have this yet. */
export const isUnserved = (error: unknown): boolean => error instanceof ConnectError && error.code === Code.Unimplemented;

/**
 * Remembers what an app doesn't have. Pages ask every few seconds, and an app
 * that is only older would be asked, and would refuse, all day. A change is
 * always sent, because a person pressed something.
 */
export function withoutUnserved(transport: Transport, clock: () => number = Date.now): Transport {
  const unserved = new Map<string, { error: unknown; until: number }>();
  return {
    stream: transport.stream.bind(transport),
    unary: async (method, signal, timeoutMs, header, input, contextValues) => {
      const name = `${method.parent.typeName}/${method.name}`;
      const known = unserved.get(name);
      if (known && looksOnly(method) && clock() < known.until) throw known.error;
      try {
        const answer = await transport.unary(method, signal, timeoutMs, header, input, contextValues);
        unserved.delete(name);
        return answer;
      } catch (error) {
        if (isUnserved(error)) unserved.set(name, { error, until: clock() + ASK_AGAIN_MS });
        throw error;
      }
    },
  };
}
