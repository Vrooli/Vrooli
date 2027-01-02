import { Code, ConnectError } from "@connectrpc/connect";

/**
 * Optional bridge to the local experience agent. The agent is present only in
 * an opted-in local session, so every call is a no-op elsewhere.
 *
 * Use this only for state the DOM cannot express (a restore expectation, a
 * persisted preference). Never pass input values or user-authored text.
 */
type ExperienceSignal = (name: string, detail?: Record<string, string | number | boolean | null>) => void;

const experienceId = /^[A-Za-z0-9_-]{8,80}$/;
const selectionUuid = /^[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}$/i;
const jobStatuses = new Set(["queued", "awaiting_provider", "running", "partial", "succeeded", "failed", "cancelled", "interrupted", "stale"]);

export function experienceSignal(name: string, detail?: Record<string, string | number | boolean | null>): void {
  try {
    const controller = (window as unknown as { __vrooliExperience?: { signal?: ExperienceSignal } }).__vrooliExperience;
    controller?.signal?.(name, detail);
  } catch {
    // Telemetry must never affect the UI.
  }
}

export function queueAdmissionFailure(error: unknown): "outcome_unknown" | "overlap" | undefined {
  if (!(error instanceof ConnectError)) return undefined;
  switch (error.code) {
    case Code.Unavailable:
    case Code.DeadlineExceeded:
    case Code.Unknown:
      return "outcome_unknown";
    case Code.AlreadyExists:
      return "overlap";
    default:
      return undefined;
  }
}

/** Measure the queue RPC through its durable acknowledgement. The selection
 * links local evidence to the queue receipt, while each retry has its own span.
 */
export async function observeQueueAdmission<T>(
  selectionId: string,
  submit: (options?: { onHeader: (headers: Headers) => void }) => Promise<T>,
  operatorActionAt?: number,
  step?: "receipt_lookup",
): Promise<T> {
  if (!selectionUuid.test(selectionId) || !globalThis.crypto?.randomUUID) return submit();
  const detail = {
    operation: "queue-admission", taskId: globalThis.crypto.randomUUID(), selectionId,
    ...(step ? { step } : {}),
  };
  const elapsed = operatorActionAt === undefined ? NaN : Math.round(performance.now() - operatorActionAt);
  experienceSignal("task.start", {
    ...detail, ...(elapsed >= 0 && elapsed <= 300_000 ? { actionToRequestMs: elapsed } : {}),
  });
  let backendDurationMs: number | undefined;
  try {
    const result = await submit({ onHeader: (headers) => {
      const timings = headers.get("server-timing")?.split(",") ?? [];
      for (const timing of timings) {
        const match = /^rigel-queue;dur=(\d{1,8})$/.exec(timing.trim());
        if (match) backendDurationMs = Number(match[1]);
      }
    } });
    experienceSignal("task.finish", {
      ...detail, status: "succeeded", ...(!step && backendDurationMs !== undefined ? { backendDurationMs } : {}),
    });
    return result;
  } catch (error) {
    const failure = queueAdmissionFailure(error);
    experienceSignal("task.finish", { ...detail, status: "failed", ...(failure ? { failure } : {}) });
    throw error;
  }
}

/** Emit a bounded lifecycle marker for a durable job; never pass user text. */
export function experienceJobSignal(
  phase: "start" | "finish",
  taskId: string,
  jobId?: string,
  status?: string,
  backendDurationMs?: number,
): void {
  if (!experienceId.test(taskId) || (jobId && !experienceId.test(jobId))) return;
  if (phase === "finish" && !jobId) return;
  if (phase === "finish" && (!status || !jobStatuses.has(status))) return;
  experienceSignal(`task.${phase}`, {
    operation: "staged-message",
    taskId,
    ...(jobId ? { jobId } : {}),
    ...(status ? { status } : {}),
    ...(typeof backendDurationMs === "number" && Number.isFinite(backendDurationMs) && backendDurationMs >= 0
      ? { backendDurationMs: Math.round(backendDurationMs) }
      : {}),
  });
}
