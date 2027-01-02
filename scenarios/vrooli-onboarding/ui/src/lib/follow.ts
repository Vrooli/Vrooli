/** The least time between two questions, for a library that does not hold them. */
const BREATH_MS = 1_000;
const LONGEST_PAUSE_MS = 60_000;

export const pause = (ms: number, signal: AbortSignal): Promise<void> =>
  new Promise((done) => {
    if (signal.aborted) { done(); return; }
    const finish = () => {
      clearTimeout(timer);
      signal.removeEventListener("abort", finish);
      done();
    };
    const timer = setTimeout(finish, ms);
    signal.addEventListener("abort", finish, { once: true });
  });

interface News {
  revision: string;
  changed: boolean;
}

/**
 * Asks for news for as long as somebody looks. Each question waits at the library, so the next one follows at
 * once. Only when a question fails do the pauses grow, until one is answered again.
 */
export async function follow(revision: string, ask: (last: string) => Promise<News>, onNews: () => Promise<void>, signal: AbortSignal): Promise<void> {
  let last = revision;
  let failures = 0;
  while (!signal.aborted) {
    const asked = Date.now();
    try {
      const answer = await ask(last);
      if (answer.changed) await onNews();
      last = answer.revision;
      failures = 0;
      const rest = BREATH_MS - (Date.now() - asked);
      if (rest > 0) await pause(rest, signal);
    } catch {
      await pause(Math.min(BREATH_MS * 2 ** failures, LONGEST_PAUSE_MS), signal);
      failures += 1;
    }
  }
}
