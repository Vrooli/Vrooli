import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Square } from "lucide-react";
import { auditRecords, killSession, listSessions, type Session } from "../api/deviceControl";
import { surfacesKey } from "../api/surfaces";
import { useTranslation } from "../i18n";
import { formatDate } from "../i18n/format";
import { strings } from "../consts/strings";
import { selectors } from "../consts/selectors";
import { Failure, Loading } from "../components/Feedback";

function stamp(value: string) {
  const time = Date.parse(value);
  return Number.isFinite(time) ? formatDate(time, { dateStyle: "short", timeStyle: "short" }) : "—";
}

export default function ActivityLog({ id }: { id?: string }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const [confirm, setConfirm] = useState<Session>();
  const sessions = useQuery({ queryKey: ["sessions"], queryFn: listSessions, refetchInterval: 5000 });
  const history = useQuery({ queryKey: ["activity"], queryFn: auditRecords, staleTime: 3000 });
  const stop = useMutation({
    mutationFn: killSession,
    onSuccess: async () => {
      setConfirm(undefined);
      await Promise.all(
        [["sessions"], surfacesKey, ["surface"], ["activity"]].map((queryKey) =>
          query.invalidateQueries({ queryKey }),
        ),
      );
    },
  });
  const active = (sessions.data?.sessions ?? []).filter((entry) => !id || entry.device_id === id);
  const actions = (history.data?.records ?? [])
    .filter((entry) => !id || entry.device_id === id)
    .sort((a, b) => b.created_at.localeCompare(a.created_at));

  return (
    <div className="stack" data-testid={selectors.pages.deviceSessionHistory}>
      <section>
        <h3>{t(strings.detail.session)}</h3>
        {sessions.isLoading && <Loading />}
        <Failure error={sessions.error} retry={() => void sessions.refetch()} />
        {stop.isSuccess && <p role="status">{t(strings.detail.stopped)}</p>}
        <Failure error={stop.error} />
        {sessions.isSuccess && !active.length && <p className="muted item">{t(strings.detail.noSessions)}</p>}
        {active.map((entry) => (
          <div className="item stack tight" key={entry.id}>
            <div className="row">
              <div className="grow">
                <strong>{entry.actor}</strong>
                <p>{entry.device_id}</p>
                <small>{t(strings.detail.expires, { time: stamp(entry.expires_at) })}</small>
              </div>
              {confirm?.id !== entry.id && (
                <button
                  className="danger"
                  data-testid={selectors.pages.stopSession}
                  onClick={() => {
                    stop.reset();
                    setConfirm(entry);
                  }}
                  disabled={stop.isPending}
                >
                  <Square size={14} aria-hidden />
                  {t(strings.detail.stop)}
                </button>
              )}
            </div>
            {confirm?.id === entry.id && (
              <div className="stack tight">
                <p>{t(strings.detail.stopPrompt, { actor: entry.actor, device: entry.device_id })}</p>
                <div className="row">
                  <button
                    className="danger"
                    data-testid={selectors.pages.confirmStop}
                    onClick={() => stop.mutate(entry.id)}
                    disabled={stop.isPending}
                  >
                    {t(strings.detail.stop)}
                  </button>
                  <button className="ghost" onClick={() => setConfirm(undefined)} disabled={stop.isPending}>
                    {t(strings.common.cancel)}
                  </button>
                </div>
              </div>
            )}
          </div>
        ))}
      </section>
      <section data-testid={selectors.pages.audit}>
        <div className="row">
          <h3 className="grow">{t(strings.detail.audit)}</h3>
          <button className="ghost" onClick={() => void history.refetch()} disabled={history.isFetching}>
            {t(strings.common.refresh)}
          </button>
        </div>
        <Failure error={history.error} />
        {history.isLoading && <Loading />}
        {history.isSuccess && !actions.length && <p className="muted item">{t(strings.detail.noHistory)}</p>}
        {actions.map((entry) => (
          <div key={entry.id} className="item">
            <div className="row">
              <strong className="grow">{entry.verb}</strong>
              <span>{entry.outcome}</span>
            </div>
            <small>
              {[entry.actor, id ? undefined : entry.device_id, stamp(entry.created_at)]
                .filter(Boolean)
                .join(" · ")}
            </small>
          </div>
        ))}
      </section>
    </div>
  );
}
