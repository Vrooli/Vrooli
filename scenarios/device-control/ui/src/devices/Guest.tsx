import { useEffect, useState } from "react";
import { skipToken, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CircleCheck, Hourglass, Smartphone } from "lucide-react";
import { useNavigate } from "react-router-dom";

import {
  closeSurface,
  guestStatus,
  launchGuest,
  surfacesKey,
  temporaryAndroid,
  useSurfaces,
  type Inventory,
  type Surface,
  type Ticket,
} from "../api/surfaces";
import { DeviceControlApiError } from "../api/client";
import { forgetPreview } from "../app/previews";
import { useOperatorScope } from "../app/operator";
import { Failure, Loading } from "../components/Feedback";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

const guest = strings.guest;
function reason(code?: string) {
  switch (code) {
    case "android_sdk_unavailable":
      return guest.sdk;
    case "android_kvm_unavailable":
      return guest.kvm;
    case "android_image_unavailable":
      return guest.image;
    case "guest_capacity":
      return guest.capacity;
    case "guest_closed":
      return guest.ended;
    case "boot_failed":
      return strings.connect.bootFailed;
    default:
      return guest.unavailable;
  }
}

interface Intent {
  key: string;
  startedAt: number;
  ticket?: Ticket;
}

// Neither closing the sheet nor losing a response is a second launch.
// Keep the single in-flight request and its ticket in this tab for retries.
export function GuestSetup({ open }: { open: (id: string) => void }) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const inventory = useSurfaces();
  const host = inventory.data?.android_guest;
  const scope = useOperatorScope();
  const intentKey = ["android-launch", scope];
  const { data: intent } = useQuery<Intent | null>({
    queryKey: intentKey,
    queryFn: skipToken,
    gcTime: (host?.idle_timeout_seconds || 300) * 1000,
  });
  const start = useMutation({
    mutationFn: launchGuest,
    onMutate: (key) => {
      query.setQueryData<Intent | null>(intentKey, (current) =>
        current?.key === key ? current : { key, startedAt: Date.now() },
      );
    },
    onSuccess: (ticket, key) => {
      query.setQueryData<Intent | null>(intentKey, (pending) =>
        pending?.key === key ? { ...pending, ticket } : pending,
      );
    },
  });
  const ticket = intent?.ticket;
  const status = useQuery({
    queryKey: ["android-boot", scope, ticket?.id],
    enabled: ticket?.state === "starting",
    queryFn: ({ signal }) => guestStatus(ticket?.id ?? "", signal),
    refetchInterval: ({ state }) =>
      state.error || (state.data && state.data.state !== "starting") ? false : 1000,
    retry: 1,
  });
  // Show measured time through the most recent successful poll. No predicted
  // completion time or extra polling while the setup sheet is closed.
  const elapsed = intent ? Math.max(0, Math.floor((status.dataUpdatedAt - intent.startedAt) / 1000)) : 0;
  const expired = status.error instanceof DeviceControlApiError && status.error.status === 404;
  const result = status.data ?? ticket;
  useEffect(() => {
    if (!result || result === ticket || result.state === "starting") return;
    query.setQueryData<Intent | null>(["android-launch", scope], (item) =>
      item?.ticket?.id === result.id ? { ...item, ticket: result } : item,
    );
  }, [result, ticket, query, scope]);
  const ready = result?.state === "ready" && result.target?.id;
  const failed = !!result && (result.state === "failed" || (result.state === "ready" && !ready));
  useEffect(() => {
    if (ready || failed) void query.invalidateQueries({ queryKey: surfacesKey });
  }, [ready, failed, query]);

  if (inventory.isLoading && !intent) return <Loading />;
  return (
    <section className="stack guest-setup">
      <div className="row">
        <Smartphone aria-hidden size={20} />
        <h3>{t(guest.title)}</h3>
      </div>
      <p>{t(guest.hint)}</p>
      {!!host?.max_duration_seconds && !!host.idle_timeout_seconds && (
        <small>
          {t(guest.lifetime, {
            max: host.max_duration_seconds / 60,
            idle: host.idle_timeout_seconds / 60,
          })}
        </small>
      )}
      {expired ? (
        <>
          <p role="alert">{t(guest.ended)}</p>
          <button
            onClick={() => {
              query.setQueryData(intentKey, null);
              void inventory.refetch();
            }}
          >
            {t(strings.common.refresh)}
          </button>
        </>
      ) : ready ? (
        <>
          <div className="row" role="status">
            <CircleCheck size={18} aria-hidden />
            {t(strings.connect.bootReady)}
          </div>
          <button
            className="primary"
            data-testid={selectors.pages.openGuest}
            onClick={() => {
              query.setQueryData(intentKey, null);
              open(ready);
            }}
          >
            {t(guest.open)}
          </button>
        </>
      ) : result?.state === "starting" ? (
        <>
          <Failure error={status.error} retry={() => void status.refetch()} />
          {!status.error && (
            <div className="stack tight">
              <Loading>{t(strings.connect.booting, { name: t(guest.title) })}</Loading>
              {!!elapsed && (
                <small>
                  <time dateTime={`PT${elapsed}S`} aria-live="off">
                    {t(guest.waited, {
                      time: `${Math.floor(elapsed / 60)}:${String(elapsed % 60).padStart(2, "0")}`,
                    })}
                  </time>
                </small>
              )}
            </div>
          )}
          <small>{t(guest.wait)}</small>
        </>
      ) : (
        <>
          {failed && <p role="alert">{t(reason(result.code))}</p>}
          <Failure error={start.error} />
          {inventory.error ? (
            <Failure error={inventory.error} retry={() => void inventory.refetch()} />
          ) : host?.available || (intent && !ticket) ? (
            <button
              className="primary"
              data-testid={selectors.pages.launchGuest}
              disabled={start.isPending}
              onClick={() => start.mutate(!ticket && intent ? intent.key : crypto.randomUUID())}
            >
              {t(start.isPending ? strings.common.loading : intent ? strings.common.retry : guest.launch)}
            </button>
          ) : (
            <>
              <p className="muted">{t(reason(host?.reason))}</p>
              <button onClick={() => void inventory.refetch()}>{t(strings.common.refresh)}</button>
            </>
          )}
        </>
      )}
    </section>
  );
}

export function GuestExpiry({ surface }: { surface: Surface }) {
  const { t } = useTranslation();
  const expires = Date.parse(surface.expires_at ?? "");
  if (!Number.isFinite(expires)) return <>{t(guest.title)}</>;
  return (
    <time dateTime={surface.expires_at}>
      {t(guest.until, {
        time: new Date(expires).toLocaleTimeString(document.documentElement.lang, {
          hour: "numeric",
          minute: "2-digit",
        }),
      })}
    </time>
  );
}

export function GuestLifetime({
  surface,
  busy = false,
  done,
  closing,
}: {
  surface: Surface;
  busy?: boolean;
  done?: () => void;
  closing?: (pending: boolean) => void;
}) {
  const { t } = useTranslation();
  const query = useQueryClient();
  const scope = useOperatorScope();
  const navigate = useNavigate();
  const [confirm, setConfirm] = useState(false);
  const idle = surface.driver === "idle" && !busy;
  const close = useMutation({
    mutationFn: () => closeSurface(surface.id),
    onMutate: () => closing?.(true),
    onError: () => closing?.(false),
    onSuccess: () => {
      forgetPreview(surface.id);
      query.setQueryData<Intent | null>(["android-launch", scope], (item) =>
        item?.ticket?.target?.id === surface.id ? null : item,
      );
      query.setQueryData<Inventory>(
        surfacesKey,
        (current) =>
          current && {
            ...current,
            surfaces: current.surfaces.filter(({ id }) => id !== surface.id),
          },
      );
      if (done) done();
      else navigate("/devices", { replace: true });
    },
    onSettled: () => {
      void query.invalidateQueries({ queryKey: surfacesKey });
    },
  });
  useEffect(() => {
    if (!idle) setConfirm(false);
  }, [idle]);
  if (!temporaryAndroid(surface)) return null;
  return (
    <section className="item stack tight guest-lifetime">
      <div className="row">
        <Hourglass size={17} aria-hidden />
        <strong className="grow">
          <GuestExpiry surface={surface} />
        </strong>
        {surface.capabilities.includes("close") && !confirm && (
          <button
            className="danger"
            data-testid={selectors.pages.closeGuest}
            disabled={!idle}
            onClick={() => setConfirm(true)}
          >
            {t(guest.close)}
          </button>
        )}
      </div>
      <small>{t(!idle ? guest.busy : surface.availability === "ready" ? guest.leave : guest.retire)}</small>
      {confirm && (
        <>
          <p>{t(guest.erase)}</p>
          <div className="row wrap">
            <button
              disabled={close.isPending}
              onClick={() => {
                setConfirm(false);
                close.reset();
              }}
            >
              {t(strings.common.cancel)}
            </button>
            <button
              className="danger"
              data-testid={selectors.pages.confirmCloseGuest}
              disabled={!idle || close.isPending}
              onClick={() => close.mutate()}
            >
              {t(close.isPending ? strings.common.loading : guest.confirm)}
            </button>
          </div>
          <Failure error={close.error} />
        </>
      )}
    </section>
  );
}
