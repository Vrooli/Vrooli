import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CheckCircle2, RefreshCw, ShieldAlert, Tv, Undo2, Wrench } from "lucide-react";
import { useState } from "react";
import {
  actOnPortalLauncher,
  readPortalLauncher,
  surfaceKey,
  type PortalLauncherStatus,
  type Surface,
} from "../api/surfaces";
import { Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { errorMessage } from "../lib/errorMessage";

export function isGoogleTV(surface: Surface) {
  if (surface.kind !== "tv" || !surface.device) return false;
  const direct = surface.device.capabilities?.some(
    (capability) => capability.name === "app-lifecycle" && capability.status === "available",
  );
  if (direct) return true;
  return Boolean(
    surface.device.transports?.some(
      (transport) =>
        transport.strategy_id === "android-adb" &&
        transport.capabilities?.["app-lifecycle"]?.status === "available",
    ),
  );
}

function healthTone(status: PortalLauncherStatus) {
  const active = status.health === "healthy" || status.health === "override";
  return active && !status.app_alert && !status.warning ? "positive" : "attention";
}

function homeLabel(pkg: string | undefined, portal: string) {
  if (!pkg) return "—";
  if (pkg.startsWith("com.vrooli.portal.tv.home")) return portal;
  if (pkg === "com.google.android.apps.tv.launcherx") return "Google TV";
  return pkg;
}

export function PortalLauncherControl({ surface }: { surface: Surface }) {
  const { t } = useTranslation();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const detected = isGoogleTV(surface);
  const labels = strings.launcher;
  const status = useQuery({
    enabled: detected,
    queryKey: ["portal-launcher", surface.id],
    queryFn: ({ signal }) => readPortalLauncher(surface.id, signal),
    staleTime: 3000,
    refetchInterval: 15000,
    retry: false,
  });
  const act = useMutation({
    mutationFn: (action: "enable" | "disable" | "repair") => actOnPortalLauncher(surface.id, action),
    onSuccess: (next) => {
      queryClient.setQueryData(["portal-launcher", surface.id], next);
      void queryClient.invalidateQueries({ queryKey: surfaceKey(surface.id) });
    },
  });
  if (!detected) return null;
  const data = status.data;
  const tone = data ? healthTone(data) : "neutral";
  const shortLabel = data
    ? t(labels.short[data.health])
    : status.isError
      ? t(labels.short.unavailable)
      : t(strings.common.loading);
  const overrideState = (() => {
    const override = data?.override;
    if (!override) return t(labels.overrideStates.unknown);
    if (!override.requested) return t(labels.overrideStates.off);
    if (!override.allowed) return t(labels.overrideStates.blocked);
    if (!override.connected) return t(labels.overrideStates.disconnected);
    if (override.pause_reason && override.pause_reason !== "none") return t(labels.overrideStates.paused);
    return t(labels.overrideStates.active);
  })();
  const bootState = (() => {
    const boot = data?.boot;
    if (!boot) return t(labels.bootStates.unknown);
    if (boot.broadcast_state && boot.broadcast_state !== "observed") return t(labels.bootStates.unavailable);
    if (typeof boot.route_attempted_boot === "number" && boot.route_attempted_boot >= 0) return t(labels.bootStates.observed);
    return t(labels.bootStates.unknown);
  })();
  const primary = Boolean(data?.can_enable || data?.can_repair);
  return (
    <>
      <button
        type="button"
        className="ghost launcher-pill"
        data-tone={tone}
        aria-label={t(labels.open, { status: shortLabel })}
        onClick={() => setOpen(true)}
      >
        <Tv size={15} aria-hidden />
        <span className="launcher-pill-label">{t(labels.pill)}</span>
        <span className="launcher-pill-state">{shortLabel}</span>
        <span className="launcher-dot" aria-hidden />
      </button>
      {open && (
        <Sheet title={t(labels.title)} close={() => { setOpen(false); act.reset(); }}>
          <div className="stack launcher-sheet">
            {status.isLoading && <p role="status">{t(strings.common.loading)}</p>}
            {status.isError && !data && (
              <div className="launcher-alert" role="alert">
                <span className="grow">{t(labels.statusUnavailable)}</span>
                <button type="button" className="ghost" onClick={() => void status.refetch()}>
                  {t(strings.common.retry)}
                </button>
              </div>
            )}
            {data && (
              <>
                <div className={`launcher-hero ${tone}`}>
                  <span className="launcher-orb" aria-hidden>
                    {tone === "positive" ? <CheckCircle2 size={22} /> : <ShieldAlert size={22} />}
                  </span>
                  <div className="grow">
                    <small>{t(labels.subtitle)}</small>
                    <h3>{t(labels.states[data.health])}</h3>
                    <p>{data.message}</p>
                  </div>
                </div>
                {data.next_action && tone !== "positive" && (
                  <p className="launcher-guidance">{data.next_action}</p>
                )}
                <dl className="launcher-facts">
                  <div>
                    <dt>{t(labels.currentHome)}</dt>
                    <dd>{homeLabel(data.current_home_package, t(labels.homePortal))}</dd>
                  </div>
                  <div>
                    <dt>{t(labels.version)}</dt>
                    <dd>{data.installed ? (data.version ?? "—") : t(labels.notInstalled)}</dd>
                  </div>
                  <div>
                    <dt>{t(labels.overrideLabel)}</dt>
                    <dd>{overrideState}</dd>
                  </div>
                  <div>
                    <dt>{t(labels.bootProtection)}</dt>
                    <dd>{bootState}</dd>
                  </div>
                </dl>
                {data.warning && (
                  <p className="launcher-alert" role="status">
                    {data.warning}
                  </p>
                )}
                {act.error && (
                  <p className="launcher-alert" role="alert">
                    {errorMessage(act.error, t)}
                  </p>
                )}
                <div className="launcher-actions">
                  {data.can_enable && (
                    <button
                      type="button"
                      className={primary ? "primary" : undefined}
                      disabled={act.isPending}
                      onClick={() => act.mutate("enable")}
                    >
                      <Tv size={16} aria-hidden />
                      {t(labels.enableAction)}
                    </button>
                  )}
                  {data.can_repair && (
                    <button
                      type="button"
                      className={primary ? "primary" : undefined}
                      disabled={act.isPending}
                      onClick={() => act.mutate("repair")}
                    >
                      <Wrench size={16} aria-hidden />
                      {t(labels.repairAction)}
                    </button>
                  )}
                  {data.can_disable && (
                    <button type="button" disabled={act.isPending} onClick={() => act.mutate("disable")}>
                      <Undo2 size={16} aria-hidden />
                      {t(labels.disableAction)}
                    </button>
                  )}
                </div>
                {act.isPending && <small role="status">{t(labels.working)}</small>}
                <details className="launcher-more">
                  <summary>{t(labels.details)}</summary>
                  <dl className="launcher-facts">
                    {data.home_component && (
                      <div>
                        <dt>{t(labels.homeComponent)}</dt>
                        <dd className="code">{data.home_component}</dd>
                      </div>
                    )}
                    {data.role_holders && data.role_holders.length > 0 && (
                      <div>
                        <dt>{t(labels.roleHolders)}</dt>
                        <dd className="code">{data.role_holders.join(", ")}</dd>
                      </div>
                    )}
                  </dl>
                  <button
                    type="button"
                    className="ghost"
                    disabled={status.isFetching || act.isPending}
                    onClick={() => void status.refetch()}
                  >
                    <RefreshCw size={15} aria-hidden />
                    {t(labels.refreshStatus)}
                  </button>
                </details>
              </>
            )}
          </div>
        </Sheet>
      )}
    </>
  );
}
