import type { Workload } from "@vrooli/proto-types/compute-manager/v1/setup/setup_pb";
import { SpendReceipt, type Receipt, hasPriceEvidence, minor, formatTimestamp, isTerminal } from "../components/SpendReceipt";
import { Code, ConnectError } from "@connectrpc/connect";
import { useEffect, useRef, useState, type SubmitEvent } from "react";
import { ArrowRight, Clock3, Cloud, Server, Wallet } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Select } from "@vrooli/react-component-library/Select/2";

import { fetchSpendReceipt, previewInstance, requestInstance, type CapacitySelection } from "../api/compute";
import { fetchProviderCatalogue } from "../api/provider-catalogue";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { milliseconds } from "../features/provider-setup/priceEvidence";
import { useTranslation } from "../i18n";
import { compareJobSize, jobRequirements } from "./jobRequirements";
import "./capacity.css";

const REQUEST_KEY_STORAGE = "compute-manager.pending-spend-request";
const copy = strings.pages.request;
type ProviderCatalogue = Awaited<ReturnType<typeof fetchProviderCatalogue>>;
type Quote = Awaited<ReturnType<typeof previewInstance>>;
type Review = { selection: CapacitySelection; quote: Quote; reviewedAt: number };

function matches({ selection, quote }: Review) {
  return (
    selection.provider === quote.provider &&
    selection.region === quote.region &&
    selection.size === quote.size &&
    selection.image === quote.image &&
    selection.lifetimeSeconds === quote.lifetimeSeconds
  );
}

function current({ quote }: Review) {
  return (
    milliseconds(quote.observedAt) > 0 &&
    milliseconds(quote.observedAt) <= Date.now() &&
    milliseconds(quote.expiresAt) > Date.now()
  );
}

function verified(review: Review) {
  return matches(review) && current(review) && hasPriceEvidence(review.quote);
}

function withinLimit(quote: Quote) {
  return quote.withinCap && quote.capMonthlyMinor > 0n && quote.totalMinorPerMonth <= quote.capMonthlyMinor;
}

function canOrder(review: Review) {
  return (
    verified(review) && !!review.quote.reviewDigest.trim() && withinLimit(review.quote) && review.quote.purchaseReady
  );
}

export function RequestCapacityPage() {
  const { t } = useTranslation();
  const [pilot, setPilot] = useState<Workload>();
  const [job, setJob] = useState(() => jobRequirements(window.location.hash));
  const [catalogue, setCatalogue] = useState<ProviderCatalogue>();
  const [catalogueError, setCatalogueError] = useState(false);
  const [provider, setProvider] = useState("");
  const [region, setRegion] = useState("");
  const [size, setSize] = useState("");
  const [image, setImage] = useState("ubuntu-24.04");
  const [lifetime, setLifetime] = useState("3600");
  const [custom, setCustom] = useState(false);
  const [review, setReview] = useState<Review>();
  const [checking, setChecking] = useState(false);
  const [error, setError] = useState("");
  const [storedKey] = useState(() => {
    try {
      return sessionStorage.getItem(REQUEST_KEY_STORAGE) ?? "";
    } catch {
      return undefined;
    }
  });
  const [requestKey, setRequestKey] = useState(storedKey ?? "");
  const [finding, setFinding] = useState(false);
  const [reference, setReference] = useState("");
  const [receipt, setReceipt] = useState<Receipt>();
  const [loading, setLoading] = useState(!!requestKey);
  const [completed, setCompleted] = useState(false);
  const heading = useRef<HTMLHeadingElement>(null);
  const sent = useRef(false);

  function chooseProvider(id: string, data: ProviderCatalogue | undefined) {
    const offer = data?.providers.find((item) => item.id === id)?.offers[0];
    const fact = data?.readiness[id]?.prices[0];
    setProvider(id);
    setSize(offer?.id ?? fact?.size ?? "");
    setRegion(
      offer?.regions[0] ??
        data?.readiness[id]?.prices.find((item) => item.size === (offer?.id ?? fact?.size))?.region ??
        "",
    );
  }

  useEffect(() => {
    let active = true;
    void fetchProviderCatalogue()
      .then((result) => {
        if (!active) return;
        setCatalogue(result);
        const first = result.providers.find((item) => supported(item.id)) ?? result.providers[0];
        if (first) chooseProvider(first.id, result);
      })
      .catch(() => {
        if (active) setCatalogueError(true);
      });
    return () => {
      active = false;
    };
  }, []);

  async function reload(key: string, lookup = false) {
    if (!key || (lookup && (checking || loading || requestKey))) return;
    setError("");
    setLoading(true);
    try {
      const result = await fetchSpendReceipt(key);
      if (result.receipt?.idempotencyKey !== key) {
        setReceipt(undefined);
        setError(t(copy.lookupFailed));
        return;
      }
      setReceipt(result.receipt);
      if (lookup) {
        setRequestKey(key);
        setFinding(false);
        setReference("");
        heading.current?.focus();
      }
    } catch {
      // An earlier decision cannot prove the current state.
      if (lookup || receipt) setError(t(copy.lookupFailed));
      setReceipt(undefined);
    } finally {
      setLoading(false);
    }
  }

  const restoredKey = useRef(requestKey);
  useEffect(() => {
    if (restoredKey.current) void reload(restoredKey.current);
    restoredKey.current = "";
  }, []);

  useEffect(() => {
    if (!review) return;
    let timer: number;
    function checkExpiry(value: Review) {
      if (current(value)) {
        const remaining = milliseconds(value.quote.expiresAt) - Date.now();
        timer = window.setTimeout(() => checkExpiry(value), Math.min(Math.ceil(remaining), 2147483647));
        return;
      }
      setReview(undefined);
      setError(t(copy.expiredReview));
    }
    checkExpiry(review);
    return () => window.clearTimeout(timer);
  }, [review, t]);

  const selected = catalogue?.providers.find((item) => item.id === provider);
  const prices = catalogue?.readiness[provider]?.prices ?? [];
  const offers = selected?.offers ?? [];
  const offer = offers.find(item => item.id === size);
  const sizes = [...new Set([...offers.map((item) => item.id), ...prices.map((item) => item.size)])];
  const regionsFor = (id: string) => [
    ...new Set([
      ...(offers.find((item) => item.id === id)?.regions ?? []),
      ...prices.filter((item) => item.size === id).map((item) => item.region),
    ]),
  ];
  const regions = regionsFor(size);
  const available =
    !!selected &&
    supported(provider) &&
    sizes.includes(size) &&
    !!size.trim() &&
    regions.includes(region) &&
    !!region.trim() &&
    !!image.trim();

  async function preview(event: SubmitEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!/^[0-9]+$/.test(lifetime) || Number(lifetime) <= 0 || !Number.isSafeInteger(Number(lifetime))) {
      setError(t(copy.validation));
      return;
    }
    if (!available || checking || requestKey) return;
    setChecking(true);
    setError("");
    try {
      const selection = {
        provider,
        region,
        size,
        image: image.trim(),
        lifetimeSeconds: BigInt(lifetime),
        idempotencyKey: `ui-${crypto.randomUUID()}`,
      };
      const quote = await previewInstance(selection);
      const next = { selection, quote, reviewedAt: Date.now() };
      if (verified(next)) {
        setReview(next);
        heading.current?.focus();
      } else setError((matches(next) && quote.unavailableReason) || t(copy.unavailable));
    } catch {
      setError(t(copy.unavailable));
    } finally {
      setChecking(false);
    }
  }

  const sizing = job && compareJobSize(job, offer);
  const tooShort = !!job && job.minutes * 60 > Number(review?.quote.lifetimeSeconds ?? lifetime);
  const suggestion = offer?.workloads?.find(item => item.scenario === "device-control" && item.offerId === "website-verification");
  const pilotMismatch = !!pilot && (!suggestion || sizing !== "within-advertised-size"
    || image !== pilot.image || Number(review?.quote.lifetimeSeconds ?? lifetime) !== pilot.leaseSeconds);
  const mismatch = sizing === "short" || tooShort || pilotMismatch;

  async function confirm() {
    if (storedKey === undefined || !review || sent.current || requestKey || mismatch || !canOrder(review)) return;
    const { selection, quote } = review;
    const key = selection.idempotencyKey;
    try {
      sessionStorage.setItem(REQUEST_KEY_STORAGE, key);
    } catch {
      setError(t(copy.storageError));
      return;
    }
    sent.current = true;
    setLoading(true);
    setRequestKey(key);
    setReview(undefined);
    setError("");
    heading.current?.focus();
    try {
      await requestInstance({ ...selection, reviewDigest: quote.reviewDigest });
      setCompleted(true);
    } catch (failure) {
      // RequestInstance reserves Aborted for a review rejected before any provider intent.
      if (failure instanceof ConnectError && failure.code === Code.Aborted) {
        startAnother();
        setLoading(false);
        setError(t(copy.expiredReview));
        return;
      }
      // A lost response can still have a durable decision. Recover by key.
    }
    await reload(key);
  }

  function startAnother() {
    setError("");
    if (sent.current || storedKey === requestKey) {
      try {
        sessionStorage.removeItem(REQUEST_KEY_STORAGE);
      } catch {
        setError(t(copy.storageUnavailable));
        return;
      }
    }
    sent.current = false;
    setRequestKey("");
    setReceipt(undefined);
    setCompleted(false);
  }

  const terminal = receipt && isTerminal(receipt);
  const success = receipt ? receipt.requestState === "fulfilled" : completed;
  const quote = review?.quote;
  const requirements = job && (
    <aside className="capacity-job">
      <b>{t(pilot ? copy.websiteTitle : copy.jobTitle)}</b>
      <div dir="auto">
        {t(copy.jobAmounts, { cores: job.cores, ram: job.ram })}
        {job.vram > 0 && <bdi> · {job.vram} MiB VRAM</bdi>}
        {job.minutes > 0 && <> · {t(copy.jobTime, { minutes: job.minutes })}</>}
      </div>
      {pilot ? (
        <>
          <p>{t(copy.websiteDetails, { seconds: pilot.executionSeconds, drain: pilot.drainSeconds })}</p>
          <p role={pilotMismatch ? "alert" : undefined}>{t(copy.websiteLease, { image: pilot.image, minutes: pilot.leaseSeconds / 60 })}</p>
        </>
      ) : <p>{t(copy.jobCheck)}</p>}
      {sizing === "short" && <p role="alert">{t(copy.jobSmall)}</p>}
      {sizing === "unknown" && <p role="status">{t(copy.jobUnknown)}</p>}
      {job.vram > 0 && <p role="alert">{t(copy.jobGpu)}</p>}
      {!review && <Button type="button" variant="outline" disabled={checking} onClick={() => {
        window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search);
        setPilot(undefined);
        setJob(undefined);
        heading.current?.focus();
      }}>{t(copy.removeJob)}</Button>}
    </aside>
  );
  const shortRental = tooShort
    && <p role="alert">{t(copy.jobShort)}</p>;
  const providers = [
    ...(catalogue?.providers.map((item) => ({ value: item.id, label: item.name })) ?? []),
    { value: "adopted-vps", label: t(copy.adopt) },
  ];
  const options = (values: string[]) => values.map((value) => ({ value, label: value }));

  return (
    <section data-testid={selectors.pages.request} aria-labelledby="request-heading" className="capacity">
      <header>
        <strong>{t(copy.billing)}</strong>
        <h1 id="request-heading" ref={heading} tabIndex={-1}>
          {t(requestKey ? copy.receiptHeading : review ? copy.review : copy.title)}
        </h1>
        <p>{t(requestKey ? copy.saveReference : copy.description)}</p>
      </header>
      {storedKey === undefined && <p role="alert">{t(copy.storageUnavailable)}</p>}
      {!requestKey && !review && (
        <div className="capacity-lookup">
          <Button variant="outline" disabled={checking || loading} aria-expanded={finding}
            onClick={() => { setFinding(!finding); setError(""); }}>
            {t(copy.findRequest)}
          </Button>
          {finding && (
            <form className="capacity-panel" onSubmit={(event) => {
              event.preventDefault();
              void reload(reference.trim(), true);
            }}>
              <p id="lookup-help">{t(copy.lookupHelp)}</p>
              <label htmlFor="lookup-reference">{t(copy.receiptKey)}</label>
              <Input id="lookup-reference" aria-describedby="lookup-help" value={reference}
                autoComplete="off" dir="ltr" disabled={loading}
                onChange={(event) => { setReference(event.target.value); setError(""); }} />
              <Button type="submit" className="capacity-action" disabled={loading || !reference.trim()}>
                {t(loading ? copy.lookingUp : copy.lookup)}
              </Button>
            </form>
          )}
        </div>
      )}
      {requestKey ? (
        <div className="capacity-panel" data-testid={selectors.pages.requestStatus} aria-live="polite">
          {loading ? (
            <>
              <p role="status">{t(sent.current && !receipt && !completed ? copy.submitting : copy.lookingUp)}</p>
              <p>{t(copy.receiptKey)}: <code dir="ltr">{requestKey}</code></p>
            </>
          ) : (
            <>
              {success ? (
                <p role="status">
                  {t(copy.success)} {receipt?.instanceId && ![".", ".."].includes(receipt.instanceId)
                    ? <a href={`./instances/${encodeURIComponent(receipt.instanceId)}`}>{t(strings.pages.instance.title)}</a>
                    : <a href="./">{t(strings.pages.dashboard.inventoryTitle)}</a>}
                </p>
              ) : (
                terminal && <p role="alert">{t(copy.error)}</p>
              )}
              {receipt ? (
                <SpendReceipt receipt={receipt} />
              ) : (
                <p>
                  {t(copy.receiptMissing)} <code>{requestKey}</code>
                </p>
              )}
              {terminal ? (
                <Button onClick={startAnother}>{t(copy.newRequest)}</Button>
              ) : (
                <Button className="capacity-action" onClick={() => void reload(requestKey)}>{t(copy.retryReceipt)}</Button>
              )}
            </>
          )}
        </div>
      ) : review && quote ? (
        <>
          <article className="capacity-panel" data-testid="catalogue-admission">
            {requirements}
            {shortRental}
            <div className="capacity-row">
              <Server />
              <div>
                <b>
                  {selected?.name} · {quote.size} · {quote.region}
                </b>
                <p>
                  {quote.image} ·{" "}
                  {quote.lifetimeSeconds % 3600n === 0n
                    ? t(copy.hours, { hours: Number(quote.lifetimeSeconds / 3600n) })
                    : t(copy.lifetime) + " " + quote.lifetimeSeconds.toString()}
                </p>
              </div>
            </div>
            <div className="capacity-row">
              <Wallet />
              <div>
                <p>
                  {t(copy.monthly)} · {quote.taxBasis}
                </p>
                <b className="capacity-price">{minor(quote.totalMinorPerMonth, quote.currency)}</b>
              </div>
            </div>
            <dl>
              {quote.payerReference && <><dt>{t(copy.payerReference)}</dt><dd><bdi className="font-mono">{quote.payerReference}</bdi></dd></>}
              <dt>{t(copy.serverCost)}</dt>
              <dd>{minor(quote.serverMinorPerMonth, quote.currency)}</dd>
              <dt>{t(copy.ipv4Cost)}</dt>
              <dd>{minor(quote.ipv4MinorPerMonth, quote.currency)}</dd>
              <dt>{t(copy.cap)}</dt>
              <dd>{minor(quote.capMonthlyMinor, quote.currency)}</dd>
              <dt>{t(copy.quotaHold)}</dt>
              <dd><bdi>{((quote.lifetimeSeconds + 59n) / 60n).toLocaleString()}</bdi></dd>
            </dl>
            <p>{t(copy.cleanupEstimate)} · <bdi>{new Date(review.reviewedAt + Number(quote.lifetimeSeconds) * 1000)
              .toLocaleString(undefined, { dateStyle: "medium", timeStyle: "long" })}</bdi></p>
            <p>{t(copy.durationPrice)}</p>
            <p>{t(copy.monthlyNote)}</p>
            <details>
              <summary>
                {t(copy.source)} · {quote.offerId}
              </summary>
              <a href={quote.sourceUrl} target="_blank" rel="noreferrer">
                {quote.sourceVersion}
              </a>
              <p>
                {t(copy.observed)} · {formatTimestamp(quote.observedAt)}
              </p>
            </details>
            <p>
              {t(copy.expires)} · {formatTimestamp(quote.expiresAt)}
            </p>
            {mismatch && <p role="alert">{t(copy.jobMismatch)}</p>}
            {!canOrder(review) && (
              <p role="alert">{quote.unavailableReason || t(withinLimit(quote) ? copy.blocked : copy.overCap)}</p>
            )}
          </article>
          <footer>
            <Button
              variant="outline"
              className={mismatch ? "capacity-action" : undefined}
              onClick={() => {
                setReview(undefined);
                setError("");
                heading.current?.focus();
              }}
            >
              {t(copy.edit)}
            </Button>
            <Button
              className="capacity-action"
              data-testid={selectors.pages.requestSubmit}
              disabled={storedKey === undefined || mismatch || !canOrder(review)}
              onClick={() => void confirm()}
            >
              {t(copy.submit)}
            </Button>
          </footer>
        </>
      ) : finding ? null : (
        <form
          data-testid={selectors.pages.requestForm}
          onSubmit={(event) => void preview(event)}
          noValidate
          onChange={() => setError("")}
        >
          <fieldset className="capacity-panel" disabled={checking}>
            <div className="capacity-row">
              <Cloud />
              <label htmlFor="request-provider">
                {t(copy.provider)}
                <Select
                  id="request-provider"
                  options={providers}
                  value={provider}
                  onValueChange={(id) => chooseProvider(id, catalogue)}
                  disabled={!catalogue}
                />
              </label>
            </div>
            {catalogueError && <p role="alert">{t(copy.catalogueError)}</p>}
            {provider === "adopted-vps" ? (
              <p data-testid="adopted-source">{t(copy.adoptHelp)}</p>
            ) : (
              <>
                <div className="capacity-row">
                  <Server />
                  <b>{t(copy.machine)}</b>
                </div>
                {!job && suggestion && (
                  <Button type="button" variant="outline" disabled={checking} onClick={() => {
                    setPilot(suggestion);
                    setJob({ cores: suggestion.cpuMillis / 1000, ram: suggestion.memoryMib, minutes: suggestion.leaseSeconds / 60, vram: 0 });
                  }}>{t(copy.compareWebsite)}</Button>
                )}
                {requirements}
                <div className="capacity-fields">
                  <label htmlFor="request-size">
                    {t(copy.size)}
                    <Select
                      id="request-size"
                      options={options(sizes)}
                      value={size}
                      onValueChange={(id) => {
                        setSize(id);
                        setRegion(regionsFor(id)[0] ?? "");
                      }}
                      disabled={!sizes.length}
                    />
                  </label>
                  <label htmlFor="request-region">
                    {t(copy.region)}
                    <Select
                      id="request-region"
                      options={options(regions)}
                      value={region}
                      onValueChange={setRegion}
                      disabled={!regions.length}
                    />
                  </label>
                  <label htmlFor="request-image">
                    {t(copy.image)}
                    <Input id="request-image" value={image} onChange={(event) => setImage(event.target.value)} />
                  </label>
                </div>
                {(offer?.cpu || offer?.memory) && (
                  <p aria-live="polite"><bdi>{[size, offer.cpu, offer.memory].filter(Boolean).join(" · ")}</bdi></p>
                )}
                <div className="capacity-row">
                  <Clock3 />
                  <b>{t(copy.duration)}</b>
                </div>
                <div className="capacity-terms" role="group" aria-label={t(copy.duration)}>
                  {[1, 2, 4].map((hours) => (
                    <Button
                      key={hours}
                      type="button"
                      aria-pressed={!custom && lifetime === String(hours * 3600)}
                      onClick={() => {
                        setCustom(false);
                        setLifetime(String(hours * 3600));
                        setError("");
                      }}
                    >
                      {t(copy.hours, { hours })}
                    </Button>
                  ))}
                  <Button type="button" aria-pressed={custom} onClick={() => setCustom(true)}>
                    {t(copy.custom)}
                  </Button>
                </div>
                {shortRental}
                {custom && (
                  <label htmlFor="request-lifetime">
                    {t(copy.lifetime)}
                    <Input
                      id="request-lifetime"
                      type="text"
                      inputMode="numeric"
                      value={lifetime}
                      onChange={(event) => setLifetime(event.target.value)}
                    />
                  </label>
                )}
                {selected && !supported(provider) ? (
                  <p role="status">
                    {t(copy.blocked)} {selected.billingFacts.blocked_reason}
                  </p>
                ) : (
                  <p data-testid="cost-estimate">{t(copy.estimate)}</p>
                )}
              </>
            )}
          </fieldset>
          <footer>
            <a href="/adopt">{t(copy.adopt)}</a>
            {provider !== "adopted-vps" && (
              <Button
                className="capacity-action"
                data-testid="preview-instance"
                type="submit"
                disabled={!available || checking}
              >
                <span className="capacity-direction">
                  {t(checking ? copy.previewing : copy.preview)}
                  <ArrowRight size={17} />
                </span>
              </Button>
            )}
          </footer>
        </form>
      )}
      {error && <p role="alert">{error}</p>}
    </section>
  );
}

function supported(provider: string) {
  return provider === "hetzner" || provider === "digitalocean";
}
