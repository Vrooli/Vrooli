import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useEffect, useRef } from "react";
import { setupDesktop, surfacesKey } from "../api/surfaces";
import { Failure } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function DesktopSetup({ open }: { open: (id: string) => void }) {
  const { t } = useTranslation();
  const copy = strings.connect.desktopSetup;
  const query = useQueryClient();
  const active = useRef<AbortController | null>(null);
  useEffect(() => () => active.current?.abort(), []);

  const check = useMutation({
    mutationFn: (confirm: boolean) => {
      active.current?.abort();
      active.current = new AbortController();
      return setupDesktop(confirm, active.current.signal);
    },
    retry: false,
    onSuccess(result) {
      if (result.state === "ready") void query.invalidateQueries({ queryKey: surfacesKey });
    },
  });
  const status = check.data;
  const eligible = status?.state === "eligible" || status?.state === "configured";
  return (
    <div className="stack">
      <p>{t(copy.intro)}</p>
      {eligible && (
        <div className="stack tight">
          <strong>{t(copy[status.desktop])}</strong>
          <p>{t(status.desktop === "x11" ? copy.x11View : copy.waylandView)}</p>
          <small>{t(copy.consent)}</small>
        </div>
      )}
      {check.isPending && check.variables && <p role="status">{t(copy.waiting)}</p>}
      {status?.state === "unavailable" && <p role="status">{t(copy.reasons[status.reason])}</p>}
      <Failure error={check.error} />
      {status?.state === "ready" ? (
        <>
          <p role="status">{t(copy.ready)}</p>
          <button className="primary" onClick={() => open(status.surface_id)}>
            {t(copy.open)}
          </button>
        </>
      ) : (
        <button
          className="primary"
          data-testid={selectors.pages.reprobe}
          disabled={check.isPending}
          onClick={() => check.mutate(eligible)}
        >
          {t(
            check.isPending
              ? strings.common.loading
              : eligible
                ? status.state === "configured"
                  ? copy.resume
                  : copy.connect
                : copy.check,
          )}
        </button>
      )}
    </div>
  );
}
