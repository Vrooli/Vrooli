import { describe, expect, it } from 'vitest';
import { fireEvent, screen, within } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { UsageHeatmap } from './UsageHeatmap';
import { heatLevel } from '../capacityFormat';
import { GiB, aheadFrom, emptyWeek, poolUsage, weekFrom, withHours } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

// Wednesday 9 December 2026, 14:30 in the reader's local time.
const observed = new Date(2026, 11, 9, 14, 30);
const observedAt = observed.toISOString();
// A machine on the reader's own clock, so the hours above are the grid's hours.
const sameClock = { zone: 'TST', offsetSeconds: -observed.getTimezoneOffset() * 60 };

const weekCells = (container: HTMLElement) => Array.from(container.querySelectorAll('tbody td'));
const cell = (container: HTMLElement, weekday: number, hour: number) => {
  const found = container.querySelector<HTMLElement>(`tbody td[data-weekday="${String(weekday)}"][data-hour="${String(hour)}"]`);
  if (!found) throw new Error(`no cell for ${String(weekday)} ${String(hour)}`);
  return found;
};
const forecastCells = (container: HTMLElement) => Array.from(container.querySelectorAll('.usage-heatmap__ahead-cells li'));

describe('UsageHeatmap', () => {
  it('maps percentages to six steps of one hue and keeps "no history" apart from zero', () => {
    expect(heatLevel(-1)).toBe('none');
    expect(heatLevel(0)).toBe('0');
    expect(heatLevel(1)).toBe('1');
    expect(heatLevel(45)).toBe('3');
    expect(heatLevel(80)).toBe('5');
    expect(heatLevel(100)).toBe('5');
    expect(heatLevel(Number.NaN)).toBe('none');
  });

  it('says deferred work waits for the quiet hours while a pool has no history', () => {
    const { container } = render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB, hours: 0, ahead: aheadFrom(observed) })]}
    />);

    expect(screen.getByRole('status')).toHaveTextContent('No history for GPU 0 yet. Until the broker has recorded these hours, deferred work waits for the quiet hours, 23:00–07:00.');
    expect(weekCells(container)).toHaveLength(7 * 24);
    expect(weekCells(container).every(td => td.getAttribute('data-level') === 'none')).toBe(true);
    expect(forecastCells(container)).toHaveLength(24);
    expect(forecastCells(container).every(li => li.getAttribute('data-level') === 'none')).toBe(true);
    // The quiet band marks 23:00 through 06:00: eight hours.
    expect(container.querySelectorAll('tfoot td[data-quiet]')).toHaveLength(8);
    expect(container.querySelector('.usage-heatmap__readout')).toBeNull();
    // The current hour is marked even when nothing is recorded yet.
    expect(cell(container, 3, 14)).toHaveAttribute('data-now', 'true');
    expectNoMissingValueText(container);
  });

  it('draws recorded hours, marks now, and reads out a tapped hour and forecast', () => {
    const grid = withHours(emptyWeek(), [
      [3, 14, 100], // Wednesday 14:00, the current hour
      [0, 2, 0], // Sunday 02:00 recorded as empty, which is not "no history"
      [1, 9, 45], // Monday 09:00
    ]);
    const { container } = render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[poolUsage({
        pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB, hours: 168, peakUsedPct: 100, meanUsedPct: 41,
        week: weekFrom(grid), ahead: aheadFrom(observed, { 0: { firm: 10n * GiB, room: 14n * GiB } }),
      })]}
    />);

    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(cell(container, 3, 14)).toHaveAttribute('data-level', '5');
    expect(cell(container, 3, 14)).toHaveAttribute('data-now', 'true');
    expect(cell(container, 0, 2)).toHaveAttribute('data-level', '0');
    expect(cell(container, 1, 9)).toHaveAttribute('data-level', '3');
    expect(cell(container, 1, 10)).toHaveAttribute('data-level', 'none');

    expect(container.querySelector('.usage-heatmap__readout')).toBeNull();

    fireEvent.click(cell(container, 1, 9));
    const readout = container.querySelector('.usage-heatmap__readout');
    expect(readout).toHaveTextContent('Monday 09:00: firm use reached 45% of GPU 0 at most.');
    expect(cell(container, 1, 9)).toHaveAttribute('data-selected', 'true');

    fireEvent.click(cell(container, 0, 3));
    expect(readout).toHaveTextContent('Sunday 03:00: no history for this hour yet. It is inside the quiet hours.');

    const [nowCell, , , laterCell] = forecastCells(container);
    if (!nowCell || !laterCell) throw new Error('forecast cells missing');
    expect(nowCell).toHaveAttribute('data-level', '3');
    fireEvent.click(nowCell);
    expect(readout).toHaveTextContent('This hour (14:00): expected firm use 10.0 GiB, leaving 14.0 GiB for deferred work.');
    fireEvent.click(laterCell);
    expect(readout).toHaveTextContent('17:00: no history for this hour, so deferred work follows the quiet hours (23:00–07:00).');
    expectNoMissingValueText(container);
  });

  it('chooses one pool at a time with a segmented control', () => {
    render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[
        poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB, ahead: aheadFrom(observed) }),
        poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, ahead: aheadFrom(observed) }),
      ]}
    />);
    const group = screen.getByRole('group', { name: 'Pool to show' });
    expect(within(group).getByRole('button', { name: 'GPU 0' })).toHaveAttribute('aria-pressed', 'true');
    expect(within(group).getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getAllByRole('grid')).toHaveLength(1);

    fireEvent.click(within(group).getByRole('button', { name: 'Memory' }));
    expect(within(group).getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'true');
    expect(screen.getByRole('grid', { name: /Hourly firm use of Memory/ })).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('No history for Memory yet.');
  });

  it('pairs the week rhythm with the forecast room and expands the full week', () => {
    const week = Array.from({ length: 7 }, () => [
      ...Array.from({ length: 6 }, () => 10),
      ...Array.from({ length: 6 }, () => 60),
      ...Array.from({ length: 6 }, () => 90),
      ...Array.from({ length: 6 }, () => 30),
    ]);
    const { container } = render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[poolUsage({
        pool: 'ram', resourceKind: 'ram', total: 64n * GiB, hours: 168, peakUsedPct: 90, meanUsedPct: 47,
        now: { measured: 30n * GiB, used: 30n * GiB, held: 0n, firm: 30n * GiB, free: 34n * GiB },
        week: weekFrom(week), ahead: aheadFrom(observed, { 0: { firm: 50n * GiB, room: 14n * GiB }, 1: { firm: 44n * GiB, room: 20n * GiB } }),
      })]}
    />);

    expect(screen.getByRole('heading', { name: 'Memory · when it is busy' })).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Memory forecast room' })).toBeInTheDocument();
    expect(screen.getByText(/2 of 24 hours known/)).toBeInTheDocument();
    expect(screen.getByRole('img', { name: /Memory forecast room for the next 24 hours/ })).toBeInTheDocument();
    expect(screen.getByText(/Quietest window/)).toHaveTextContent('00:00–06:00 · 10% firm');
    expect(screen.getByText(/Busiest window/)).toHaveTextContent('12:00–18:00 · 90% firm');
    expect(screen.getByText(/Lowest forecast room/)).toHaveTextContent('14.0 GiB');
    expect(screen.getByText(/Unknown hours/)).toHaveTextContent('22');
    expect(screen.getByText(/47% accounted now · 34.0 GiB free/)).toBeInTheDocument();

    const toggle = screen.getByRole('button', { name: 'Expand full week' });
    expect(toggle).toHaveAttribute('aria-expanded', 'false');
    expect(container.querySelector('.usage-heatmap__week')).not.toHaveClass('usage-heatmap__week--expanded');
    fireEvent.click(toggle);
    expect(screen.getByRole('button', { name: 'Hide full week' })).toHaveAttribute('aria-expanded', 'true');
    expect(container.querySelector('.usage-heatmap__week')).toHaveClass('usage-heatmap__week--expanded');
    expectNoMissingValueText(container);
  });

  it('fills every hour at the ceiling when the pool was full all week', () => {
    const full = Array.from({ length: 7 }, () => Array.from({ length: 24 }, () => 100));
    const { container } = render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16_000n, hours: 168, peakUsedPct: 100, meanUsedPct: 100, week: weekFrom(full), ahead: aheadFrom(observed, { 0: { firm: 16_000n, room: 0n } }) })]}
    />);
    expect(weekCells(container).every(td => td.getAttribute('data-level') === '5')).toBe(true);
    expect(container.querySelector('.usage-heatmap__readout')).toBeNull();
    fireEvent.click(weekCells(container)[0] as HTMLElement);
    expect(container.querySelector('.usage-heatmap__readout')).toHaveTextContent('firm use reached 100% of CPU at most');
    expectNoMissingValueText(container);
  });

  it('selects weekly and forecast readings with grid and listbox keyboard controls', () => {
    const grid = withHours(emptyWeek(), [[3, 14, 60]]);
    const { container } = render(<UsageHeatmap clock={sameClock}
      quietHours="23:00-07:00"
      observedAt={observedAt}
      pools={[poolUsage({
        pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 24n * GiB,
        week: weekFrom(grid), ahead: aheadFrom(observed, { 0: { firm: 10n * GiB, room: 14n * GiB } }),
      })]}
    />);

    const weeklyGrid = screen.getByRole('grid', { name: 'Hourly firm use of GPU 0, Monday through Sunday' });
    fireEvent.keyDown(weeklyGrid, { key: 'ArrowRight' });
    expect(container.querySelector('.usage-heatmap__readout')).toHaveTextContent('Wednesday 15:00: no history for this hour yet.');
    fireEvent.keyDown(weeklyGrid, { key: 'ArrowDown' });
    expect(container.querySelector('.usage-heatmap__readout')).toHaveTextContent('Thursday 15:00: no history for this hour yet.');
    const activeWeek = container.querySelector('tbody td[aria-selected="true"]');
    expect(weeklyGrid).toHaveAttribute('aria-activedescendant', activeWeek?.id);

    const forecast = screen.getByRole('listbox', { name: /Forecast firm use of GPU 0/ });
    fireEvent.keyDown(forecast, { key: 'ArrowRight' });
    expect(container.querySelector('.usage-heatmap__readout')).toHaveTextContent('15:00: no history for this hour');
    const activeForecast = container.querySelector('.usage-heatmap__ahead-cells [aria-selected="true"]');
    expect(forecast).toHaveAttribute('aria-activedescendant', activeForecast?.id);
    fireEvent.keyDown(forecast, { key: 'End' });
    expect(forecast).toHaveAttribute('aria-activedescendant', activeForecast?.id.replace(/ahead-1$/, 'ahead-23'));
  });

  it('names the policy when the quiet hours cannot be read, and handles no pools', () => {
    const { container, rerender } = render(<UsageHeatmap clock={sameClock} quietHours="" observedAt="" pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', total: 0n })]} />);
    expect(screen.getByRole('status')).toHaveTextContent('deferred work waits for the quiet hours set in capacity policy.');
    expect(container.querySelector('tfoot')).toBeNull();
    expectNoMissingValueText(container);

    rerender(<UsageHeatmap clock={sameClock} quietHours="23:00-07:00" observedAt={observedAt} pools={[]} />);
    expect(screen.getByText(/No usage recorded yet/)).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it("marks the machine's current hour, not the reader's, when they are in different zones", () => {
    // 15:30 UTC on Thursday 10 December 2026. The machine is seven hours ahead
    // of whatever zone this test runs in, so the two clocks always disagree.
    const at = new Date(Date.UTC(2026, 11, 10, 15, 30));
    const readerOffset = -at.getTimezoneOffset() * 60;
    const machine = { zone: 'MCH', offsetSeconds: readerOffset + 7 * 3600 };
    const there = new Date(at.getTime() + machine.offsetSeconds * 1000);
    const pad = (hour: number) => String(hour).padStart(2, '0');
    const ahead = aheadFrom(at).map((hour, index) => ({ ...hour, hour: new Date(Date.UTC(2026, 11, 10, 15 + index)).toISOString() }));

    const { container } = render(<UsageHeatmap
      clock={machine}
      quietHours="23:00-07:00"
      observedAt={at.toISOString()}
      pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, ahead })]}
    />);

    const marked = Array.from(container.querySelectorAll('tbody td[data-now]'));
    expect(marked).toHaveLength(1);
    expect(marked[0]).toHaveAttribute('data-weekday', String(there.getUTCDay()));
    expect(marked[0]).toHaveAttribute('data-hour', String(there.getUTCHours()));
    expect(cell(container, at.getDay(), at.getHours())).not.toHaveAttribute('data-now');
    expect(container.querySelector(`thead th[data-now]`)).toHaveTextContent(pad(there.getUTCHours()));

    // Forecast labels read on the machine's clock too: six hours on is its hour + 6.
    const axis = Array.from(container.querySelectorAll('.usage-heatmap__ahead-axis li')).map(li => li.textContent);
    expect(axis[6]).toBe(`${pad((there.getUTCHours() + 6) % 24)}:00`);
    const firstForecastCell = forecastCells(container).at(0);
    if (!firstForecastCell) throw new Error('Expected a forecast cell');
    fireEvent.click(firstForecastCell);
    expect(container.querySelector('.usage-heatmap__readout')).toHaveTextContent(`This hour (${pad(there.getUTCHours())}:00)`);
    expectNoMissingValueText(container);
  });
});
