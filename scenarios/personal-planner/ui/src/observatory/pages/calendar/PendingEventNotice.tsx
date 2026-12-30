import { strings } from "../../../consts/strings";
import { useTranslation } from "../../../i18n";
import { useManualCalendarEvents, type CalendarEventFailure } from "../../data/calendarEvents";
import { useOverlays } from "../../state/overlays";
import { useToast } from "../../state/toast";
import { Icon } from "../../ui/Icon";

const copy = strings.observatory.calendar.eventEditor;

/** Keeps reviewed offline creates visible on Calendar until an exact-key check resolves them. */
export function PendingEventNotice() {
  const { t } = useTranslation();
  const toast = useToast();
  const { openDrawer } = useOverlays();
  const { pending, states, syncing, checkAll } = useManualCalendarEvents(true);
  if (!pending.length) return null;
  const failure = pending.map((entry) => states[entry.key])
    .find((state): state is CalendarEventFailure => !!state && state !== "checking" && state !== "done");
  const checking = syncing || pending.some((entry) => states[entry.key] === "checking");
  const check = async () => {
    const results = await checkAll();
    for (const result of results) {
      if (result.status === "created") toast(t(copy.pending.created, { title: result.event.title }));
    }
  };
  return (
    <div className="row" style={{ gap: 6, flexWrap: "wrap", fontSize: 12.5 }} role="status" aria-live="polite">
      <button type="button" className="chip warn chipbtn" onClick={() => openDrawer({ kind: "eventEditor" })}>
        {t(copy.pending.count, { count: pending.length })}
      </button>
      {failure ? <span role="alert">{t(copy.pending.failed[failure])}</span> : null}
      <button type="button" className="btn sm" disabled={checking} onClick={() => void check()}>
        <Icon name="repeat" size={13} />{t(copy.pending.checkNow)}
      </button>
    </div>
  );
}
