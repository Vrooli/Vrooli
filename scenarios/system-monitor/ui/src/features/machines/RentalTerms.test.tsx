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
