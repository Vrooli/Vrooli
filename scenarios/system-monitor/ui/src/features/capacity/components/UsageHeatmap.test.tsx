import { describe, expect, it } from 'vitest';
import { fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { UsageHeatmap } from './UsageHeatmap';
import { GiB, emptyWeek, poolUsage, weekFrom, withHours } from '../../../test-utils/factories/capacity';
import { expectNoA11yViolations } from '../../../test-utils/a11y';

// Wednesday 9 December 2026, 14:30 in the reader's local time.
const observed = new Date(2026, 11, 9, 14, 30);
const readerOffset = -observed.getTimezoneOffset() * 60;
const memory = (week = emptyWeek()) => poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, week: weekFrom(week) });

const show = (props: Partial<Parameters<typeof UsageHeatmap>[0]> = {}) => render(
  <UsageHeatmap pool={memory()} name="Memory" quietHours="23:00-07:00" observedAt={observed.toISOString()} clock={{ zone: 'TST', offsetSeconds: readerOffset }} {...props} />,
);
const readout = (container: HTMLElement) => container.querySelector('[aria-live="polite"]');

describe('When it is usually busy', () => {
  it('names every hour of the week, and never calls an hour without a record idle', () => {
    show({ pool: memory(withHours(emptyWeek(), [[1, 9, 45], [0, 2, 0]])) });

    expect(screen.getAllByRole('gridcell')).toHaveLength(7 * 24);
    expect(screen.getByRole('gridcell', { name: 'Monday 9 AM, 45% in use' })).toBeInTheDocument();
    expect(screen.getByRole('gridcell', { name: 'Sunday 2 AM, 0% in use' })).toBeInTheDocument();
    expect(screen.getByRole('gridcell', { name: 'Monday 10 AM, no record' })).toBeInTheDocument();
  });

  it('reads out an hour that is pressed or reached with the arrow keys', () => {
    const { container } = show({ pool: memory(withHours(emptyWeek(), [[1, 9, 45], [3, 15, 60]])) });
    expect(readout(container)).toBeEmptyDOMElement();

    fireEvent.click(screen.getByRole('gridcell', { name: 'Monday 9 AM, 45% in use' }));
    expect(readout(container)).toHaveTextContent('Monday 9 AM: 45% in use.');

    fireEvent.keyDown(screen.getByRole('grid'), { key: 'ArrowDown' });
    expect(readout(container)).toHaveTextContent('Tuesday 9 AM: no record.');
    expect(screen.getByRole('grid')).toHaveAttribute('aria-activedescendant', screen.getByRole('gridcell', { selected: true }).id);
  });

  it('starts the arrow keys from the hour it is now', () => {
    const { container } = show({ pool: memory(withHours(emptyWeek(), [[3, 15, 60]])) });
    fireEvent.keyDown(screen.getByRole('grid'), { key: 'ArrowRight' });
    expect(readout(container)).toHaveTextContent('Wednesday 3 PM: 60% in use.');
  });

  it('marks today on the computer’s own clock, not the reader’s', () => {
    // Fourteen hours ahead of the reader it is already Thursday there.
    show({ clock: { zone: 'FAR', offsetSeconds: readerOffset + 14 * 3600 } });
    expect(screen.getByRole('rowheader', { name: 'Thu' })).toHaveAttribute('data-now');
    expect(screen.getByRole('rowheader', { name: 'Wed' })).not.toHaveAttribute('data-now');
  });

  it('says when it is quietest once a week is known', () => {
    const night = Array.from({ length: 7 }, () => Array.from({ length: 24 }, (_, hour) => (hour < 6 ? 10 : 70)));
    show({ pool: memory(night) });
    expect(screen.getByText('Quietest from 12 AM to 6 AM.')).toBeInTheDocument();
  });

  it('says when waiting tasks start while there is no record', () => {
    show();
    expect(screen.getByText('Not enough of a record yet. Until there is, tasks that wait for a quiet time start from 11 PM to 7 AM.')).toBeInTheDocument();
  });

  it('leaves the quiet hours out when they aren’t known', () => {
    show({ quietHours: '' });
    expect(screen.getByText('Not enough of a record yet.')).toBeInTheDocument();
  });

  it('is usable with a screen reader', async () => {
    const { container } = show();
    await expectNoA11yViolations(container);
  });
});
