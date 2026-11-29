const activeWindowMs = 1_000;

type SampleResult = "changed" | "unchanged" | "failed";

/** One request or decode at a time, with a faster cadence during visible activity. */
export function startWorkspaceFrameSampler(
  sample: () => Promise<SampleResult>,
  signal: AbortSignal,
  { active: activeIntervalMs, idle: idleIntervalMs, recovery: recoveryIntervalMs } = { active: 100, idle: 350, recovery: 500 },
) {
  let timer: number | undefined;
  let reading = false;
  let lastStartedAt = -Infinity;
  let activeUntil = 0;

  const schedule = (interval: number) => {
    window.clearTimeout(timer);
    if (signal.aborted || reading || document.hidden) return;
    timer = window.setTimeout(read, Math.max(0, lastStartedAt + interval - performance.now()));
  };

  async function read() {
    if (signal.aborted || document.hidden) return;
    reading = true;
    lastStartedAt = performance.now();
    let result: SampleResult;
    try {
      result = await sample();
    } catch {
      result = "failed";
    } finally {
      reading = false;
    }
    const now = performance.now();
    if (result === "changed") activeUntil = now + activeWindowMs;
    const nextInterval = result === "failed" ? recoveryIntervalMs : now < activeUntil ? activeIntervalMs : idleIntervalMs;
    schedule(nextInterval);
  }

  const refresh = () => {
    activeUntil = performance.now() + activeWindowMs;
    schedule(activeIntervalMs);
  };
  const onVisibility = () => {
    if (document.hidden) window.clearTimeout(timer);
    else refresh();
  };
  document.addEventListener("visibilitychange", onVisibility, { signal });
  signal.addEventListener("abort", () => window.clearTimeout(timer), { once: true });
  if (!document.hidden) void read();
  return refresh;
}
