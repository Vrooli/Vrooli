import { useEffect, useState } from "react";
import { deleteActivity, listActivities } from "../../api/activity";
import { ensureWorkspace } from "../../api/workspace";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { publishCapture, useCaptureRevision } from "../../layout/capture";
import { NoochIcon } from "../../nooch/icons";

const copy = strings.layout.movement;

export function MovementHistory({ date }: { date: string }) {
  const { t } = useTranslation();
  const [history, setHistory] = useState<{ workspaceId: string; entries: Awaited<ReturnType<typeof listActivities>> }>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const revision = useCaptureRevision("activity");
  useEffect(() => {
    let active = true;
    void ensureWorkspace().then(async ({ id }) => {
      const entries = await listActivities(id, date);
      if (active) setHistory({ workspaceId: id, entries });
    }).catch(() => { if (active) setError(t(copy.loadError)); });
    return () => { active = false; };
  }, [date, revision, t]);

  async function remove(id: string) {
    if (!history || busy) return;
    setBusy(true);
    setError("");
    try {
      await deleteActivity(history.workspaceId, id);
      setHistory({ ...history, entries: history.entries.filter(entry => entry.id !== id) });
      publishCapture("activity");
    } catch {
      setError(t(copy.deleteError));
    } finally {
      setBusy(false);
    }
  }
  return <>
    {error && <p role="alert">{error}</p>}
    {!!history?.entries.length && <section className="movement-history">
      <h3>{t(copy.today)}</h3>
      {history.entries.map(entry => <div key={entry.id}>
        <NoochIcon name="bolt" />
        <strong>{entry.description}</strong>
        {entry.energyKcal && <small>{t(strings.layout.capture.kcal, { amount: entry.energyKcal })}</small>}
        <button className="ib sm" type="button" aria-label={t(copy.remove, { name: entry.description })} disabled={busy} onClick={() => void remove(entry.id)}>
          <NoochIcon name="x" size={16} />
        </button>
      </div>)}
    </section>}
  </>;
}
