import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { useState } from "react";
import { configClient } from "../api/config";
import { exposureClient } from "../api/exposure";
import { CloudflareSetup } from "./CloudflareSetup";
import { Duration } from "./Duration";
import { TailscaleSetup } from "./TailscaleSetup";
import { allow, address, checkAccess, prepare } from "./accessActions";
import { Icon, Label, Square } from "./parts";
import type { FlowProps, RemoteApp } from "./types";
import { useFlowDialog, line } from "./useFlowDialog";

type SetupStep =
  "local" | "localConfirm" | "begin" | "tail" | "cloud" | "policy" | "review";

function choice(
  icon: string,
  title: string,
  detail: string,
  choose: () => void,
) {
  return (
    <button className="choice" onClick={choose}>
      <Square name={icon} />
      <Label title={title} detail={detail} />
      <Icon name="chevron-right" />
    </button>
  );
}

export function AccessSetup(
  props: Pick<
    FlowProps,
    "apps" | "close" | "add" | "refresh" | "go" | "app"
  > & {
    initial: "begin" | "local";
    onAllowed: (app: RemoteApp) => void;
  },
) {
  const { t } = useTranslation();
  const { apps, close, add, refresh, onAllowed } = props;
  const { step, show, run, error, setError, diagnostics, dialog, feedback } =
    useFlowDialog<SetupStep>(props.initial, props);
  const [app, select] = useState(props.app);
  const [name, setName] = useState("");
  const [domain, setDomain] = useState("");
  const [ownerId, setOwnerId] = useState("");
  const [status, setStatus] = useState(0);
  const [port, setPort] = useState("");
  const [policy, setPolicy] = useState("");
  if (feedback) return feedback;
  const localPrefix = "http://127.0.0.1:";
  const target = localPrefix + port;
  if (step === "local")
    return dialog(
      t(strings.remote.addALocalWebApp),
      t(strings.remote.useAWebAppRunningOn),
      <form
        className="localForm"
        onSubmit={(event) => {
          event.preventDefault();
          const title = name.trim();
          const id = title
            .toLowerCase()
            .replace(/[^a-z0-9]+/g, "-")
            .replace(/^-|-$/g, "");
          if (!id || !/^[\p{L}\p{N}][\p{L}\p{N} ._-]{0,31}$/u.test(title))
            return setError(t(strings.remote.useLettersSpacesNumbersDotsOr));
          if (!/^[1-9]\d{0,4}$/.test(port) || Number(port) > 65535)
            return setError(t(strings.remote.enterAPortNumberFrom1));
          if (
            apps.some(
              (a) =>
                a.id === id ||
                a.route?.subdomain === id ||
                a.name.toLowerCase() === title.toLowerCase(),
            )
          )
            return setError(t(strings.remote.thatNameOrAddressIsIn));
          if (
            apps.some(
              (a) =>
                a.route?.serviceTarget === target ||
                a.route?.localPort === Number(port),
            )
          )
            return setError(t(strings.remote.thatPortIsAlreadySavedManage));
          run(t(strings.remote.checkingThisComputer), async () => {
            const response = await exposureClient.checkLocalApp({
              port: Number(port),
            });
            if (!response.ownerId)
              throw new Error(t(strings.remote.aWebPageRespondedButThis));
            setOwnerId(response.ownerId);
            setStatus(response.status);
            select({
              id,
              name: title,
              active: false,
              icon: "globe",
              localPort: Number(port),
            });
            show("localConfirm");
          });
        }}
      >
        <label className="field">
          {t(strings.remote.appName)}
          <input
            required
            maxLength={32}
            placeholder={t(strings.remote.photoJournal)}
            value={name}
            onChange={(e) => setName(e.target.value)}
          />
        </label>
        <label className="field">
          {t(strings.remote.localHTTPAddress)}
          <div className="portbox">
            <span>{localPrefix}</span>
            <input
              aria-label={t(strings.remote.port)}
              required
              inputMode="numeric"
              placeholder="3000"
              value={port}
              onChange={(e) => setPort(e.target.value)}
            />
          </div>
        </label>
        <small>{t(strings.remote.onlyBrowserAppsOnThisComputer)}</small>
        {error && (
          <div role="alert" id="localError">
            {error}
          </div>
        )}
        <button className="primary">{t(strings.remote.checkLocalApp)}</button>
      </form>,
      add,
    );
  if (!app)
    return dialog(
      t(strings.remote.chooseAnApp),
      t(strings.remote.selectAnAppToContinue),
      <button onClick={add}>{t(strings.remote.chooseApp)}</button>,
    );
  const url = address(app);
  const local = app.route?.serviceTarget || (port ? target : "");
  const details = (
    <div>
      {local && line(t(strings.remote.localService), local)}
      {url && line(t(strings.remote.address), url)}
    </div>
  );
  if (step === "localConfirm")
    return dialog(
      t(strings.remote.isThisYourWebApp),
      t(strings.remote.checkTheAddressAgainstTheApp),
      <>
        {line(t(strings.remote.name), app.name)}
        {line(t(strings.remote.localWebsite), target)}
        {line(
          t(strings.remote.webPage),
          t(strings.remote.http) + String(status),
        )}
        {line(t(strings.remote.appSOwnSignIn), t(strings.remote.unknown))}
        <div className="notice">
          {t(strings.remote.continueOnlyIfYouTrustThis)}
        </div>
        <button className="primary" onClick={() => show("begin")}>
          {t(strings.remote.chooseConnection)}
        </button>
      </>,
      () => show("local"),
    );
  if (step === "begin")
    return dialog(
      t(strings.remote.use) + app.name + t(strings.remote.awayFromHome),
      t(strings.remote.whichSoundsMoreLikeYou),
      <>
        {choice(
          "smartphone",
          t(strings.remote.iCanInstallAnApp),
          t(strings.remote.tailscaleOnBothDevicesNoDomain),
          () => show("tail"),
        )}
        {choice(
          "globe",
          t(strings.remote.iWantABrowserLink),
          t(strings.remote.cloudflareSignInRequiresADomain),
          () =>
            run(t(strings.remote.checkingCloudflare), async () => {
              const { readiness } = await configClient.getConfig({});
              show(readiness?.syncReady ? "policy" : "cloud");
            }),
        )}
        <button className="flat" onClick={close}>
          {t(strings.remote.stayLocal)}
        </button>
      </>,
    );
  if (step === "tail") return <TailscaleSetup close={() => show("begin")} />;
  if (step === "cloud")
    return (
      <CloudflareSetup
        close={() => show("begin")}
        ready={() => show("policy")}
      />
    );
  if (step === "policy")
    return dialog(
      t(strings.remote.requireSignIn),
      t(strings.remote.protectedAddress, { app: app.name }),
      <>
        {url ? (
          details
        ) : (
          <>
            {line(t(strings.remote.addressPrefix), app.id)}
            <label className="field">
              {t(strings.remote.domain)}
              <input
                placeholder={t(strings.remote.useTheConfiguredDomain)}
                autoCapitalize="none"
                spellCheck={false}
                value={domain}
                onChange={(event) => setDomain(event.target.value)}
              />
            </label>
          </>
        )}
        <small>{t(strings.remote.saveTheAddressWithAccessOff)}</small>
        {error && (
          <>
            <div role="alert">{error}</div>
            {diagnostics}
          </>
        )}
        <button
          className="primary"
          onClick={() =>
            run(t(strings.remote.checkingAccess), async () => {
              if (local) {
                const result = await exposureClient.checkLocalApp({
                  port: Number(new URL(local).port || 80),
                });
                if (
                  !result.ownerId ||
                  (ownerId && result.ownerId !== ownerId)
                ) {
                  throw new Error(t(strings.remote.theAppOnThisPortChanged));
                }
                setOwnerId(result.ownerId);
                setStatus(result.status);
              }
              const saved = await prepare(
                app,
                local,
                domain.trim().toLowerCase(),
              );
              select(saved);
              await refresh();
              setPolicy(await checkAccess(saved, false));
              show("review");
            })
          }
        >
          {t(strings.remote.saveAndCheckPolicy)}
        </button>
        <button onClick={() => show("cloud")}>
          {t(strings.remote.connectCloudflare)}
        </button>
      </>,
      () => show("begin"),
    );
  if (step === "review")
    return dialog(
      t(strings.remote.allowRemoteAccess),
      app.name +
        t(strings.remote.willHaveTheSameControlsAs) +
        (app.id === "web-console"
          ? t(strings.remote.thisIncludesRunningCommands)
          : ""),
      <>
        <div>
          {line(t(strings.remote.onlyThisApp), app.name)}
          {local &&
            line(
              t(strings.remote.localAddress),
              local + t(strings.remote.httpLabel) + String(status),
            )}
          {line(t(strings.remote.whoCanSignIn), policy)}
          {line(t(strings.remote.cloudflare), url)}
        </div>
        <div className="notice">{t(strings.remote.theSignInPageIsPublic)}</div>
        {local && (
          <small>{t(strings.remote.startThisServiceYourselfIfA)}</small>
        )}
        <Duration
          submit={(request) =>
            run(t(strings.remote.testingTheAddress), async () => {
              const active = await allow(app, request, ownerId);
              await refresh();
              onAllowed(active);
            })
          }
        />
        <button className="flat link" onClick={() => show("begin")}>
          {t(strings.remote.changeConnection)}
        </button>
      </>,
    );
  return null;
}
