export type SaveStatus =
  { state: "idle" | "saving" | "saved" } | { state: "blocked"; error: Error };

// Both the available buttons and the writer must agree about replay safety.
// A proxy can return a gateway error after the server committed the change.
export function recoveryFor(error: Error) {
  const code = "code" in error ? error.code : "";
  const status = "status" in error ? error.status : 0;
  if (
    status === 412 ||
    code === "version_conflict" ||
    code === "revision_conflict"
  )
    return "conflict";
  if (
    [
      "save_unconfirmed",
      "invalid_response",
      "network",
      "timeout",
      "cancelled",
      "http_500",
      "http_502",
      "http_503",
      "http_504",
    ].some((value) => value === code)
  )
    return "unconfirmed";
  return "retry";
}

type Save = (onWrite: () => void) => Promise<void>;

/** Only one writer may use a revision at a time. Queued callers share a
 * failure. Retrying is a new decision, never an effect of clicking elsewhere. */
export function createSaveQueue(
  save: Save,
  publish: (status: SaveStatus) => void,
) {
  let timer: ReturnType<typeof setTimeout> | undefined;
  let tail: Promise<void> | undefined;
  let failure: Error | undefined;
  let started = false;
  let confirmed = false;

  function onWrite() {
    confirmed = false;
    if (!started) publish({ state: "saving" });
    started = true;
  }

  function retry(): Promise<void> {
    if (!failure) return tail ?? Promise.resolve();
    if (recoveryFor(failure) !== "retry") return Promise.reject(failure);
    failure = undefined;
    publish({ state: "idle" });
    return flush();
  }

  function flush(): Promise<void> {
    if (failure) return Promise.reject(failure);
    clearTimeout(timer);
    timer = undefined;
    const previous = tail ?? Promise.resolve();
    const attempt = previous.then(() => save(onWrite));
    tail = attempt;
    return attempt.then(
      () => {
        if (attempt !== tail) return;
        tail = undefined;
        if (timer) return;
        confirmed = started;
        if (confirmed) publish({ state: "saved" });
        else if (failure) publish({ state: "idle" });
        started = false;
        failure = undefined;
      },
      (cause: unknown) => {
        const error = cause instanceof Error ? cause : new Error(String(cause));
        if (attempt === tail) {
          clearTimeout(timer);
          timer = undefined;
          tail = undefined;
          started = false;
          failure = error;
          publish({ state: "blocked", error });
        }
        throw error;
      },
    );
  }

  function schedule() {
    if (failure && !tail) return;
    // A previous receipt cannot vouch for input during the debounce window.
    if (confirmed) {
      confirmed = false;
      publish({ state: "idle" });
    }
    clearTimeout(timer);
    timer = setTimeout(() => {
      void flush().catch(() => {
        /* already surfaced by the queue */
      });
    }, 180);
  }

  return {
    flush,
    retry,
    schedule,
    get dirty() {
      return !!(timer || tail || failure);
    },
  };
}
