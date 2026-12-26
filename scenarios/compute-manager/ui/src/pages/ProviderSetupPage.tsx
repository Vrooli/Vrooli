import { useCallback, useEffect, useMemo, useState } from "react";
import { create } from "@bufbuild/protobuf";
import {
  BeginSetupStepRequestSchema,
  ListProvidersRequestSchema,
  VerifyProviderRequestSchema,
} from "@vrooli/proto-types/compute-manager/v1/setup/setup_pb";
import { setup, fetchProviderReadiness } from "../api/provider-catalogue";
import { akashSetupView } from "../features/provider-setup/akashReadiness";
import { isFreshPrice, milliseconds } from "../features/provider-setup/priceEvidence";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";

const minor = (value: bigint) => `${value / 100n}.${(value % 100n).toString().padStart(2, "0")}`;
const onboardingURL = "/embedded/vrooli-onboarding/?target=local&step=credentials";
const labels = strings.providerSetup;
type SetupError = typeof labels.catalogueError | typeof labels.decisionError | typeof labels.verifyError;

export function ProviderSetupPage() {
  const { t, i18n } = useTranslation();
  const [loading, setLoading] = useState(true);
  const [, tick] = useState(0);
  const now = Date.now();
  const timestamp = (value: Parameters<typeof milliseconds>[0]) =>
    value ? new Date(milliseconds(value)).toLocaleString(i18n.language) : t(labels.unverified);
  const [providers, setProviders] = useState<Awaited<ReturnType<typeof setup.listProviders>>["providers"]>([]);
  const [readiness, setReadiness] = useState<
    Record<string, Awaited<ReturnType<typeof setup.getReadiness>>["readiness"]>
  >({});
  const [errors, setErrors] = useState<Record<string, SetupError | undefined>>({});
  const [working, setWorking] = useState<Record<string, boolean>>({});
  const [regions, setRegions] = useState<Record<string, string>>({});

  const refresh = useCallback(async (id: string) => {
    const result = await fetchProviderReadiness(id);
    setReadiness((old) => ({ ...old, [id]: result?.providerId === id ? result : undefined }));
    setErrors((old) => ({ ...old, [id]: undefined }));
  }, []);

  useEffect(() => {
    let mounted = true;
    void setup
      .listProviders(create(ListProvidersRequestSchema))
      .then(async (result) => {
        if (!mounted) return;
        setProviders(result.providers);
        setLoading(false);
        await Promise.all(result.providers.map((p) => refresh(p.id)));
      })
      .catch(() => {
        if (mounted) setErrors({ catalogue: labels.catalogueError });
      });
    return () => {
      mounted = false;
    };
  }, [refresh]);

  const pendingProviders = useMemo(
    () =>
      Object.keys(readiness)
        .filter((id) => readiness[id]?.activeStep)
        .join(","),
    [readiness],
  );

  useEffect(() => {
    if (!pendingProviders) return;
    const ids = pendingProviders.split(",");
    const timer = window.setInterval(() => {
      void Promise.all(ids.map(refresh));
    }, 3000);
    return () => window.clearInterval(timer);
  }, [pendingProviders, refresh]);

  async function beginStep(providerId: string, stepId: string) {
    const key = `${providerId}:${stepId}`;
    setWorking((old) => ({ ...old, [key]: true }));
    setErrors((old) => ({ ...old, [providerId]: undefined }));
    try {
      await setup.beginSetupStep(create(BeginSetupStepRequestSchema, { providerId, stepId }));
      await refresh(providerId);
    } catch {
      setErrors((old) => ({ ...old, [providerId]: labels.decisionError }));
    } finally {
      setWorking((old) => ({ ...old, [key]: false }));
    }
  }

  async function verify(providerId: string, region: string, size: string) {
    setWorking((old) => ({ ...old, [`verify:${providerId}`]: true }));
    setErrors((old) => ({ ...old, [providerId]: undefined }));
    try {
      const result = await setup.verifyProvider(create(VerifyProviderRequestSchema, { providerId, region, size }));
      setReadiness((old) => ({
        ...old,
        [providerId]: result.readiness?.providerId === providerId ? result.readiness : undefined,
      }));
    } catch {
      setErrors((old) => ({ ...old, [providerId]: labels.verifyError }));
    } finally {
      setWorking((old) => ({ ...old, [`verify:${providerId}`]: false }));
    }
  }

  const expiry = Math.min(
    ...Object.values(readiness).flatMap(
      (status) => status?.prices.map((price) => milliseconds(price.expiresAt)).filter((time) => time > now) ?? [],
    ),
  );
  useEffect(() => {
    if (!Number.isFinite(expiry)) return;
    const timer = window.setTimeout(
      () => tick((count) => count + 1),
      Math.min(2_147_483_647, Math.ceil(expiry - Date.now())),
    );
    return () => window.clearTimeout(timer);
  }, [expiry]);

  return (
    <main className="mx-auto flex w-full max-w-4xl flex-col gap-6 p-4 sm:p-8">
      <header>
        <h1 className="text-2xl font-semibold">{t(labels.title)}</h1>
        <p className="mt-2 text-sm text-slate-600 dark:text-slate-300">{t(labels.intro)}</p>
      </header>
      {loading && !errors.catalogue && <p role="status">{t(labels.checking)}</p>}
      {errors.catalogue && <p role="alert">{t(errors.catalogue)}</p>}
      {providers.map((provider) => {
        const result = readiness[provider.id];
        const isAkash = provider.id === "akash";
        const freshPrices = result?.prices.filter((price) => isFreshPrice(price, provider, now)) ?? [];
        const akash =
          isAkash && result
            ? akashSetupView(
                provider,
                {
                  ...result,
                  prices: freshPrices,
                },
                now,
              )
            : undefined;
        const consoleStepsComplete = provider.consoleSteps.every((step) =>
          result?.evidence.some((evidence) => evidence.id === `console:${step.id}` && evidence.verified),
        );
        const offer = provider.offers[0];
        const supportsProbe =
          provider.probes.length > 0 && provider.probes.every((probe) => probe.readOnly && probe.method === "GET");
        const canVerify =
          supportsProbe &&
          consoleStepsComplete &&
          result?.credentialStatus === "configured" &&
          (!isAkash || akash?.readOnlyProbeEnabled === true);
        const eligible =
          canVerify &&
          result.current === "purchase_enabled" &&
          result.purchaseEnabled &&
          (!isAkash || akash?.setupActionsEnabled === true) &&
          freshPrices.length > 0;
        const evidenceRows = result?.evidence.filter((item) => {
          if (item.state === "purchase_enabled") return eligible;
          if (item.verified && item.id.startsWith("price:")) {
            return freshPrices.some((price) => item.id === `price:${price.region}:${price.size}`);
          }
          return true;
        });
        return (
          <section
            key={provider.id}
            className="min-w-0 [overflow-wrap:anywhere] rounded-xl border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900"
          >
            <h2 className="text-lg font-semibold">{provider.name}</h2>
            {result && (
              <p className="mt-1 text-sm">
                {t(labels.readiness)}:{" "}
                <strong>
                  {result.current === "purchase_enabled"
                    ? t(eligible ? labels.eligible : labels.blocked)
                    : result.current.replace(/_/g, " ")}
                </strong>
              </p>
            )}
            {result && result.current !== "purchase_enabled" && (
              <p role="status" className="mt-2 font-medium">
                {t(labels.blocked)}
              </p>
            )}
            {!!evidenceRows?.length && (
              <section
                aria-label={t(strings.providerSetup.evidenceHeading)}
                className="mt-3 rounded-md border border-slate-200 p-3 text-sm dark:border-slate-700"
              >
                <h3 className="font-medium">{t(strings.providerSetup.evidenceHeading)}</h3>
                <ul className="mt-2 space-y-2">
                  {evidenceRows.map((evidence) => (
                    <li key={evidence.id}>
                      <p>
                        <strong>
                          {evidence.verified
                            ? t(strings.providerSetup.verified)
                            : t(strings.providerSetup.unverified)}{" "}
                          · {evidence.state.replace(/_/g, " ")}
                        </strong>{" "}
                        ({evidence.id})
                      </p>
                      <p>{evidence.detail || t(strings.providerSetup.unverified)}</p>
                      {evidence.checkedAt && (
                        <p className="text-slate-600 dark:text-slate-300">
                          {t(strings.providerSetup.checkedAt)}: {timestamp(evidence.checkedAt)}
                        </p>
                      )}
                      {evidence.sourceUrl && (
                        <p>
                          {t(strings.providerSetup.evidenceSource)}:{" "}
                          <a className="underline" href={evidence.sourceUrl} target="_blank" rel="noreferrer">
                            {evidence.sourceUrl}
                          </a>
                        </p>
                      )}
                    </li>
                  ))}
                </ul>
              </section>
            )}
            {result && akash && (
              <dl
                className="mt-3 grid gap-2 rounded-md border border-amber-200 bg-amber-50 p-3 text-sm dark:border-amber-900 dark:bg-amber-950/30"
                data-testid="akash-readiness"
              >
                <div>
                  <dt className="inline font-medium">{t(strings.providerSetup.akash.network)} </dt>
                  <dd className="inline">{akash.network || t(strings.providerSetup.akash.notReported)}</dd>
                </div>
                <div>
                  <dt className="inline font-medium">{t(strings.providerSetup.akash.effectMode)} </dt>
                  <dd className="inline">{akash.effectMode || t(strings.providerSetup.akash.notReported)}</dd>
                </div>
                <div>
                  <dt className="inline font-medium">{t(strings.providerSetup.akash.signerStatus)} </dt>
                  <dd className="inline">
                    {akash.signerStatus === "verified"
                      ? t(strings.providerSetup.akash.signerVerified)
                      : akash.signerStatus === "unverified"
                        ? t(strings.providerSetup.akash.signerUnverified)
                        : akash.signerStatus === "unreported"
                          ? t(strings.providerSetup.akash.signerUnverified)
                          : akash.signerStatus}
                  </dd>
                </div>
                <div>
                  <dt className="inline font-medium">{t(strings.providerSetup.akash.priceStatus)} </dt>
                  <dd className="inline">
                    {akash.priceStatus === "fresh_sourced" && freshPrices.length > 0
                      ? t(strings.providerSetup.akash.priceFresh)
                      : akash.priceStatus === "stale_or_invalid"
                        ? t(strings.providerSetup.akash.priceStale)
                        : akash.priceStatus === "no_fact" || akash.priceStatus === "fresh_sourced"
                          ? t(strings.providerSetup.akash.priceMissing)
                          : akash.priceStatus}
                  </dd>
                </div>
                <div>
                  <dt className="inline font-medium">{t(strings.providerSetup.akash.blockedReason)} </dt>
                  <dd className="inline">
                    {akash.blockedReason || t(strings.providerSetup.akash.blockedReasonMissing)}
                  </dd>
                </div>
                {!akash.setupActionsEnabled && (
                  <p className="font-medium">{t(strings.providerSetup.akash.actionsDisabled)}</p>
                )}
              </dl>
            )}
            {!isAkash && (
              <details className="mt-3 text-sm">
                <summary className="cursor-pointer font-medium">{t(labels.billing)}</summary>
                <ul className="list-disc ps-5">
                  {Object.entries(provider.billingFacts)
                    .filter(([key]) => key !== "source")
                    .map(([key, value]) => (
                      <li key={key}>
                        {key.replace(/_/g, " ")}: {value}
                      </li>
                    ))}
                </ul>
                {provider.billingFacts.source && (
                  <a className="underline" href={provider.billingFacts.source} target="_blank" rel="noreferrer">
                    {t(labels.billingSource)}
                  </a>
                )}
              </details>
            )}
            {provider.offers.length > 0 && (
              <div className="mt-3 text-sm">
                <strong>{t(labels.offers)}</strong>
                {provider.offers.map((offer) => (
                  <p key={offer.id}>
                    {offer.label} · {offer.cpu} · {offer.memory}
                    {offer.regions.length ? ` · ${offer.regions.join(", ")}` : ""}
                  </p>
                ))}
              </div>
            )}
            {result && (
              <>
                <ol className="my-4 list-decimal space-y-4 ps-5">
                  {provider.consoleSteps.map((step) => {
                    const state = result.evidence.find((e) => e.id === `console:${step.id}`);
                    const active = result.activeStep === step.id;
                    return (
                      <li key={step.id}>
                        <h3 className="font-medium">{step.title}</h3>
                        <p className="text-sm text-slate-600 dark:text-slate-300">{step.instructions}</p>
                        <a
                          className="text-sm underline"
                          href={step.url}
                          target={isAkash ? undefined : "_blank"}
                          rel={isAkash ? undefined : "noreferrer"}
                        >
                          {isAkash ? t(strings.providerSetup.akash.secureEntryAction) : t(labels.website)}
                        </a>
                        <p className="mt-1 text-sm">
                          {state?.verified
                            ? t(strings.providerSetup.verified)
                            : active
                              ? t(strings.providerSetup.waitingDecision)
                              : t(strings.providerSetup.unverified)}
                        </p>
                        {step.id === "token" && (
                          <p className="mt-1">
                            <a className="text-sm underline" href={onboardingURL}>
                              {t(labels.token)}
                            </a>
                          </p>
                        )}
                        {!state?.verified && (
                          <RclButton
                            type="button"
                            disabled={working[`${provider.id}:${step.id}`]}
                            className="mt-2 rounded-md border px-3 py-1.5 text-sm disabled:opacity-60"
                            onClick={() => void beginStep(provider.id, step.id)}
                          >
                            {working[`${provider.id}:${step.id}`]
                              ? t(labels.sending)
                              : active
                                ? t(labels.resend)
                                : t(labels.ask)}
                          </RclButton>
                        )}
                        <p className="mt-1 text-sm text-slate-600 dark:text-slate-300">{step.decision}</p>
                      </li>
                    );
                  })}
                </ol>
                {isAkash && (
                  <div
                    className="mt-4 rounded-md border border-slate-200 p-3 text-sm"
                    data-testid="akash-wallet-entry"
                  >
                    <p>
                      <strong>{t(strings.providerSetup.akash.walletDescriptor)}:</strong>{" "}
                      {provider.billingFacts.credential_reference ||
                        `${provider.credentialLogicalId}/${provider.credentialField}`}
                    </p>
                    <p>
                      {t(strings.providerSetup.akash.walletEntryStatus)}:{" "}
                      {result.credentialStatus || t(labels.unverified)}
                    </p>
                    <p>{t(strings.providerSetup.akash.walletIdentifierCaveat)}</p>
                    <a className="mt-2 inline-block underline" href={onboardingURL}>
                      {t(strings.providerSetup.akash.secureEntryAction)}
                    </a>
                    <p className="mt-3">
                      <strong>{t(strings.providerSetup.akash.marketApiKey)}:</strong>{" "}
                      {provider.billingFacts.market_source_credential_reference}
                    </p>
                    <p>
                      {t(strings.providerSetup.akash.marketApiKeyStatus)}:{" "}
                      {result.marketSourceCredentialStatus || t(labels.unverified)}
                    </p>
                    <p>{t(strings.providerSetup.akash.marketApiKeyCaveat)}</p>
                    <p>
                      {t(strings.providerSetup.akash.marketApiKeyNextStep)}{" "}
                      <a className="underline" href={provider.consoleUrl} target="_blank" rel="noreferrer">
                        {t(strings.providerSetup.akash.akashConsole)}
                      </a>
                    </p>
                  </div>
                )}
                {!isAkash && (
                  <>
                    <p className="text-sm">
                      <strong>{t(labels.credential)}</strong> {provider.credentialLabel} (
                      {provider.credentialField})
                    </p>
                    <p className="text-sm">
                      <strong>{t(labels.scopes)}</strong> {provider.credentialScopes.join(", ")}
                    </p>
                    <p className="text-sm">
                      {t(labels.credentialStatus)} {result.credentialStatus || t(labels.unverified)} ·{" "}
                      <a className="underline" href={onboardingURL}>
                        {t(labels.onboarding)}
                      </a>
                    </p>
                  </>
                )}
                <div className="mt-4 flex flex-wrap gap-2">
                  {!offer?.id || !supportsProbe ? (
                    <p>{t(labels.akash.noOffer)}</p>
                  ) : offer.regions.length ? (
                    offer.regions.map((region) => (
                      <RclButton
                        type="button"
                        key={region}
                        disabled={working[`verify:${provider.id}`] || !canVerify}
                        className="rounded-md bg-blue-700 px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
                        onClick={() => void verify(provider.id, region, offer.id)}
                      >
                        {t(labels.verify, { size: offer.id, region })}
                      </RclButton>
                    ))
                  ) : isAkash ? (
                    <p className="text-sm text-slate-600 dark:text-slate-300">
                      {t(strings.providerSetup.akash.noOffer)}
                    </p>
                  ) : (
                    <>
                      <label htmlFor={`region-${provider.id}`} className="flex items-center gap-2 text-sm">
                        {t(labels.region)}{" "}
                        <RclInput
                          id={`region-${provider.id}`}
                          className="rounded border px-2 py-1 text-slate-900"
                          value={regions[provider.id] ?? ""}
                          onChange={(event) =>
                            setRegions((old) => ({ ...old, [provider.id]: event.target.value.trim() }))
                          }
                          placeholder={t(labels.placeholder)}
                        />
                      </label>
                      <RclButton
                        type="button"
                        disabled={working[`verify:${provider.id}`] || !regions[provider.id] || !canVerify}
                        className="rounded-md bg-blue-700 px-4 py-2 text-sm font-medium text-white disabled:opacity-60"
                        onClick={() => void verify(provider.id, regions[provider.id] ?? "", offer.id)}
                      >
                        {t(labels.verifySelected, { size: offer.id })}
                      </RclButton>
                    </>
                  )}
                </div>
              </>
            )}
            {!result && provider.id in readiness && <p role="status">{t(strings.providerSetup.unavailable)}</p>}
            {errors[provider.id] && (
              <p role="alert" className="mt-2 text-sm text-red-700">
                {t(errors[provider.id] ?? labels.unavailable)}
              </p>
            )}
            {result && isAkash && !result.prices.length && (
              <p className="mt-4 text-sm" data-testid="akash-no-price">
                {t(strings.providerSetup.akash.noPriceFact)}
              </p>
            )}
            {result?.prices.map((price) => {
              const fresh = freshPrices.includes(price);
              const expired = milliseconds(price.expiresAt) <= now;
              return (
                <div
                  key={`${price.offerId}:${price.region}:${price.size}`}
                  className="mt-4 rounded-md bg-slate-50 p-3 text-sm dark:bg-slate-800"
                >
                  <strong>{t(fresh ? labels.fresh : expired ? labels.expired : labels.invalid)}</strong>
                  {fresh && (
                    <>
                      <p>
                        {t(labels.monthly, {
                          amount: minor(price.serverMinorPerMonth + price.ipv4MinorPerMonth),
                          currency: price.currency,
                        })}
                      </p>
                      <p>
                        {t(labels.details, {
                          size: price.size,
                          region: price.region,
                          amount: minor(price.ipv4MinorPerMonth),
                          currency: price.currency,
                          observed: timestamp(price.observedAt),
                          expires: timestamp(price.expiresAt),
                        })}
                      </p>
                    </>
                  )}
                  <p>
                    {t(labels.evidenceSource)}:{" "}
                    {price.sourceUrl.startsWith("https://") && (
                      <a className="underline" href={price.sourceUrl} target="_blank" rel="noreferrer">
                        {price.sourceUrl}
                      </a>
                    )}{" "}
                    · {price.sourceVersion}
                  </p>
                </div>
              );
            })}
            <p className="mt-3 text-sm">{t(strings.providerSetup.spendGate)}</p>
          </section>
        );
      })}
      {!loading && !errors.catalogue && !providers.some((provider) => provider.id === "akash") && (
        <section
          className="min-w-0 [overflow-wrap:anywhere] rounded-xl border border-slate-200 bg-white p-5 shadow-sm dark:border-slate-700 dark:bg-slate-900"
          data-testid="akash-not-listed"
        >
          <h2 className="text-lg font-semibold">{t(strings.providerSetup.akash.title)}</h2>
          <p className="mt-2 text-sm">{t(strings.providerSetup.akash.descriptorMissing)}</p>
          <p className="mt-2 text-sm font-medium">{t(strings.providerSetup.akash.noActions)}</p>
        </section>
      )}
    </main>
  );
}
