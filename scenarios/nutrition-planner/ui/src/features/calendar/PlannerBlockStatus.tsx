import type { PlannerBlock, PlannerConnection } from "../../api/timing";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { placedTime, reminderTime, useWindowExplanation } from "./plannerBlocks";

const copy = strings.mealCalendar.planner;

/** The honest state of one prep or cook block and who reminds about it. */
export function PlannerBlockStatus({ block }: { block?: PlannerBlock }) {
  const { t } = useTranslation();
  const explain = useWindowExplanation();
  if (!block) return null;
  const placed = placedTime(block);
  const remindAt = reminderTime(block);
  const appReminds = block.reminderOwner === "nutrition" && remindAt;
  let status: string;
  switch (block.state) {
    case "placed":
      status = t(copy.placed, { time: placed });
      break;
    case "waiting_for_owner":
      status = t(copy.waiting);
      break;
    case "unplaceable":
      status = t(copy.unplaceable);
      break;
    case "declined":
      status = t(copy.declined);
      break;
    case "done":
      status = t(copy.done);
      break;
    case "refused":
      status = t(copy.refused);
      break;
    case "planner_unreachable":
      status = placed ? t(copy.unreachableWasPlaced, { time: placed }) : t(copy.unreachable);
      break;
    default:
      status = t(copy.requested);
  }
  const reminder = block.reminderOwner === "planner" ? t(copy.plannerReminds)
    : appReminds ? t(copy.appReminds, { time: remindAt })
      : block.state === "declined" || block.state === "done" ? "" : t(copy.remindersOff);
  return <p className="week-prep-planner" data-testid={selectors.mealTiming.blockStatus} data-state={block.state}>
    <strong>{status}</strong>{reminder && <> · {reminder}</>}
    {block.state !== "placed" && block.preferred && <><br /><small>{explain(block.preferred)}</small></>}
  </p>;
}

/** One line about the planner connection with a retry when it is down. */
export function PlannerConnectionNote({ planner, onRetry, retrying }: { planner?: PlannerConnection; onRetry: () => void; retrying: boolean }) {
  const { t } = useTranslation();
  if (!planner || planner.state === "connected") return null;
  return <p className="week-prep-calendar-note" role="status" data-testid={selectors.mealTiming.connection}>
    {t(planner.state === "never_synced" ? copy.neverSynced : copy.connectionDown)}{" "}
    <button type="button" className="week-quiet-button" onClick={onRetry} disabled={retrying} data-testid={selectors.mealTiming.retry}>
      {t(retrying ? copy.checking : copy.retry)}
    </button>
  </p>;
}
