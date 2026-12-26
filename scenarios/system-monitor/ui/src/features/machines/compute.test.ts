import { beforeEach, describe, expect, it, vi } from 'vitest';
import { createComputeClient, fetchScenarioLink, parseCatalogue, parseQuote } from './compute';

const fetchMock = vi.fn<typeof fetch>();
const ok = (body: unknown) => new Response(JSON.stringify(body), { status: 200, headers: { 'content-type': 'application/json' } });

describe('machine compute adapter', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', fetchMock);
    fetchMock.mockReset();
  });

  it('parses provider catalogue and readiness prices', () => {
    const catalogue = parseCatalogue({
      provider_actions: true,
      providers: [{
        id: 'hetzner', name: 'Hetzner Cloud',
        offers: [{ id: 'cx23', label: 'CX23', vcpu_count: 2, memory_gb: 4, regions: ['nbg1'] }],
        readiness: { current: 'purchase_enabled', purchase_enabled: true, prices: [{ provider: 'hetzner', offer_id: 'cx23', region: 'nbg1', size: 'cx23', currency: 'EUR', server_minor_per_month: 400, ipv4_minor_per_month: 50, tax_basis: 'pre-tax' }] },
      }],
    });
    expect(catalogue.providers[0]?.offers[0]).toMatchObject({ id: 'cx23', vcpu_count: 2, memory_gb: 4, regions: ['nbg1'] });
    expect(catalogue.providers[0]?.readiness?.prices[0]?.total_minor_per_month).toBeUndefined();
    expect(catalogue.providers[0]?.readiness?.prices[0]?.server_minor_per_month).toBe(400);
    expect(parseCatalogue({ provider_actions: false, providers: [], reason: 'No operator' }).provider_actions).toBe(false);
    expect(() => parseCatalogue({ providers: 'bad' })).toThrow(TypeError);
  });

  it('rejects a malformed quote instead of guessing values', () => {
    const quote = parseQuote({
      review_digest: 'd', provider: 'hetzner', region: 'nbg1', size: 'cx23', image: 'ubuntu-24.04', lifetime_seconds: 3600,
      currency: 'EUR', tax_basis: 'pre-tax', server_minor_per_month: 400, ipv4_minor_per_month: 50, total_minor_per_month: 450,
      cap_monthly_minor: 709, within_cap: true, purchase_ready: true,
    });
    expect(quote.total_minor_per_month).toBe(450);
    expect(() => parseQuote({ ...quote, total_minor_per_month: '450' })).toThrow(TypeError);
  });

  it('issues the documented endpoints and request bodies', async () => {
    const client = createComputeClient();
    fetchMock.mockResolvedValueOnce(ok({ provider_actions: true, providers: [] }));
    await client.providers();
    expect(fetchMock.mock.calls.at(-1)?.[0]).toContain('/api/v1/compute/providers');

    const selection = { provider: 'hetzner', region: 'nbg1', size: 'cx23', image: 'ubuntu-24.04', lifetime_seconds: 21600, idempotency_key: 'quote-fixture-123456' };
    fetchMock.mockResolvedValueOnce(ok({
      review_digest: 'd', provider: 'hetzner', region: 'nbg1', size: 'cx23', image: 'ubuntu-24.04', lifetime_seconds: 21600,
      currency: 'EUR', tax_basis: 'pre-tax', server_minor_per_month: 400, ipv4_minor_per_month: 50, total_minor_per_month: 450,
      cap_monthly_minor: 709, within_cap: true, purchase_ready: true,
    }));
    await client.preview(selection);
    const previewCall = fetchMock.mock.calls.at(-1);
    expect(previewCall?.[0]).toContain('/api/v1/compute/preview');
    expect(previewCall?.[1]?.method).toBe('POST');
    expect(JSON.parse(String(previewCall?.[1]?.body))).toEqual(selection);

    fetchMock.mockResolvedValueOnce(ok({ instances: [{ id: 'inst-1', provider: 'hetzner', state: 'INSTANCE_STATE_RUNNING', elapsed_cost: 0, remaining_seconds: 10 }] }));
    const instances = await client.instances();
    expect(instances[0]?.id).toBe('inst-1');
    expect(fetchMock.mock.calls.at(-1)?.[0]).toContain('/api/v1/compute/instances');

    fetchMock.mockResolvedValueOnce(ok({ instance: { id: 'inst-1', provider: 'hetzner', state: 'INSTANCE_STATE_RUNNING', elapsed_cost: 0, remaining_seconds: 10 }, release_review: 'review' }));
    expect((await client.instance('inst-1')).release_review).toBe('review');

    fetchMock.mockResolvedValueOnce(ok({ receipt: { idempotency_key: 'quote-fixture-123456', quote_state: 'approved', admission_decision: 'approved', request_state: 'fulfilled', instance_id: 'inst-1' } }));
    expect((await client.spendReceipt('quote-fixture-123456')).request_state).toBe('fulfilled');
  });

  it('returns an empty scenario link when the target has no browser URL', async () => {
    fetchMock.mockResolvedValueOnce(ok({ scenario: 'compute-manager', url: '' }));
    expect(await fetchScenarioLink('compute-manager')).toBe('');
    expect(fetchMock.mock.calls.at(-1)?.[0]).toContain('/api/v1/scenario-links?scenario=compute-manager');
  });
});
