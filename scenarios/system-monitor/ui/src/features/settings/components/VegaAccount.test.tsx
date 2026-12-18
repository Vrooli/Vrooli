import { fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { VegaAccount } from './VegaAccount';

const expires = new Date(Date.now() + 240_000).toISOString();
const pending = { status: 'pending', expires_at: expires, approval_url: 'https://issuer.example/auth/hosted#' + 'x'.repeat(43) };
const connected = { status: 'connected', reference: 'abc-D_89', expires_at: expires, summary: {
  plan_tier: 'Pro', subscription_state: 'SUBSCRIPTION_STATE_ACTIVE', balance_credits: '12500',
  display_credits_multiplier: 0.001, display_credits_label: 'credits',
} };

function open(...responses: (object | number)[]) {
  const fetch = vi.fn<typeof globalThis.fetch>();
  for (const response of responses) {
    fetch.mockResolvedValueOnce(typeof response === 'number' ? new Response(null, { status: response }) : Response.json(response));
  }
  vi.stubGlobal('fetch', fetch);
  render(<VegaAccount />);
  return fetch;
}

afterEach(() => { vi.unstubAllGlobals(); });

describe('Vega account', () => {
  it('keeps local use clear when the installation does not offer approvals', async () => {
    const fetch = open(404);
    expect(await screen.findByText(/Monitoring and local job checks/)).toBeVisible();
    expect(fetch.mock.calls[0]?.[0]).toMatch(/\/api\/v1\/auth\/hosted\/account$/);
    expect(screen.queryByRole('button')).toBeNull();
  });

  it('requires a second action before disconnect and clears the projection', async () => {
    const fetch = open(connected, { status: 'disconnected' });
    expect(await screen.findByText('12.5 credits')).toBeVisible();
    fireEvent.click(screen.getByText('Disconnect'));
    expect(screen.getByText("abc-D_89")).toBeVisible();
    expect(screen.getByText(/rentals stay active/)).toBeVisible();
    expect(fetch).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByText('Confirm disconnect'));
    await screen.findByText('Sign in to Vrooli');
    expect(screen.queryByText('Pro')).toBeNull();
    expect(fetch.mock.calls[1]?.[1]?.body).toBe(JSON.stringify({workspace: 'vega', action: 'disconnect'}));
  });

  it('offers an explicit browser handoff and cancel without resuming paid work', async () => {
    const fetch = open({status:'disconnected'}, pending, {status:'disconnected'});
    fireEvent.click(await screen.findByText('Sign in to Vrooli'));
    expect(await screen.findByRole('link')).toHaveAttribute('href',pending.approval_url);
    expect(screen.getByText('xxxxxxxx')).toBeVisible();
    fireEvent.click(screen.getByText('Cancel sign-in'));
    await waitFor(() => { expect(screen.queryByRole('link')).toBeNull(); });
    expect(fetch).toHaveBeenCalledTimes(3);
  });
});

it('rechecks scoped rental evidence for disconnect and never presents an incomplete list as free', async () => {
  const machine = {
    id: 'build', name: 'Build server', status: 'ready', online: true, heartbeat_fresh: true,
    grant_level: 'read', dispatchable: true, comparison_binding: 'current',
    rental: { provider: 'digitalocean', region: 'nyc3', monthly_minor: 599, currency: 'USD', tax_basis: 'pre-tax',
      price_observed_at: '2025-01-01T00:00:00Z', cleanup_due_at: '2025-01-02T00:00:00Z' },
  };
  const fetch = vi.fn<typeof globalThis.fetch>()
    .mockResolvedValueOnce(Response.json(connected))
    .mockResolvedValueOnce(Response.json([machine, { ...machine, id: 'old', name: 'Stale link', heartbeat_fresh: false }]))
    .mockResolvedValueOnce(Response.json([]));
  vi.stubGlobal('fetch', fetch);
  render(<VegaAccount billing={{ manage: '/manage-rentals', receipts: '/rent-compute' }} />);
  expect(await screen.findByText('Build server')).toBeVisible();
  expect(screen.getByText('DigitalOcean · nyc3')).toBeVisible();
  expect(screen.getByText(/Approved estimate/)).toBeVisible();
  expect(screen.queryByText('Stale link')).toBeNull();
  expect(screen.getByText(/Cleanup overdue/)).toBeVisible();
  fireEvent.click(screen.getByText('Disconnect'));
  expect(await screen.findByText(/No linked rental terms/)).toBeVisible();
  expect(screen.getByRole('heading', { name: 'Provider billing' })).toHaveFocus();
  expect(screen.queryByText('Build server')).toBeNull();
  expect(screen.getByText(/Offline or unlinked/)).toBeVisible();
  expect(screen.getByRole('link', { name: 'Open Compute Manager' })).toHaveAttribute('href', '/manage-rentals');
  expect(screen.getByRole('link', { name: 'Rental request lookup' })).toHaveAttribute('href', '/rent-compute');
  expect(fetch.mock.calls.filter(([url]) => String(url).endsWith('/machines?view=fleet'))).toHaveLength(2);
  const posts = fetch.mock.calls.filter(([, init]) => init?.method === 'POST');
  expect(posts.map(([, init]) => JSON.parse(String(init?.body)))).toEqual([{ workspace: 'vega', action: 'resume' }]);
});
