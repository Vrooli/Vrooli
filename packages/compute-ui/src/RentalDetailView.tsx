import { useCallback, useEffect, useRef, useState } from 'react';
import { ArrowRight, Clock3, RefreshCw, ShieldAlert, Trash2 } from 'lucide-react';
import type { ComputeClient, ComputeInstanceDetail, ComputeReleaseReceipt, ComputeSpendReceipt } from './types.js';
import { errorText, formatDuration, formatMoney, formatTimestamp, instanceName, instanceTone, instanceStateLabel, providerLabel } from './format.js';

interface RentalDetailViewProps {
  compute: ComputeClient;
  instanceId: string;
  onChanged?: () => void;
  onInspectMachine?: (machineId: string) => void;
  onTitle?: (name: string) => void;
}

function newKey(): string {
  const random = globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2);
  return `release-${random}`;
}

function releaseTone(state: string | undefined): 'ok' | 'warn' | 'muted' {
  if (state === 'RELEASE_STATE_RELEASED') return 'ok';
  if (state === 'RELEASE_STATE_REFUSED' || state === 'RELEASE_STATE_FAILED' || state === 'RELEASE_STATE_AMBIGUOUS') return 'warn';
  return 'muted';
}

function releaseUnsettled(receipt: ComputeReleaseReceipt | undefined): boolean {
  return receipt?.state === 'RELEASE_STATE_PENDING' || receipt?.state === 'RELEASE_STATE_AMBIGUOUS' || receipt?.state === 'RELEASE_STATE_FAILED';
}

export function RentalDetailView({ compute, instanceId, onChanged, onInspectMachine, onTitle }: RentalDetailViewProps) {
  const [detail, setDetail] = useState<ComputeInstanceDetail>();
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const [spend, setSpend] = useState<ComputeSpendReceipt>();
  const [confirming, setConfirming] = useState(false);
  const [confirmName, setConfirmName] = useState('');
  const [releaseKey, setReleaseKey] = useState('');
  const [releaseReceipt, setReleaseReceipt] = useState<ComputeReleaseReceipt>();
  const [releaseError, setReleaseError] = useState<string>();
  const [releasing, setReleasing] = useState(false);
  const [checking, setChecking] = useState(false);
  const [renewing, setRenewing] = useState(false);
  const [renewalKey, setRenewalKey] = useState('');
  const [renewalState, setRenewalState] = useState<{ state: string; reason?: string }>();
  const [now, setNow] = useState(() => Date.now());
  const sentRelease = useRef(false);

  const load = useCallback(async (signal?: AbortSignal) => {
    setLoading(true);
    setError(undefined);
    try {
      const next = await compute.instance(instanceId, signal);
      if (signal?.aborted) return;
      setDetail(next);
      setReleaseReceipt(next.release_receipt);
      const name = instanceName(next.instance);
      onTitle?.(name);
      if (next.instance.spend_idempotency_key) {
        void compute.spendReceipt(next.instance.spend_idempotency_key, signal).then(receipt => {
          if (!signal?.aborted) setSpend(receipt);
        }).catch(() => undefined);
      }
    } catch (failure) {
      if (!signal?.aborted) setError(errorText(failure, 'This rental could not be loaded.'));
    } finally {
      if (!signal?.aborted) setLoading(false);
    }
  }, [compute, instanceId, onTitle]);

  useEffect(() => {
    const controller = new AbortController();
    setDetail(undefined);
    setSpend(undefined);
    setReleaseReceipt(undefined);
    setReleaseError(undefined);
    setRenewalState(undefined);
    setConfirming(false);
    sentRelease.current = false;
    void load(controller.signal);
    return () => { controller.abort(); };
  }, [load]);

  useEffect(() => {
    const timer = window.setInterval(() => { setNow(Date.now()); }, 15_000);
    return () => { window.clearInterval(timer); };
  }, []);

  const instance = detail?.instance;
  const name = instance ? instanceName(instance) : instanceId;
  const destroyed = instance?.state === 'INSTANCE_STATE_DESTROYED';
  const running = instance?.state === 'INSTANCE_STATE_RUNNING';
  const adopted = instance?.provider === 'adopted-vps';
  const expires = instance?.expires_at ? Date.parse(instance.expires_at) : NaN;
  const remaining = Number.isFinite(expires) ? Math.max(0, Math.ceil((expires - now) / 1000)) : (instance?.remaining_seconds ?? undefined);
  const expired = Boolean(instance?.expires_at && Number.isFinite(expires) && expires <= now);
  const canOfferRelease = Boolean(instance && !destroyed && detail?.release_review && (!releaseReceipt || releaseReceipt.state === 'RELEASE_STATE_REFUSED'));
  const unsettled = releaseUnsettled(releaseReceipt);
  const done = releaseReceipt?.state === 'RELEASE_STATE_RELEASED' && destroyed;

  const checkRelease = useCallback(async (key: string) => {
    if (!key) return;
    setChecking(true);
    setReleaseError(undefined);
    try {
      const result = await compute.releaseReceipt(key);
      setReleaseReceipt(result.receipt);
      if (result.instance) setDetail(previous => previous ? { ...previous, instance: result.instance! } : previous);
      onChanged?.();
    } catch (failure) {
      setReleaseError(errorText(failure, 'The release receipt is not readable yet.'));
    } finally {
      setChecking(false);
    }
  }, [compute, onChanged]);

  useEffect(() => {
    if (!releaseReceipt?.idempotency_key || releaseReceipt.state === 'RELEASE_STATE_RELEASED') return;
    setReleaseKey(releaseReceipt.idempotency_key);
  }, [releaseReceipt]);

  function beginRelease() {
    if (!detail?.release_review || sentRelease.current) return;
    const key = releaseKey || newKey();
    setReleaseKey(key);
    setConfirmName('');
    setReleaseError(undefined);
    setConfirming(true);
  }

  async function submitRelease() {
    if (!instance || !detail?.release_review || !releaseKey || sentRelease.current || releasing) return;
    if (confirmName.trim().toLowerCase() !== name.trim().toLowerCase()) return;
    sentRelease.current = true;
    setReleasing(true);
    setReleaseError(undefined);
    try {
      const result = await compute.release(instance.id, { idempotency_key: releaseKey, release_review: detail.release_review });
      if (result.receipt) setReleaseReceipt(result.receipt);
      setDetail(previous => previous ? { ...previous, instance: result.instance, release_receipt: result.receipt ?? previous.release_receipt } : previous);
      setConfirming(false);
      onChanged?.();
    } catch (failure) {
      setReleaseError(errorText(failure, 'Deletion is not confirmed. Check the receipt before trying again.'));
    } finally {
      setReleasing(false);
      sentRelease.current = false;
    }
    await checkRelease(releaseKey);
  }

  async function extend() {
    if (!instance || !compute.renewal || !compute.renewalAvailable || renewing) return;
    if (!instance.expires_at) return;
    const expiresAt = Date.parse(instance.expires_at);
    if (!Number.isFinite(expiresAt)) return;
    const key = renewalKey || `renewal-${globalThis.crypto?.randomUUID?.() ?? Math.random().toString(36).slice(2)}`;
    setRenewalKey(key);
    setRenewing(true);
    setRenewalState(undefined);
    try {
      const result = await compute.renewal(instance.id, { idempotency_key: key, requested_until: new Date(expiresAt + 3600_000).toISOString() });
      const receipt = result.receipt;
      setRenewalState({ state: receipt?.state ?? 'unknown', reason: receipt?.reason });
      if (receipt?.state === 'RENEWAL_STATE_RENEWED') {
        onChanged?.();
        await load();
      }
    } catch (failure) {
      setRenewalState({ state: 'failed', reason: errorText(failure) });
    } finally {
      setRenewing(false);
    }
  }

  return (
    <div className="cu-detail">
      {loading && !instance && <p className="cu-muted" role="status">Checking machine…</p>}
      {error && (
        <div className="cu-inline-error" role="alert">
          <span>{error}</span>
          <button type="button" onClick={() => { void load(); }}><RefreshCw size={13} aria-hidden="true" />Retry</button>
        </div>
      )}
      {instance && (
        <>
          <section className="cu-cloudhero cu-cloudhero--detail">
            <div>
              <span className="cu-chip" data-tone={instanceTone(instance.state)}>{instanceStateLabel(instance.state)}</span>
              <strong className="cu-detail__name">{providerLabel(instance.provider)} · {[instance.size, instance.region].filter(Boolean).join(' · ') || 'Linux'}</strong>
              <p>{running ? (remaining !== undefined ? `${formatDuration(remaining)} left` : 'Running') : destroyed ? 'Removed' : instanceStateLabel(instance.state)}</p>
            </div>
          </section>

          <dl className="cu-facts">
            {instance.expires_at && <div><dt>{adopted ? 'Linked until' : 'Auto-delete'}</dt><dd data-expired={expired || undefined}>{formatTimestamp(instance.expires_at)}</dd></div>}
            {adopted && <div><dt>Ownership</dt><dd>Managed by you · provider bills separately</dd></div>}
            {spend && spend.total_minor_per_month > 0 && <div><dt>Monthly reference</dt><dd>{formatMoney(spend.total_minor_per_month, spend.currency)}</dd></div>}
            {instance.address && <div><dt>Address</dt><dd>{instance.address}</dd></div>}
            {instance.image && <div><dt>Image</dt><dd>{instance.image}</dd></div>}
            <div><dt>Monitoring</dt><dd>{instance.bridge_machine_id ? 'Registered' : 'Not registered'}</dd></div>
          </dl>
          {spend?.payer_reference && <p className="cu-muted cu-small">Payer · <bdi>{spend.payer_reference}</bdi></p>}
          {spend?.quote_reason && <p className="cu-muted cu-small">{spend.quote_reason}</p>}

          {unsettled && (
            <div className="cu-alert cu-alert--block" role="alert">
              <span><ShieldAlert size={14} aria-hidden="true" /> Deletion is not verified{releaseReceipt?.reason ? `: ${releaseReceipt.reason}` : '. Billing may continue.'}</span>
              {releaseReceipt?.idempotency_key && (
                <button type="button" className="cu-secondary" disabled={checking} onClick={() => { void checkRelease(releaseReceipt.idempotency_key); }}>
                  <RefreshCw size={13} aria-hidden="true" />{checking ? 'Checking…' : 'Check status'}
                </button>
              )}
            </div>
          )}

          {releaseReceipt && !unsettled && (
            <p className="cu-ok" role="status">
              <span className="cu-chip" data-tone={releaseTone(releaseReceipt.state)}>{done ? 'Deleted' : releaseReceipt.state.replace(/^RELEASE_STATE_/, '').toLowerCase()}</span>
              {releaseReceipt.reason ? ` ${releaseReceipt.reason}` : done ? ' Provider deletion is confirmed.' : ''}
            </p>
          )}
          {releaseError && <p className="cu-alert" role="alert">{releaseError}</p>}

          <div className="cu-actions cu-actions--stack">
            {running && instance.bridge_machine_id && onInspectMachine && (
              <button type="button" className="cu-primary" onClick={() => { onInspectMachine(instance.bridge_machine_id!); }}>
                Inspect readings <ArrowRight size={15} aria-hidden="true" />
              </button>
            )}
            {running && compute.renewal && compute.renewalAvailable && (
              <button type="button" className="cu-secondary" disabled={renewing} onClick={() => { void extend(); }}>
                <Clock3 size={14} aria-hidden="true" />{renewing ? 'Extending…' : 'Extend by 1 hour'}
              </button>
            )}
            {renewalState && (
              <p className={renewalState.state === 'RENEWAL_STATE_RENEWED' ? 'cu-ok' : 'cu-alert'} role="status">
                {renewalState.state === 'RENEWAL_STATE_RENEWED' ? 'Extension confirmed.' : (renewalState.reason || 'Extension was not confirmed.')}
              </p>
            )}
            {canOfferRelease && !confirming && (
              <button type="button" className="cu-retire" onClick={beginRelease}>
                <Trash2 size={14} aria-hidden="true" />{adopted ? 'Unlink machine' : 'Delete machine'}
              </button>
            )}
          </div>

          {confirming && (
            <section className="cu-confirm" aria-labelledby="cu-confirm-heading">
              <h3 id="cu-confirm-heading">{adopted ? `Unlink ${name}?` : `Delete ${name}?`}</h3>
              <p>{adopted ? 'Disconnects it from monitoring. The server keeps running and your provider keeps billing.' : 'Deletes the server and its local files. Save anything you need first.'}</p>
              <label className="cu-field">
                <span>Type <b>{name}</b> to confirm</span>
                <input value={confirmName} aria-label={`Confirm deleting ${name}`} disabled={releasing} onChange={event => { setConfirmName(event.target.value); }} />
              </label>
              <div className="cu-actions">
                <button type="button" className="cu-danger" disabled={releasing || confirmName.trim().toLowerCase() !== name.trim().toLowerCase()} onClick={() => { void submitRelease(); }}>
                  <Trash2 size={14} aria-hidden="true" />{releasing ? 'Deleting…' : (adopted ? `Unlink ${name}` : `Delete ${name}`)}
                </button>
                <button type="button" className="cu-secondary" disabled={releasing} onClick={() => { setConfirming(false); setConfirmName(''); }}>Cancel</button>
              </div>
              {releaseKey && <p className="cu-muted cu-small">Request reference · <code>{releaseKey}</code></p>}
            </section>
          )}
          {unsettled && !confirming && releaseReceipt?.state === 'RELEASE_STATE_REFUSED' && !canOfferRelease && (
            <p className="cu-muted cu-small">The provider refused deletion. Refresh before trying another request.</p>
          )}
          {!destroyed && <p className="cu-muted cu-small">Only confirmed deletion closes provider billing.</p>}
        </>
      )}
    </div>
  );
}
