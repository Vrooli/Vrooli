import { useEffect, useReducer } from "react";
import { InstanceState, type Instance } from "@vrooli/proto-types/compute-manager/v1/instance/instance_pb";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { formatDate } from "../i18n/format";

const warningWindow = 30 * 60_000;
type TimedInstance = Pick<Instance, "state" | "expiresAt">;

export function deadline(machine?: TimedInstance) {
  // Absent Go timestamps may arrive as year 1.
  if (!machine?.expiresAt || machine.state === InstanceState.DESTROYED || machine.expiresAt.seconds <= 0n) return null;
  return Number(machine.expiresAt.seconds) * 1000;
}

// One timer per view, including when several rows cross a boundary together.
export function useDeadlineClock(rows: TimedInstance[]) {
  const now = Date.now();
  let next = Infinity;
  for (const row of rows) {
    const due = deadline(row);
    if (due && due > now) next = Math.min(next, due - now > warningWindow ? due - warningWindow : due);
  }
  return useBoundaryClock(next, now);
}

export function useBoundaryClock(boundary: number, now = Date.now()) {
  const [tick, refresh] = useReducer((n: number) => n + 1, 0);
  const next = boundary > now ? boundary : Infinity;
  useEffect(() => {
    if (!Number.isFinite(next)) return;
    const timer = window.setTimeout(refresh, Math.max(0, Math.min(2147483647, next - Date.now())));
    const resume = () => { if (!document.hidden) refresh(); };
    document.addEventListener("visibilitychange", resume);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener("visibilitychange", resume);
    };
  }, [next, tick]);
  return now;
}

export function InstanceDeadline({ due, now, detail = false, showAdvice = false }: { due: number; now: number; detail?: boolean; showAdvice?: boolean }) {
  const { t } = useTranslation();
  const copy = strings.pages.dashboard;
  const passed = due <= now;
  return <>
    <time dateTime={new Date(due).toISOString()}>{formatDate(due, { dateStyle: "medium", timeStyle: detail ? "long" : "short" })}</time>
    {due - now <= warningWindow && <span className="block text-sm font-semibold" role={detail ? "status" : undefined}>
      {t(passed ? copy.deadlinePassed : copy.deadlineSoon)}
      {showAdvice && <span className="block font-normal">{t(passed ? copy.verifyRelease : copy.saveWork)}</span>}
    </span>}
  </>;
}
