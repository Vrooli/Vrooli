import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { timestampDate, timestampFromDate } from "@bufbuild/protobuf/wkt";
import { useQuery } from "@tanstack/react-query";
import { QRCodeSVG } from "qrcode.react";
import { useEffect, useRef, useState } from "react";

import { exposureClient, LeaseStatus } from "../api/exposure";
import { routesClient, Tier } from "../api/routes";
import { Duration, type DurationRequest } from "./Duration";
import {
  address,
  checkAccess,
  checkHostAccess,
  description,
  deadline,
  stop,
  stillSelected,
  switchToSessions,
} from "./accessActions";
import { Icon, Square } from "./parts";
import { confirmPhone } from "./preferences";
import type { Action, FlowProps } from "./types";

import { AccessSetup } from "./AccessSetup";
import { useFlowDialog, line } from "./useFlowDialog";

type Step =
  | Action
  | "edit"
  | "extend"
  | "remove"
  | "phone"
  | "confirmed"
  | "fix"
  | "checked";

export default function AccessFlow({
  app: initial,
  apps,
  action,
  refresh,
  close,
  go,
  add,
}: FlowProps) {
  const { t } = useTranslation();
  // A completed stop must not dismiss a different dialog opened while it ran.
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => {
      mounted.current = false;
    };
  }, []);
  const { step, show, run, diagnostics, dialog, feedback } =
    useFlowDialog<Step>(action, { go, refresh, close });
  const [app, select] = useState(initial);
  const [all] = useState(() =>
    apps.filter((a) => a.active || a.lease?.status === LeaseStatus.CLOSING),
  );

  const lease = app?.lease;
  const expires = lease?.expiresAt && timestampDate(lease.expiresAt);
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    if (!lease?.expiresAt) return;
    const timer = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(timer);
  }, [lease?.expiresAt]);

  const origin = app && address(app);
  const expired = !!expires && expires.getTime() <= now;
  // Apps opened from the catalog may have changed since inventory loaded.
  // Never reuse a previous dialog's sign-in result to display a new QR.
  const handoff = useQuery({
    queryKey: ["handoff", origin, lease?.id],
    enabled:
      step === "handoff" &&
      !!origin &&
      app.active &&
      !expired &&
      lease?.status !== LeaseStatus.CLOSING,
    queryFn: ({ signal }) =>
      checkHostAccess(new URL(origin || "").hostname, true, signal),
    retry: false,
    refetchOnMount: "always",
    refetchInterval: 60_000,
  });

  const end = (
    <button className="red" onClick={() => show("end")}>
      {t(strings.remote.endAccess)}
    </button>
  );
  if (feedback) return feedback;
  if (step === "begin" && app?.route?.tier === Tier.CORE) {
    return dialog(
      t(strings.remote.switchTitle),
      t(strings.remote.switchDetail),
      <>
        {line(app.name, address(app))}
        <button
          className="primary"
          onClick={() =>
            run(t(strings.remote.switchAction), async () => {
              select(await switchToSessions(app));
              await refresh();
            })
          }
        >
          {t(strings.remote.switchAction)}
        </button>
        <button onClick={close}>{t(strings.remote.cancel)}</button>
      </>,
    );
  }
  if (step === "begin" || step === "local")
    return (
      <AccessSetup
        app={app}
        initial={step}
        apps={apps}
        add={add}
        close={close}
        go={go}
        refresh={refresh}
        onAllowed={(active) => {
          select(active);
          show("handoff");
        }}
      />
    );
  if (step === "endAll" || step === "end") {
    const targets = step === "endAll" ? all : app ? [app] : [];
    return dialog(
      step === "endAll"
        ? t(strings.remote.endAllRemoteAccess)
        : t(strings.remote.endAccessTo) +
            (app?.name ?? t(strings.remote.thisApp)) +
            "?",
      t(strings.remote.stopConnections, {
        apps: targets.map((a) => a.name).join(", "),
      }),
      <>
        <button
          className="red"
          onClick={() =>
            run(t(strings.remote.closingAccess), async () => {
              const failed: string[] = [];
              for (const target of targets) {
                try {
                  if (!stillSelected(target, apps))
                    throw new Error(
                      t(strings.remote.checkThisAddressInDiagnostics),
                    );
                  await stop(target);
                } catch (err) {
                  failed.push(target.name + " — " + description(err));
                }
              }
              if (failed.length)
                throw new Error(
                  t(strings.remote.closureUnconfirmedFor) + failed.join(". "),
                );
              await refresh();
              if (mounted.current) close();
            })
          }
        >
          {t(strings.remote.endAccessNow)}
        </button>
        <button onClick={close}>{t(strings.remote.keepAccess)}</button>
      </>,
    );
  }
  if (!app)
    return dialog(
      t(strings.remote.chooseAnApp),
      t(strings.remote.selectAnAppToContinue),
      <button onClick={add}>{t(strings.remote.chooseApp)}</button>,
    );
  const url = origin;
  const duration = expires
    ? deadline(expires)
    : lease?.untilStopped
      ? t(strings.remote.untilYouStopAccess)
      : t(strings.remote.noAutomaticDeadline);
  const local = app.route?.serviceTarget;
  const details = (
    <div>
      {local && line(t(strings.remote.localService), local)}
      {url && line(t(strings.remote.address), url)}
    </div>
  );
  if (lease?.status === LeaseStatus.CLOSING || expired)
    return dialog(
      t(strings.remote.accessIsEnding),
      t(strings.remote.theSessionIsOverCheckThat),
      <>
        {details}
        {end}
        {diagnostics}
      </>,
    );
  if (step === "manage")
    return dialog(
      app.name,
      app.active
        ? t(strings.remote.cloudflareLabel) + duration
        : t(strings.remote.remoteAccessIsOff),
      <>
        {details}
        {app.active ? (
          <>
            <button className="primary" onClick={() => show("handoff")}>
              {t(strings.remote.openLink)}
            </button>
            {lease && (
              <button onClick={() => show("edit")}>
                <Icon name="clock" />
                {t(strings.remote.changeDuration)}
              </button>
            )}
            {expires && (
              <button onClick={() => show("extend")}>
                {t(strings.remote.extendByOneHour)}
              </button>
            )}
            {end}
          </>
        ) : (
          <>
            <button className="primary" onClick={() => show("begin")}>
              {t(strings.remote.setUpAccess)}
            </button>
            {app.route && !app.route.enabled && (
              <button onClick={() => show("remove")}>
                {t(strings.remote.removeFromList)}
              </button>
            )}
          </>
        )}
      </>,
    );
  if (step === "remove")
    return dialog(
      t(strings.remote.remove) + app.name + "?",
      t(strings.remote.deleteThisSavedAddressYourLocal),
      <>
        {details}
        <button
          className="red"
          onClick={() =>
            run(t(strings.remote.removingAddress), async () => {
              if (
                !app.route ||
                !(await routesClient.deleteRoute({ id: app.route.id })).deleted
              )
                throw new Error(t(strings.remote.theSavedAddressCouldnTBe));
              await refresh();
              if (mounted.current) close();
            })
          }
        >
          {t(strings.remote.removeAddress)}
        </button>
        <button onClick={close}>{t(strings.remote.cancel)}</button>
      </>,
    );
  const change = (request: DurationRequest) =>
    run(t(strings.remote.changingDuration), async () => {
      if (!lease) throw new Error(t(strings.remote.theSessionIsMissing));
      const updated = await exposureClient.extendLease({
        leaseId: lease.id,
        ...request,
      });
      if (!updated.lease)
        throw new Error(t(strings.remote.theNewDurationCouldnTBe));
      select({ ...app, lease: updated.lease });
      await refresh();
      show("manage");
    });
  if (step === "edit")
    return dialog(
      t(strings.remote.changeDuration),
      t(strings.remote.editDuration, { app: app.name, duration }),
      <Duration lease={lease} submit={change} />,
      () => show("manage"),
    );
  if (step === "extend" && expires) {
    const date = new Date(expires.getTime() + 3600000);
    return dialog(
      t(strings.remote.addOneHour),
      t(strings.remote.extendDuration, {
        app: app.name,
        deadline: deadline(date),
      }),
      <button
        className="primary"
        onClick={() => change({ expiresAt: timestampFromDate(date) })}
      >
        {t(strings.remote.confirmExtension)}
      </button>,
      () => show("manage"),
    );
  }
  if (!app.active || !url)
    return dialog(
      t(strings.remote.addressUnavailable),
      t(strings.remote.checkTheAppAndItsConnection),
      <>
        {diagnostics}
        {app.active && end}
      </>,
    );
  if (step === "phone")
    return dialog(
      t(strings.remote.checkYourPhone),
      t(strings.remote.confirmTheSameAppOpensOver),
      <>
        <div className="phone stack">
          <small>{t(strings.remote.onYourOtherDevice)}</small>
          <Square name={app.icon} />
          <h2>{app.name}</h2>
          <small>{url}</small>
        </div>
        <button
          className="primary"
          onClick={() =>
            run(t(strings.remote.checkingTheAddress), async () => {
              await checkAccess(app, true);
              if (lease && !confirmPhone(lease.id))
                throw new Error(t(strings.remote.thePhoneTestPassedButThis));
              await refresh();
              show("confirmed");
            })
          }
        >
          {t(strings.remote.confirmRemoteTest)}
        </button>
        <button onClick={() => show("fix")}>
          {t(strings.remote.itDidnTOpen)}
        </button>
      </>,
      () => show("handoff"),
    );
  if (step === "confirmed")
    return dialog(
      t(strings.remote.readyForYourNextTrip),
      t(strings.remote.bookmarkTheAddressOnYourPhone),
      <>
        {line(app.name, duration)}
        <button className="primary" onClick={close}>
          {t(strings.remote.done)}
        </button>
        {end}
      </>,
    );
  if (step === "fix")
    return dialog(
      t(strings.remote.letSCheckTheConnection),
      t(strings.remote.keepThisComputerAwakeCheckMobile),
      <>
        <button
          className="primary"
          onClick={() =>
            run(t(strings.remote.checkingSignIn), async () => {
              await checkAccess(app, true);
              show("checked");
            })
          }
        >
          {t(strings.remote.runChecks)}
        </button>
        {end}
      </>,
      () => show("handoff"),
    );
  if (step === "checked")
    return dialog(
      t(strings.remote.signInIsResponding),
      t(strings.remote.tryTheAddressAgainInA),
      <>
        <button className="primary" onClick={() => show("handoff")}>
          {t(strings.remote.showAddress)}
        </button>
        {diagnostics}
      </>,
    );
  if (handoff.isError && !handoff.isFetching)
    return dialog(
      t(strings.remote.addressUnavailable),
      description(handoff.error),
      <>
        <button className="primary" onClick={() => void handoff.refetch()}>
          {t(strings.remote.retry)}
        </button>
        {diagnostics}
        {end}
      </>,
    );
  if (!handoff.isSuccess || handoff.isFetching || !handoff.isFetchedAfterMount)
    return dialog(
      t(strings.remote.checkingSignIn),
      t(strings.remote.checkingTheAddress),
      end,
    );
  return dialog(
    t(strings.remote.open) + app.name,
    t(strings.remote.onYourOtherDeviceSwitchOff),
    <>
      <QRCodeSVG
        title={t(strings.remote.open) + app.name}
        className="qr"
        value={url}
        marginSize={4}
        size={145}
      />
      <small style={{ textAlign: "center", overflowWrap: "anywhere" }}>
        <a href={url} target="_blank" rel="noreferrer">
          {url}
        </a>{" "}
        · {duration}
        <br />
        {t(strings.remote.scanWithYourPhoneCamera)}
      </small>
      <button className="primary" onClick={() => show("phone")}>
        <Icon name="smartphone" />
        {t(strings.remote.iVeOpenedTheLink)}
      </button>
      <button onClick={() => show("fix")}>
        {t(strings.remote.iCanTConnect)}
      </button>
      <button className="flat red" onClick={() => show("end")}>
        {t(strings.remote.endAccess)}
      </button>
    </>,
  );
}
