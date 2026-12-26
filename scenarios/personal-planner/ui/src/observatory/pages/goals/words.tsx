import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { formatNumber } from "../../../i18n/format";
import { dur, monthDay } from "../../model/format";
import { hoursFigure, latenessOf, type Outlook, type Progress } from "../../model/goals";
import { Chip } from "../../ui/bits";

const copy = strings.observatory.goals;

/** "about a week late", "3 days late". */
export function useLateness() {
  const { t } = useTranslation();
  return (daysLate: number) => {
    const l = latenessOf(daysLate);
    if (l.unit === "week") return t(copy.late.week);
    if (l.unit === "weeks") return t(copy.late.weeks, { n: l.n });
    return t(l.n === 1 ? copy.late.day : copy.late.days, { n: l.n });
  };
}

/** "2 days early", "6 days late", "on the target". */
export function useDiff() {
  const { t } = useTranslation();
  return (daysEarly: number) => {
    const n = Math.abs(daysEarly);
    if (!daysEarly) return t(copy.diff.onTarget);
    if (daysEarly > 0) return t(n === 1 ? copy.diff.earlyOne : copy.diff.early, { n });
    return t(n === 1 ? copy.diff.lateOne : copy.diff.late, { n });
  };
}

/** The status chip on a goal card and detail header (v4 `statusChip`). */
export function StatusChip({ outlook }: { outlook: Outlook | null }) {
  const { t } = useTranslation();
  const lateness = useLateness();
  switch (outlook?.state) {
    case "on_track": return <Chip tone="ok">{t(copy.status.onTrack)}</Chip>;
    case "at_risk": return <Chip tone="warn">{t(copy.status.atRisk, { late: lateness(-outlook.daysEarly) })}</Chip>;
    case "no_target": return <Chip>{t(copy.status.noTarget)}</Chip>;
    default: return <Chip>{t(copy.status.unknown)}</Chip>;
  }
}

/** The big progress number and its small trailing words ("26" "of 64 h done"). */
export function useProgressWords() {
  const { t } = useTranslation();
  return (p: Progress): { value: string; rest: string } => {
    switch (p.kind) {
      case "hours": return { value: formatNumber(hoursFigure(p.doneMinutes)), rest: t(copy.progress.hours, { total: formatNumber(hoursFigure(p.totalMinutes)) }) };
      case "milestones": return { value: formatNumber(p.done), rest: t(copy.progress.milestones, { total: p.total }) };
      default: return { value: formatNumber(p.pct), rest: t(copy.progress.percent) };
    }
  };
}

/** "This week": time on the goal, against its pace when it has one ("5 h 20 of 6 h"). */
export function useWeekWords() {
  const { t } = useTranslation();
  return (o: Outlook | null, paceMinutes: number) => {
    const done = dur(o?.weekMinutes ?? 0);
    return paceMinutes > 0 ? t(copy.weekOf, { done, pace: dur(paceMinutes) }) : done;
  };
}

/** "~Feb 3", or a dash when the engine has no date. */
export const landsText = (o: Outlook | null) => (o?.likely ? `~${monthDay(o.likely)}` : "—");
