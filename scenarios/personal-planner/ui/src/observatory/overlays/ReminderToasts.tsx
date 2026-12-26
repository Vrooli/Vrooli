import { useEffect } from "react";
import { useNavigate } from "react-router-dom";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { seenStore, useDueReminders } from "../data/dueReminders";
import { unseenReminders } from "../model/reminders";
import { useToast } from "../state/toast";

const copy = strings.observatory.reminderToast;
/** Long enough to read a title and a line. */
const REMINDER_MS = 12_000;

/**
 * Shows each reminder that comes due while Planner is open, once per device,
 * as a toast that opens its page. Mounted once, in the shell.
 */
export function ReminderToasts() {
  const { t } = useTranslation();
  const toast = useToast();
  const navigate = useNavigate();
  const { data: due } = useDueReminders();

  useEffect(() => {
    if (!due?.length) return;
    const { fresh, seen } = unseenReminders(due, seenStore.read(), Date.now());
    seenStore.write(seen);
    const [first] = fresh;
    if (!first) return;
    toast(
      <span>
        <b style={{ fontWeight: 600 }}>{first.title}</b>
        {" · "}{first.body}
        {fresh.length > 1 ? <> {t(copy.more, { count: fresh.length - 1 })}</> : null}
        {" "}<button type="button" className="link" onClick={() => void navigate(first.openPath)}>{t(copy.open)}</button>
      </span>,
      { ms: REMINDER_MS },
    );
  }, [due, toast, navigate, t]);
  return null;
}
