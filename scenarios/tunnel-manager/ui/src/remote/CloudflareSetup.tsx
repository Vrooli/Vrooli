import { strings } from "../consts/strings";
import { i18n, useTranslation } from "../i18n";
import { useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { configClient } from "../api/config";
import { Dialog, Icon, Label, Square } from "./parts";
import { TailscaleSetup } from "./TailscaleSetup";

import { useConnection } from "./useConnection";

type Preview = Awaited<ReturnType<typeof configClient.bootstrapCloudflare>>;
type Verification = Awaited<ReturnType<typeof configClient.verifyCredentials>>;

export function CloudflareSetup({
  close,
  ready,
}: {
  close: () => void;
  ready: () => void;
}) {
  const { t } = useTranslation();
  const config = useConnection();
  const cache = useQueryClient();
  const [step, setStep] = useState<
    "choose" | "guide" | "manual" | "private" | "review" | "result"
  >("choose");
  const [token, setToken] = useState("");
  const [account, setAccount] = useState("");
  const [tunnel, setTunnel] = useState("");
  const [preview, setPreview] = useState<Preview>();
  const [checks, setChecks] = useState<Verification>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  function move(next: typeof step) {
    setError("");
    setStep(next);
  }
  // Keep the token out of query keys, mutation caches, and server error text.
  async function run(action: "preview" | "save" | "verify") {
    if (busy) return;
    setError("");
    setBusy(true);
    try {
      if (action === "preview") {
        setPreview(
          await configClient.bootstrapCloudflare({
            apiToken: token.trim(),
            accountId: account.trim(),
            tunnelId: tunnel.trim(),
            dryRun: true,
          }),
        );
        move("review");
        return;
      }
      if (action === "save") {
        if (!preview) return;
        const result = await configClient.bootstrapCloudflare({
          apiToken: token.trim(),
          accountId: preview.accountId,
          tunnelId: preview.tunnelId,
          dryRun: false,
        });
        if (!result.written) throw Error();
        setToken("");
        await cache.invalidateQueries({ queryKey: ["config-state"] });
      }
      move("result");
      setChecks(undefined);
      setChecks(await configClient.verifyCredentials({}));
    } catch {
      setError(
        action === "preview"
          ? i18n.t(strings.remote.couldnTPreviewThisAccountCheck)
          : action === "save"
            ? i18n.t(strings.remote.couldnTConfirmSetupCheckCloudflare)
            : i18n.t(strings.remote.verificationFailedCheckYourConnectionAnd),
      );
    } finally {
      setBusy(false);
    }
  }
  if (step === "private") return <TailscaleSetup close={close} />;
  const title = {
    choose: t(strings.remote.connectCloudflare),
    guide: t(strings.remote.prepareYourAccount),
    manual: t(strings.remote.connectYourAccount),
    review: t(strings.remote.reviewConnection),
    result: t(strings.remote.checkConnection),
  }[step];
  return (
    <Dialog
      title={title}
      close={() => {
        if (!busy) close();
      }}
      back={
        busy || step === "choose"
          ? undefined
          : () => {
              setToken("");
              move("choose");
            }
      }
    >
      {step === "choose" && (
        <>
          <p>{t(strings.remote.useAnExistingDomainYouHandle)}</p>
          {config.data?.readiness?.remoteAvailable && (
            <button
              className="primary"
              onClick={() => void run("verify")}
              disabled={busy}
            >
              {t(strings.remote.checkSavedCloudflareToken)}
            </button>
          )}
          <button className="choice" onClick={() => move("guide")}>
            <Square name="sparkles" />
            <Label
              title={t(strings.remote.guideMeThroughIt)}
              detail={t(strings.remote.prepareAScopedTokenAndPreview)}
            />
            <Icon name="chevron-right" />
          </button>
          <button className="choice" onClick={() => move("manual")}>
            <Square name="key-round" />
            <Label
              title={t(strings.remote.setItUpMyself)}
              detail={t(strings.remote.useAnExistingAPIToken)}
            />
            <Icon name="chevron-right" />
          </button>
          <button className="flat link" onClick={() => move("private")}>
            {t(strings.remote.iDonTHaveADomain)}
          </button>
        </>
      )}
      {step === "guide" && (
        <>
          <p>
            {t(strings.remote.signInTo)}{" "}
            <a
              className="link"
              target="_blank"
              rel="noreferrer"
              href="https://dash.cloudflare.com/"
            >
              {t(strings.remote.cloudflare)}
            </a>{" "}
            {t(strings.remote.andSelectTheDomainYouControl)}
          </p>
          <p>
            {t(strings.remote.createA)}{" "}
            <a
              className="link"
              target="_blank"
              rel="noreferrer"
              href="https://dash.cloudflare.com/profile/api-tokens"
            >
              {t(strings.remote.scopedAPIToken)}
            </a>{" "}
            {t(strings.remote.forThisAccountLimitTunnelDNS)}
          </p>
          <p>{t(strings.remote.weLlLookForYourConfigured)}</p>
          <button className="primary" onClick={() => move("manual")}>
            {t(strings.remote.enterToken)}
          </button>
        </>
      )}
      {step === "manual" && (
        <form
          className="stack"
          onSubmit={(event) => {
            event.preventDefault();
            void run("preview");
          }}
        >
          <p>{t(strings.remote.useAScopedAPITokenNever)}</p>
          <label className="field">
            {t(strings.remote.accountIDOptional)}
            <input
              autoComplete="off"
              value={account}
              disabled={busy}
              onChange={(e) => setAccount(e.target.value)}
            />
          </label>
          <label className="field">
            {t(strings.remote.tunnelIDOptional)}
            <input
              autoComplete="off"
              value={tunnel}
              disabled={busy}
              onChange={(e) => setTunnel(e.target.value)}
            />
          </label>
          <label className="field">
            {t(strings.remote.cloudflareAPIToken)}
            <input
              type="password"
              autoComplete="off"
              required
              value={token}
              disabled={busy}
              onChange={(e) => setToken(e.target.value)}
            />
          </label>
          <button className="primary" disabled={busy || !token.trim()}>
            {t(strings.remote.previewConnection)}
          </button>
        </form>
      )}
      {step === "review" && preview && (
        <>
          <Label title={t(strings.remote.account)} detail={preview.accountId} />
          <Label
            title={
              preview.tunnelId
                ? t(strings.remote.useExistingTunnel)
                : t(strings.remote.createTunnel)
            }
            detail={preview.tunnelId || "vrooli"}
          />
          <p>{t(strings.remote.saveTheAPIAndConnectorTokens)}</p>
          <button
            className="primary"
            disabled={busy}
            onClick={() => void run("save")}
          >
            {preview.tunnelId
              ? t(strings.remote.saveAndVerify)
              : t(strings.remote.createTunnelAndSave)}
          </button>
        </>
      )}
      {step === "result" && !busy && (
        <>
          <Label
            title={
              checks?.ready
                ? t(strings.remote.requiredChecksPassed)
                : t(strings.remote.connectionNeedsAttention)
            }
            detail={t(strings.remote.credentialsAloneDonTProtectYour)}
          />
          {checks?.capabilities.map((check) => (
            <Label
              key={check.name}
              title={check.name.replace(/_/g, " ")}
              detail={
                check.ready
                  ? t(strings.remote.ready)
                  : check.reason || t(strings.remote.needsAttention)
              }
            />
          ))}
          {checks?.ready ? (
            <button className="primary" onClick={ready}>
              {t(strings.remote.continue)}
            </button>
          ) : (
            <button onClick={() => void run("verify")}>
              {t(strings.remote.checkAgain)}
            </button>
          )}
          <a
            className="link"
            href="https://one.dash.cloudflare.com/"
            target="_blank"
            rel="noreferrer"
          >
            {t(strings.remote.reviewCloudflareAccess)}
          </a>
        </>
      )}
      {busy && <progress aria-label={t(strings.remote.checkingConnection)} />}
      {error && <p role="alert">{error}</p>}
    </Dialog>
  );
}
