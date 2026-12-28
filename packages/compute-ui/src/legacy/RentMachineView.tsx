import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { ArrowRight, Check, Clock3, RefreshCw, Server, Wallet } from 'lucide-react';
import type { ComputeCatalogue, ComputeClient, ComputeInstance, ComputeProvider, ComputeQuote, ComputeSelection, ComputeSpendReceipt, ProviderOffer, RentalDemand } from './types.js';
import { errorText, formatMoney, formatTimestamp, isTerminalReceipt, quoteCurrent } from './format.js';

interface RentMachineViewProps {
  compute: ComputeClient;
  demand?: RentalDemand;
  pendingOrderStorageKey?: string;
  onOpenInstance: (id: string) => void;
  onOrdered?: () => void;
  onRefresh?: () => void;
  onTitleChange?: (title: string) => void;
}

interface Review {
  selection: ComputeSelection;
  quote: ComputeQuote;
  reviewedAt: number;
}

const KEEP_HOURS = [1, 3, 6, 12, 24, 48, 72, 168];
const IMAGE = 'ubuntu-24.04';

function newKey(prefix: string): string {
  const random = globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2);
  return `${prefix}-${random}`;
}

function sameSelection(selection: ComputeSelection, quote: ComputeQuote): boolean {
  return selection.provider === quote.provider && selection.region === quote.region &&
    selection.size === quote.size && selection.image === quote.image &&
    selection.lifetime_seconds === quote.lifetime_seconds;
}

function regionsFor(provider: ComputeProvider | undefined, offer: ProviderOffer | undefined): string[] {
  if (!provider || !offer) return [];
  const offersRegions = offer.regions ?? [];
  if (offersRegions.length) return offersRegions;
  return [...new Set((provider.readiness?.prices ?? []).filter(price => price.size === offer.id || price.offer_id === offer.id).map(price => price.region))];
}

function priceFor(provider: ComputeProvider | undefined, offer: ProviderOffer | undefined, region: string) {
  if (!provider || !offer) return undefined;
  return provider.readiness?.prices.find(price =>
    (price.size === offer.id || price.offer_id === offer.id) && price.region === region &&
    price.currency && price.server_minor_per_month + price.ipv4_minor_per_month > 0 &&
    quoteCurrent(price.expires_at),
  );
}

function offerDetail(offer: ProviderOffer | undefined): string {
  if (!offer) return '';
  const cpu = offer.vcpu_count ? `${offer.vcpu_count} vCPU` : offer.cpu;
  const memory = offer.memory_gb ? `${offer.memory_gb} GB RAM` : offer.memory;
  return [cpu, memory, 'Linux'].filter(Boolean).join(' · ');
}

export function RentMachineView({ compute, demand, pendingOrderStorageKey, onOpenInstance, onOrdered, onRefresh, onTitleChange }: RentMachineViewProps) {
  const [catalogue, setCatalogue] = useState<ComputeCatalogue>();
  const [catalogueError, setCatalogueError] = useState<string>();
  const [loadingCatalogue, setLoadingCatalogue] = useState(false);
  const [providerId, setProviderId] = useState('');
  const [offerId, setOfferId] = useState('');
  const [region, setRegion] = useState('');
  const [hours, setHours] = useState(6);
  const [review, setReview] = useState<Review>();
  const [reviewing, setReviewing] = useState(false);
  const [confirming, setConfirming] = useState(false);
  const [error, setError] = useState<string>();
  const [orderKey, setOrderKey] = useState('');
  const [receipt, setReceipt] = useState<ComputeSpendReceipt>();
  const [readingReceipt, setReadingReceipt] = useState(false);
  const [completed, setCompleted] = useState(false);
  const [receiptError, setReceiptError] = useState<string>();
  const [now, setNow] = useState(() => Date.now());
  const sent = useRef(false);

  const loadCatalogue = useCallback(async (signal?: AbortSignal) => {
    setLoadingCatalogue(true);
    setCatalogueError(undefined);
    try {
      const next = await compute.providers(signal);
      if (signal?.aborted) return;
      setCatalogue(next);
      const available = next.providers.filter(provider => provider.offers.length > 0);
      const nextProviderId = available.some(provider => provider.id === providerId) ? providerId : (available[0]?.id ?? '');
      const nextProvider = available.find(provider => provider.id === nextProviderId) ?? available[0];
      const nextOffers = nextProvider?.offers ?? [];
      const nextOfferId = nextOffers.some(offer => offer.id === offerId) ? offerId : (nextOffers[0]?.id ?? '');
      const nextOffer = nextOffers.find(offer => offer.id === nextOfferId) ?? nextOffers[0];
      const nextRegions = regionsFor(nextProvider, nextOffer);
      setProviderId(nextProviderId);
      setOfferId(nextOfferId);
      setRegion(current => (nextRegions.includes(current) ? current : (nextRegions[0] ?? '')));
    } catch (failure) {
      if (!signal?.aborted) setCatalogueError(errorText(failure, 'Rental prices are unavailable.'));
    } finally {
      if (!signal?.aborted) setLoadingCatalogue(false);
    }
  }, [compute]);

  useEffect(() => {
    const controller = new AbortController();
    void loadCatalogue(controller.signal);
    return () => { controller.abort(); };
  }, [loadCatalogue]);

  useEffect(() => {
    const selected = catalogue?.providers.find(provider => provider.id === providerId);
    const offers = selected?.offers ?? [];
    setOfferId(current => {
      if (offers.some(offer => offer.id === current)) return current;
      return offers[0]?.id ?? '';
    });
  }, [catalogue, providerId]);

  useEffect(() => {
    const selected = catalogue?.providers.find(provider => provider.id === providerId);
    const offer = selected?.offers.find(item => item.id === offerId);
    const regions = regionsFor(selected, offer);
    setRegion(current => (regions.includes(current) ? current : (regions[0] ?? '')));
  }, [catalogue, providerId, offerId]);

  useEffect(() => {
    const timer = window.setInterval(() => { setNow(Date.now()); }, 1_000);
    return () => { window.clearInterval(timer); };
  }, []);

  useEffect(() => {
    onTitleChange?.(orderKey ? 'Rental request' : review ? 'Review rental' : 'Rent a machine');
  }, [orderKey, review, onTitleChange]);

  const readReceipt = useCallback(async (key: string) => {
    if (!key) return;
    setReadingReceipt(true);
    setReceiptError(undefined);
    try {
      const next = await compute.spendReceipt(key);
      if (next.idempotency_key !== key) throw new Error('Receipt identity did not match this request.');
      setReceipt(next);
      if (next.request_state === 'fulfilled') setCompleted(true);
    } catch (failure) {
      setReceipt(undefined);
      setReceiptError(errorText(failure, 'No receipt is visible for this reference yet.'));
    } finally {
      setReadingReceipt(false);
    }
  }, [compute]);

  useEffect(() => {
    if (!pendingOrderStorageKey) return;
    let stored = '';
    try {
      stored = sessionStorage.getItem(pendingOrderStorageKey) ?? '';
    } catch {
      stored = '';
    }
    if (stored) {
      setOrderKey(stored);
      void readReceipt(stored);
    }
  }, [pendingOrderStorageKey, readReceipt]);

  const selectedProvider = catalogue?.providers.find(provider => provider.id === providerId);
  const offers = selectedProvider?.offers ?? [];
  const selectedOffer = offers.find(offer => offer.id === offerId);
  const regions = regionsFor(selectedProvider, selectedOffer);
  const price = priceFor(selectedProvider, selectedOffer, region);
  const lifetimeSeconds = hours * 3600;
  const demandShort = Boolean(demand && selectedOffer && (
    ((selectedOffer.vcpu_count ?? 0) > 0 && (selectedOffer.vcpu_count ?? 0) < demand.cores) ||
    ((selectedOffer.memory_gb ?? 0) > 0 && (selectedOffer.memory_gb ?? 0) < demand.memoryGb)
  ));
  const durationShort = Boolean(demand?.minutes && demand.minutes * 60 > lifetimeSeconds);

  async function preview(event?: React.FormEvent) {
    event?.preventDefault();
    if (!catalogue || reviewing || confirming || !selectedProvider || !selectedOffer || !region) return;
    if (!catalogue.provider_actions) {
      setError(catalogue.reason ?? 'Provider account actions are unavailable for this session.');
      return;
    }
    if (demandShort || durationShort) {
      setError(demandShort ? 'Choose a machine that covers the job requirements.' : 'Choose a longer rental duration.');
      return;
    }
    const selection: ComputeSelection = {
      provider: providerId, region, size: offerId, image: IMAGE,
      lifetime_seconds: lifetimeSeconds, idempotency_key: newKey('quote'),
    };
    setReviewing(true);
    setError(undefined);
    try {
      const quote = await compute.preview(selection);
      if (!sameSelection(selection, quote)) throw new Error('The provider quote did not match this selection.');
      setReview({ selection, quote, reviewedAt: Date.now() });
    } catch (failure) {
      setError(errorText(failure, 'A current price is unavailable for this selection.'));
    } finally {
      setReviewing(false);
    }
  }

  const quoteCurrentValue = review ? quoteCurrent(review.quote.expires_at, now) : false;
  const withinCap = review ? review.quote.within_cap && review.quote.cap_monthly_minor > 0 && review.quote.total_minor_per_month <= review.quote.cap_monthly_minor : false;
  const orderable = Boolean(review && quoteCurrentValue && withinCap && review.quote.purchase_ready && review.quote.review_digest.trim());

  const saveOrderKey = (key: string) => {
    if (!pendingOrderStorageKey) return;
    try { sessionStorage.setItem(pendingOrderStorageKey, key); } catch { /* storage is optional; keep the key in memory */ }
  };
  const clearOrderKey = () => {
    if (!pendingOrderStorageKey) return;
    try { sessionStorage.removeItem(pendingOrderStorageKey); } catch { /* ignore unavailable storage */ }
  };

  async function confirmOrder() {
    if (!review || !orderable || confirming || sent.current) return;
    const key = review.selection.idempotency_key;
    sent.current = true;
    setConfirming(true);
    setError(undefined);
    setOrderKey(key);
    saveOrderKey(key);
    setReceipt(undefined);
    setReceiptError(undefined);
    setCompleted(false);
    setReview(undefined);
    try {
      await compute.request({ ...review.selection, review_digest: review.quote.review_digest });
      setCompleted(true);
      onOrdered?.();
      onRefresh?.();
    } catch (failure) {
      // A lost reply can still have a durable decision. Resolve by the same key.
      setReceiptError(errorText(failure, 'Order status is unknown. Check the receipt before trying again.'));
    } finally {
      setConfirming(false);
    }
    await readReceipt(key);
  }

  function startOver() {
    if (receipt && !isTerminalReceipt(receipt)) return;
    sent.current = false;
    clearOrderKey();
    setOrderKey('');
    setReceipt(undefined);
    setReceiptError(undefined);
    setCompleted(false);
    setError(undefined);
    setReview(undefined);
    void loadCatalogue();
  }

  const providerOptions = (catalogue?.providers ?? []).filter(provider => provider.offers.length > 0);

  if (orderKey) {
    const terminal = receipt ? isTerminalReceipt(receipt) : false;
    const successful = receipt?.request_state === 'fulfilled';
    return (
      <div className="cu-rent">
        <section className="cu-card" aria-live="polite">
          <p className="cu-muted cu-small">Reference</p>
          <code className="cu-ref">{orderKey}</code>
          {readingReceipt ? (
            <p role="status" className="cu-muted">Checking request status…</p>
          ) : receipt ? (
            <>
              <dl className="cu-facts">
                <div><dt>Status</dt><dd>{receipt.request_state || 'pending'}</dd></div>
                <div><dt>Admission</dt><dd>{receipt.admission_decision || 'pending'}</dd></div>
                <div><dt>Quote</dt><dd>{receipt.quote_state || 'unknown'}</dd></div>
                <div><dt>Machine</dt><dd>{receipt.provider} · {receipt.offer_id || receipt.size} · {receipt.region}</dd></div>
                {receipt.total_minor_per_month > 0 && <div><dt>Monthly reference</dt><dd>{formatMoney(receipt.total_minor_per_month, receipt.currency)}</dd></div>}
                {receipt.cap_monthly_minor > 0 && <div><dt>Cap</dt><dd>{formatMoney(receipt.cap_monthly_minor, receipt.cap_currency || receipt.currency)}</dd></div>}
                {receipt.payer_reference && <div><dt>Payer</dt><dd>{receipt.payer_reference}</dd></div>}
              </dl>
              {(receipt.admission_reason || receipt.quote_reason) && (
                <p className="cu-alert" role="status">{receipt.admission_reason || receipt.quote_reason}</p>
              )}
              {successful && (
                <p className="cu-ok" role="status"><Check size={14} aria-hidden="true" /> Request accepted{receipt.instance_id ? '' : '; waiting for the machine record'}.</p>
              )}
              {terminal && !successful && (
                <p className="cu-alert" role="alert">This request was not fulfilled. No machine is running from it.</p>
              )}
            </>
          ) : (
            <p className="cu-alert" role="alert">{receiptError ?? (completed ? 'Request accepted. Its receipt is not readable yet.' : 'No receipt is visible for this reference yet.')}</p>
          )}
          <div className="cu-actions">
            {receipt?.instance_id && successful && (
              <button type="button" className="cu-primary" onClick={() => { onOpenInstance(receipt.instance_id!); }}>
                Open machine <ArrowRight size={15} aria-hidden="true" />
              </button>
            )}
            {!(terminal && !successful) && !(receipt?.instance_id && successful) && (
              <button type="button" className="cu-primary" disabled={readingReceipt} onClick={() => { void readReceipt(orderKey); }}>
                <RefreshCw size={14} aria-hidden="true" />{readingReceipt ? 'Checking…' : 'Check status'}
              </button>
            )}
            {(terminal || (!receipt && !readingReceipt)) && (
              <button type="button" className="cu-secondary" onClick={startOver}>
                {terminal ? 'New rental' : 'Start over'}
              </button>
            )}
          </div>
          {!terminal && (!receipt || successful) && <p className="cu-muted cu-small">Keep this reference. Checking does not repeat the order.</p>}
          {!receipt && !terminal && <p className="cu-muted cu-small">Start over only if this reference never reached Compute Manager.</p>}
        </section>
      </div>
    );
  }

  if (review) {
    const quote = review.quote;
    const selectedProviderRow = catalogue?.providers.find(provider => provider.id === quote.provider);
    const selectedOfferRow = selectedProviderRow?.offers.find(offer => offer.id === quote.offer_id || offer.id === quote.size);
    const expiresLabel = quote.expires_at ? formatTimestamp(quote.expires_at) : '—';
    return (
      <div className="cu-rent">
        {error && <p className="cu-alert" role="alert">{error}</p>}
        <section className="cu-card">
          <div className="cu-cloudhero cu-cloudhero--compact">
            <Server size={24} aria-hidden="true" />
            <div>
              <strong>{quote.size} · {quote.region}</strong>
              <p>{selectedProviderRow?.name ?? quote.provider} · {quote.image} · {quote.lifetime_seconds / 3600} h</p>
            </div>
          </div>
          <dl className="cu-facts">
            <div><dt>Monthly reference</dt><dd><b>{formatMoney(quote.total_minor_per_month, quote.currency)}</b> · {quote.tax_basis}</dd></div>
            <div><dt>Server</dt><dd>{formatMoney(quote.server_minor_per_month, quote.currency)}</dd></div>
            <div><dt>IPv4</dt><dd>{formatMoney(quote.ipv4_minor_per_month, quote.currency)}</dd></div>
            <div><dt>Spend cap</dt><dd>{formatMoney(quote.cap_monthly_minor, quote.currency)}</dd></div>
            <div><dt>Quota hold</dt><dd>{Math.ceil(quote.lifetime_seconds / 60).toLocaleString()} min</dd></div>
            <div><dt>Auto-delete</dt><dd>{formatTimestamp(new Date(review.reviewedAt + quote.lifetime_seconds * 1000).toISOString())}</dd></div>
          </dl>
          {quote.payer_reference && <p className="cu-muted cu-small">Payer · <bdi>{quote.payer_reference}</bdi></p>}
          {selectedOfferRow && <p className="cu-muted cu-small">{offerDetail(selectedOfferRow)}</p>}
          <details className="cu-details">
            <summary>Price source · {quote.offer_id || quote.size}</summary>
            {quote.source_url && <a href={quote.source_url} target="_blank" rel="noopener noreferrer">{quote.source_version || quote.source_url}</a>}
            <p className="cu-muted cu-small">Observed {formatTimestamp(quote.observed_at)}.</p>
          </details>
          <p className="cu-muted cu-small" data-expired={quoteCurrentValue ? undefined : 'true'}>
            <Clock3 size={13} aria-hidden="true" /> {quoteCurrentValue ? `Quote expires ${expiresLabel}` : 'Quote expired. Review the current price.'}
          </p>
          {quote.unavailable_reason && <p className="cu-alert" role="alert">{quote.unavailable_reason}</p>}
          {!quote.within_cap && <p className="cu-alert" role="alert">This selection exceeds the approved monthly spend cap.</p>}
          {!quote.purchase_ready && !quote.unavailable_reason && <p className="cu-alert" role="alert">This selection is not ready to order.</p>}
          <p className="cu-muted cu-small">Provider billing is separate from Vrooli credits.</p>
        </section>
        <div className="cu-actions cu-actions--footer">
          <button type="button" className="cu-secondary" disabled={confirming} onClick={() => { setReview(undefined); setError(undefined); }}>Edit</button>
          <button type="button" className="cu-primary" disabled={!orderable || confirming} onClick={() => { void confirmOrder(); }}>
            {confirming ? 'Ordering…' : `Confirm rental · ${formatMoney(quote.total_minor_per_month, quote.currency)}/month reference`}
          </button>
        </div>
      </div>
    );
  }

  return (
    <div className="cu-rent">
      <p className="cu-muted cu-small">Your provider account is billed directly. Vrooli does not control its lifetime.</p>
      {demand && (
        <p className="cu-demand">
          Job needs {demand.cores} core{demand.cores === 1 ? '' : 's'} · {demand.memoryGb} GiB RAM{demand.minutes ? ` · ${demand.minutes} min` : ''}
        </p>
      )}
      {error && <p className="cu-alert" role="alert">{error}</p>}
      {catalogueError && (
        <div className="cu-inline-error" role="alert">
          <span>{catalogueError}</span>
          <button type="button" onClick={() => { void loadCatalogue(); }}><RefreshCw size={13} aria-hidden="true" />Retry</button>
        </div>
      )}
      {loadingCatalogue && !catalogue && <p className="cu-muted" role="status">Checking provider prices…</p>}
      {catalogue && !catalogue.provider_actions && <p className="cu-notice" role="status">{catalogue.reason ?? 'Provider account actions need a verified local operator session.'}</p>}
      {catalogue && providerOptions.length === 0 && !loadingCatalogue && (
        <p className="cu-muted">No provider offers are available. Link an existing machine instead.</p>
      )}
      {catalogue && providerOptions.length > 0 && (
        <form className="cu-rent__form" onSubmit={event => { void preview(event); }}>
          <label className="cu-field">
            <span>Provider</span>
            <select value={providerId} onChange={event => { setProviderId(event.target.value); setError(undefined); }}>
              {providerOptions.map(provider => <option key={provider.id} value={provider.id}>{provider.name}</option>)}
            </select>
          </label>
          <div className="cu-sizes" role="group" aria-label="Machine size">
            {offers.map(offer => (
              <button key={offer.id} type="button" aria-pressed={offer.id === offerId} onClick={() => { setOfferId(offer.id); setError(undefined); }}>
                <strong>{offer.label || offer.id}</strong>
                <small>{offer.memory_gb ? `${offer.memory_gb} GB` : offer.memory || offer.id}</small>
              </button>
            ))}
          </div>
          <p className="cu-muted cu-small">{offerDetail(selectedOffer)}</p>
          <div className="cu-rent__pair">
            <label className="cu-field">
              <span>Region</span>
              <select value={region} onChange={event => { setRegion(event.target.value); setError(undefined); }} disabled={regions.length === 0}>
                {regions.length === 0 && <option value="">Unavailable</option>}
                {regions.map(value => <option key={value} value={value}>{value}</option>)}
              </select>
            </label>
            <label className="cu-field">
              <span>Keep for</span>
              <select value={hours} onChange={event => { setHours(Number(event.target.value)); setError(undefined); }}>
                {KEEP_HOURS.map(value => <option key={value} value={value}>{value} hour{value === 1 ? '' : 's'}</option>)}
              </select>
            </label>
          </div>
          {demandShort && <p className="cu-alert" role="alert">This size is smaller than the job requires.</p>}
          {durationShort && <p className="cu-alert" role="alert">This duration is shorter than the job needs.</p>}
          <section className="cu-cloudhero cu-cloudhero--price" aria-label="Estimated price">
            <Wallet size={24} aria-hidden="true" />
            <div>
              <small>Monthly reference</small>
              <strong>{price ? formatMoney(price.server_minor_per_month + price.ipv4_minor_per_month, price.currency) : 'At review'}</strong>
              <p>{price ? `${hours} h · ${price.tax_basis}` : 'A fresh quote is checked before ordering.'}</p>
            </div>
          </section>
          <button type="submit" className="cu-primary cu-primary--wide" disabled={reviewing || confirming || !selectedOffer || !region || !catalogue.provider_actions || demandShort || durationShort}>
            {reviewing ? 'Checking price…' : 'Review rental'} <ArrowRight size={15} aria-hidden="true" />
          </button>
          <p className="cu-muted cu-small">No charge occurs until you confirm.</p>
        </form>
      )}
    </div>
  );
}
