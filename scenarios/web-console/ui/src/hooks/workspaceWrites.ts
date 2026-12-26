// A sidebar move and a settings edit can come from different hook instances.
// Serialize writes to the same resource and let refresh wait for pending edits.
const pending = new Map<string, Promise<unknown>>();

export function enqueueWorkspaceWrite<T>(key: string, write: () => Promise<T>): Promise<T> {
  const previous = pending.get(key);
  const next = previous ? previous.catch(() => undefined).then(write) : write();
  pending.set(key, next);
  const clear = () => {
    if (pending.get(key) === next) pending.delete(key);
  };
  void next.then(clear, clear);
  return next;
}

export async function waitForWorkspaceWrites() {
  await Promise.allSettled(pending.values());
}
