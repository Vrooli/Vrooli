import type {
  ComputeCatalogue, ComputeClient, ComputeInstance, ComputeInstanceDetail, ComputeProvider,
  ComputeQuote, ComputeRenewalReceipt, ComputeReleaseReceipt, ComputeSelection, ComputeSpendReceipt,
  PriceFact, ProviderOffer, ProviderReadiness,
} from '@vrooli/compute-ui';
import { apiFetch } from '../../shared/api/apiFetch';
import { isRecord } from '../../shared/utils/typeGuards';

const str = (record: Record<string, unknown>, field: string): string | undefined => {
  const value = record[field];
  return typeof value === 'string' ? value : undefined;
};
const reqStr = (record: Record<string, unknown>, field: string): string => {
  const value = record[field];
  if (typeof value !== 'string') throw new TypeError(`compute.${field} must be a string`);
  return value;
};
const num = (record: Record<string, unknown>, field: string): number => {
  const value = record[field];
  if (typeof value !== 'number' || !Number.isFinite(value)) throw new TypeError(`compute.${field} must be a finite number`);
  return value;
};
const optNum = (record: Record<string, unknown>, field: string): number | undefined => {
  const value = record[field];
  if (value === undefined || value === null) return undefined;
  if (typeof value !== 'number' || !Number.isFinite(value)) throw new TypeError(`compute.${field} must be a finite number`);
  return value;
};
const bool = (record: Record<string, unknown>, field: string): boolean => {
  const value = record[field];
  if (typeof value !== 'boolean') throw new TypeError(`compute.${field} must be a boolean`);
  return value;
};

function parseOffer(value: unknown): ProviderOffer {
  if (!isRecord(value)) throw new TypeError('offer must be an object');
  const regions = value['regions'];
  if (!Array.isArray(regions) || !regions.every(item => typeof item === 'string')) throw new TypeError('offer.regions must be a string array');
  return {
    id: reqStr(value, 'id'), label: str(value, 'label') ?? reqStr(value, 'id'),
    cpu: str(value, 'cpu'), memory: str(value, 'memory'),
    vcpu_count: optNum(value, 'vcpu_count'), memory_gb: optNum(value, 'memory_gb'),
    regions,
  };
}

function parsePrice(value: unknown): PriceFact {
  if (!isRecord(value)) throw new TypeError('price must be an object');
  return {
    provider: reqStr(value, 'provider'), offer_id: str(value, 'offer_id') ?? '', region: reqStr(value, 'region'),
    size: reqStr(value, 'size'), currency: reqStr(value, 'currency'),
    server_minor_per_month: num(value, 'server_minor_per_month'), ipv4_minor_per_month: num(value, 'ipv4_minor_per_month'),
    tax_basis: reqStr(value, 'tax_basis'), observed_at: str(value, 'observed_at'), expires_at: str(value, 'expires_at'),
    source_url: str(value, 'source_url'), source_version: str(value, 'source_version'),
  };
}

function parseReadiness(value: unknown): ProviderReadiness | undefined {
  if (!isRecord(value)) return undefined;
  const prices = Array.isArray(value['prices']) ? value['prices'].map(parsePrice) : [];
  return {
    current: str(value, 'current') ?? '', credential_status: str(value, 'credential_status'),
    purchase_enabled: value['purchase_enabled'] === true, prices,
  };
}

function parseProvider(value: unknown): ComputeProvider {
  if (!isRecord(value)) throw new TypeError('provider must be an object');
  const offers = value['offers'];
  if (!Array.isArray(offers)) throw new TypeError('provider.offers must be an array');
  return {
    id: reqStr(value, 'id'), name: reqStr(value, 'name'), console_url: str(value, 'console_url'),
    credential_label: str(value, 'credential_label'), offers: offers.map(parseOffer),
    billing_facts: isRecord(value['billing_facts']) ? Object.fromEntries(Object.entries(value['billing_facts']).filter(([, v]) => typeof v === 'string')) as Record<string, string> : undefined,
    readiness: parseReadiness(value['readiness']),
  };
}

export function parseCatalogue(value: unknown): ComputeCatalogue {
  if (!isRecord(value) || !Array.isArray(value['providers'])) throw new TypeError('catalogue must contain providers');
  return {
    providers: value['providers'].map(parseProvider),
    provider_actions: value['provider_actions'] === true,
    reason: str(value, 'reason'),
  };
}

export function parseQuote(value: unknown): ComputeQuote {
  if (!isRecord(value)) throw new TypeError('quote must be an object');
  return {
    review_digest: str(value, 'review_digest') ?? '',
    provider: reqStr(value, 'provider'), region: reqStr(value, 'region'), size: reqStr(value, 'size'),
    image: reqStr(value, 'image'), lifetime_seconds: num(value, 'lifetime_seconds'),
    currency: reqStr(value, 'currency'), tax_basis: reqStr(value, 'tax_basis'),
    server_minor_per_month: num(value, 'server_minor_per_month'),
    ipv4_minor_per_month: num(value, 'ipv4_minor_per_month'),
    total_minor_per_month: num(value, 'total_minor_per_month'),
    cap_monthly_minor: num(value, 'cap_monthly_minor'),
    source_url: str(value, 'source_url'), source_version: str(value, 'source_version'),
    observed_at: str(value, 'observed_at'), expires_at: str(value, 'expires_at'),
    within_cap: bool(value, 'within_cap'), offer_id: str(value, 'offer_id'),
    purchase_ready: bool(value, 'purchase_ready'), unavailable_reason: str(value, 'unavailable_reason'),
    payer_reference: str(value, 'payer_reference'),
  };
}

export function parseInstance(value: unknown): ComputeInstance {
  if (!isRecord(value)) throw new TypeError('instance must be an object');
  return {
    id: reqStr(value, 'id'), provider: reqStr(value, 'provider'), provider_instance_id: str(value, 'provider_instance_id'),
    state: reqStr(value, 'state'), region: str(value, 'region'), size: str(value, 'size'), image: str(value, 'image'),
    address: str(value, 'address'), bridge_machine_id: str(value, 'bridge_machine_id'), tenant: str(value, 'tenant'),
    display_name: str(value, 'display_name'), adoption_state: str(value, 'adoption_state'),
    adoption_evidence_status: str(value, 'adoption_evidence_status'),
    adoption_evidence_verified: value['adoption_evidence_verified'] === true,
    credential_step_ref: str(value, 'credential_step_ref'), spend_idempotency_key: str(value, 'spend_idempotency_key'),
    expires_at: str(value, 'expires_at'), created_at: str(value, 'created_at'), running_at: str(value, 'running_at'),
    destroyed_at: str(value, 'destroyed_at'), elapsed_cost: optNum(value, 'elapsed_cost') ?? 0,
    remaining_seconds: optNum(value, 'remaining_seconds') ?? 0,
    ssh_port: optNum(value, 'ssh_port'), ssh_user: str(value, 'ssh_user'),
  };
}

function parseReleaseReceipt(value: unknown): ComputeReleaseReceipt {
  if (!isRecord(value)) throw new TypeError('release receipt must be an object');
  return {
    idempotency_key: reqStr(value, 'idempotency_key'), owner: str(value, 'owner') ?? '',
    instance_id: reqStr(value, 'instance_id'), provider: str(value, 'provider') ?? '',
    provider_instance_id: str(value, 'provider_instance_id') ?? '', action: str(value, 'action') ?? '',
    state: reqStr(value, 'state'), reason: str(value, 'reason'),
    created_at: str(value, 'created_at'), updated_at: str(value, 'updated_at'),
  };
}

function parseSpendReceipt(value: unknown): ComputeSpendReceipt {
  if (!isRecord(value)) throw new TypeError('spend receipt must be an object');
  return {
    idempotency_key: reqStr(value, 'idempotency_key'), provider: str(value, 'provider') ?? '',
    offer_id: str(value, 'offer_id') ?? '', region: str(value, 'region') ?? '', size: str(value, 'size') ?? '',
    currency: str(value, 'currency') ?? '', total_minor_per_month: optNum(value, 'total_minor_per_month') ?? 0,
    tax_basis: str(value, 'tax_basis') ?? '', quote_state: str(value, 'quote_state') ?? '',
    quote_reason: str(value, 'quote_reason'), cap_currency: str(value, 'cap_currency'),
    cap_monthly_minor: optNum(value, 'cap_monthly_minor') ?? 0,
    admission_decision: str(value, 'admission_decision') ?? '', admission_reason: str(value, 'admission_reason'),
    request_state: str(value, 'request_state') ?? '', instance_id: str(value, 'instance_id'),
    created_at: str(value, 'created_at'), expires_at: str(value, 'expires_at'),
    payer_reference: str(value, 'payer_reference'),
  };
}

function parseRenewalReceipt(value: unknown): ComputeRenewalReceipt {
  if (!isRecord(value)) throw new TypeError('renewal receipt must be an object');
  return {
    idempotency_key: reqStr(value, 'idempotency_key'), owner: str(value, 'owner') ?? '',
    instance_id: reqStr(value, 'instance_id'), provider: str(value, 'provider') ?? '',
    provider_instance_id: str(value, 'provider_instance_id') ?? '',
    prior_expires_at: str(value, 'prior_expires_at'), requested_until: str(value, 'requested_until'),
    spend_idempotency_key: str(value, 'spend_idempotency_key'), state: str(value, 'state') ?? '',
    reason: str(value, 'reason'), created_at: str(value, 'created_at'), updated_at: str(value, 'updated_at'),
  };
}

export function createComputeClient(): ComputeClient {
  return {
    providers(signal?: AbortSignal) {
      return apiFetch('/compute/providers', parseCatalogue, { signal, cache: 'no-store' });
    },
    preview(selection: ComputeSelection, signal?: AbortSignal) {
      return apiFetch('/compute/preview', parseQuote, {
        method: 'POST', signal, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(selection),
      });
    },
    request(selection: ComputeSelection & { review_digest: string }, signal?: AbortSignal) {
      return apiFetch('/compute/instances', value => {
        if (!isRecord(value)) throw new TypeError('instance response must be an object');
        return { instance: parseInstance(value['instance']) };
      }, { method: 'POST', signal, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(selection) });
    },
    instances(signal?: AbortSignal) {
      return apiFetch('/compute/instances', value => {
        if (!isRecord(value) || !Array.isArray(value['instances'])) throw new TypeError('instances response must contain instances');
        return value['instances'].map(parseInstance);
      }, { signal, cache: 'no-store' });
    },
    instance(id: string, signal?: AbortSignal) {
      return apiFetch(`/compute/instances/${encodeURIComponent(id)}`, (value): ComputeInstanceDetail => {
        if (!isRecord(value)) throw new TypeError('instance detail must be an object');
        return {
          instance: parseInstance(value['instance']),
          release_review: str(value, 'release_review'),
          release_receipt: isRecord(value['release_receipt']) ? parseReleaseReceipt(value['release_receipt']) : undefined,
        };
      }, { signal, cache: 'no-store' });
    },
    release(id: string, input: { idempotency_key: string; release_review?: string }, signal?: AbortSignal) {
      return apiFetch(`/compute/instances/${encodeURIComponent(id)}/release`, value => {
        if (!isRecord(value)) throw new TypeError('release response must be an object');
        return {
          instance: parseInstance(value['instance']),
          receipt: isRecord(value['receipt']) ? parseReleaseReceipt(value['receipt']) : undefined,
        };
      }, { method: 'POST', signal, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input) });
    },
    spendReceipt(key: string, signal?: AbortSignal) {
      return apiFetch(`/compute/receipts/spend/${encodeURIComponent(key)}`, value => {
        if (!isRecord(value)) throw new TypeError('spend receipt response must be an object');
        return parseSpendReceipt(value['receipt']);
      }, { signal, cache: 'no-store' });
    },
    releaseReceipt(key: string, signal?: AbortSignal) {
      return apiFetch(`/compute/receipts/release/${encodeURIComponent(key)}`, value => {
        if (!isRecord(value)) throw new TypeError('release receipt response must be an object');
        return {
          receipt: parseReleaseReceipt(value['receipt']),
          instance: value['instance'] ? parseInstance(value['instance']) : undefined,
        };
      }, { signal, cache: 'no-store' });
    },
    renewal(id: string, input: { idempotency_key: string; requested_until: string }) {
      return apiFetch(`/compute/instances/${encodeURIComponent(id)}/renewal`, value => {
        if (!isRecord(value)) throw new TypeError('renewal response must be an object');
        return { receipt: value['receipt'] ? parseRenewalReceipt(value['receipt']) : undefined };
      }, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(input) });
    },
    renewalReceipt(key: string) {
      return apiFetch(`/compute/receipts/renewal/${encodeURIComponent(key)}`, value => {
        if (!isRecord(value)) throw new TypeError('renewal receipt response must be an object');
        return parseRenewalReceipt(value['receipt']);
      }, { cache: 'no-store' });
    },
    renewalAvailable: false,
  };
}

export function fetchScenarioLink(scenario: string, signal?: AbortSignal): Promise<string> {
  return apiFetch(`/scenario-links?scenario=${encodeURIComponent(scenario)}`, value => {
    if (!isRecord(value) || typeof value['url'] !== 'string') return '';
    return value['url'];
  }, { signal, cache: 'no-store' });
}
