import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, expect, it, vi } from 'vitest';
import { renderWithProviders } from '../../test-utils/renderWithProviders';
import type { Machine } from '../../types';
import FleetPage from './FleetPage';
import { loadPage } from './fleet';

vi.mock('./fleet', async importOriginal => ({
  ...await importOriginal<typeof import('./fleet')>(),
  loadPage: vi.fn(() => () => undefined),
}));

function machine(id: string, seconds: number): Machine {
  return { id, name: id, status: 'ready', online: true, dispatchable: true, heartbeat_fresh: true,
    grant_level: 'read', comparison_binding: id, rental: { provider: 'hetzner', monthly_minor: 550,
      currency: 'EUR', tax_basis: 'pre-tax', price_observed_at: new Date().toISOString(),
      cleanup_due_at: new Date(Date.now() + seconds * 1000).toISOString() } };
}
function fleet(machines: Machine[]) {
  return <FleetPage machines={machines} discovery="ready" refresh={vi.fn()} link={vi.fn()} rentals="/manage-rentals" />;
}
afterEach(() => { vi.useRealTimers(); vi.clearAllMocks(); });

it('warns at 30 minutes and at cleanup without reloading metrics', () => {
  vi.useFakeTimers();
  renderWithProviders(fleet([machine('a', 1801)]));
  expect(screen.getByText('Cleanup due')).toBeVisible();
  const initial = vi.mocked(loadPage).mock.calls.length;
  act(() => { vi.advanceTimersByTime(1000); });
  expect(screen.getByText('Cleanup within 30 minutes')).toBeVisible();
  act(() => { vi.advanceTimersByTime(1800000); });
  expect(screen.getByText('Cleanup overdue')).toBeVisible();
  expect(loadPage).toHaveBeenCalledTimes(initial);
});

it('opens the earliest affected page and drops the notice when access changes', () => {
  vi.useFakeTimers();
  const machines = Array.from({ length: 9 }, (_, i) => machine(String(i + 1), i === 8 ? -1 : i === 4 ? 10 : 7200));
  const { rerender } = renderWithProviders(fleet(machines));
  expect(screen.getByText('Cleanup overdue · 9')).toBeVisible();
  fireEvent.click(screen.getByText('View rental'));
  expect(screen.getByText('Page 3 of 3')).toBeVisible();
  expect(screen.getByText('Cleanup within 30 minutes · 5')).toBeVisible();
  rerender(fleet(machines.map(m => ({ ...m, comparison_binding: undefined }))));
  expect(screen.queryByText('View rental')).toBeNull();
  expect(screen.queryByText('Cleanup overdue')).toBeNull();
});

it('uses wall time when a suspended page returns', () => {
  vi.useFakeTimers();
  renderWithProviders(fleet([machine('a', 3600)]));
  vi.setSystemTime(Date.now() + 3600000);
  fireEvent(document, new Event('visibilitychange'));
  expect(screen.getByText('Cleanup overdue')).toBeVisible();
});

it('groups only verified rates across pages without merging currencies, tax bases or owner estimates', () => {
  const machines = Array.from({ length: 6 }, (_, i) => machine(String(i), 7200));
  Object.assign(machines[1]?.rental ?? {}, { currency: 'JPY' });
  Object.assign(machines[2]?.rental ?? {}, { tax_basis: 'tax-inclusive' });
  Object.assign(machines[3]?.rental ?? {}, { provider: 'adopted-vps' });
  Object.assign(machines[4] ?? {}, { heartbeat_fresh: false });
  const { rerender } = renderWithProviders(fleet(machines));
  const summary = screen.getByRole('region', { name: 'Linked monthly estimates' });
  expect(summary).toHaveTextContent('5 linked machines');
  expect(summary.querySelectorAll('dd')).toHaveLength(4);
  expect(summary).toHaveTextContent(/EUR\s*11.00/);
  expect(summary).toHaveTextContent(/JPY\s*550/);
  rerender(fleet(machines.slice(0, 1)));
  expect(screen.queryByRole('region', { name: 'Linked monthly estimates' })).toBeNull();
});

it('keeps a missed lookup visible alongside partial estimates and removes it after recovery', () => {
  const first = machine('A', 7200);
  const second = machine('B', 7200);
  const third = machine('C', 7200);
  const { rerender } = renderWithProviders(fleet([first, second, { ...third, rental: undefined, rental_unavailable: true }]));
  expect(screen.getByText(/Partial monthly estimates/)).toBeVisible();
  expect(screen.getByText(/rates or cleanup dates for C/)).toBeVisible();
  rerender(fleet([first, second, third]));
  expect(screen.queryByText(/Partial monthly estimates/)).toBeNull();
  expect(screen.queryByText(/rates or cleanup dates/)).toBeNull();
});
