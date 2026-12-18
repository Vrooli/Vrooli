import { afterEach, expect, it } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders } from '../../../test-utils/renderWithProviders';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { SaveForecast, SavedForecast } from './SavedForecast';

afterEach(() => sessionStorage.clear());

it('compares repeated hours by instant and excludes unknown, unfinished and missing readings', () => {
  const hours = ['01:00:00-04:00', '01:00:00-05:00', '02:00:00-05:00', '03:00:00-05:00'].map((time, i) =>
    ({ hour: '2026-11-01T' + time, known: i !== 1, room: 10n * GiB }));
  const plan = renderWithProviders(<SaveForecast observedAt="2026-11-01T04:30:00Z" hours={hours} request={Number(8n * GiB)} />);
  fireEvent.click(screen.getByText('Save forecast'));
  plan.unmount();
  const pool = poolUsage({ pool: 'ram', total: 32n * GiB, recentHours: hours.slice(0, 2).map(h => ({
    hour: new Date(h.hour).toISOString(), total: 16n * GiB, samples: 3n, firmPeak: 12n * GiB,
  })) });
  renderWithProviders(<SavedForecast pool={pool} observedAt="2026-11-01T08:25:00Z" />);
  expect(screen.getByText(/1 of 4 hours compared/)).toBeVisible();
  expect(screen.getByText(/1 hour had less room/)).toBeVisible();
  for (const text of ['Unknown', 'No sample', 'Pending']) expect(screen.getByText(text)).toBeVisible();
  fireEvent.click(screen.getByText('Forget forecast'));
  expect(screen.queryByText(/hours compared/)).toBeNull();
});

it('investigates only the first fully covered shortfall and excludes a fractional last hour', () => {
  const hours = ['09', '10'].map(h => ({ hour: '2026-12-15T' + h + ':00:00Z', known: true, room: 10n * GiB }));
  const plan = renderWithProviders(<SaveForecast observedAt="2026-12-15T08:45:00Z" hours={hours}
    request={Number(8n * GiB)} runEnd={Date.parse('2026-12-15T10:30:00Z')} />);
  fireEvent.click(screen.getByText('Save selected run'));
  plan.unmount();
  const pool = poolUsage({ pool: 'ram', recentHours: hours.map(h => ({
    hour: h.hour, total: 16n * GiB, samples: 5n, firmPeak: 12n * GiB,
  })) });
  renderWithProviders(<SavedForecast pool={pool} observedAt="2026-12-15T11:20:00Z" />);
  expect(screen.getByText(/1 of 2 hours compared/)).toBeVisible();
  expect(screen.getByText('Partial')).toBeVisible();
  fireEvent.click(screen.getByText('Ask an agent'));
  expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toContain('--start-utc 2026-12-15T09:00:00.000Z --end-utc 2026-12-15T10:00:00.000Z');
});
