import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { blankJob, type EvaluatedJob } from '../scheduleModel';
import { ScheduleBoard } from './ScheduleBoard';

const observedAt = '2026-12-15T14:30:00Z';
const currentHour = Date.parse('2026-12-15T14:00:00Z');
const clock = { zone: 'UTC', offsetSeconds: 0 };
const HOUR = 3_600_000;

function poolsWith(unknownHour?: number) {
  const ahead = (room: number) => Array.from({ length: 24 }, (_, index) => ({
    hour: new Date(currentHour + index * HOUR).toISOString(),
    known: unknownHour === undefined || index !== unknownHour,
    firm: 0n,
    room: BigInt(room) * GiB,
  }));
  const recent = [{
    hour: '2026-12-15T14:00:00Z', samples: 5n, total: 64n * GiB,
    usedMean: 20n * GiB, usedPeak: 24n * GiB, firmPeak: 20n * GiB, heldPeak: 8n * GiB,
  }];
  return [
    poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, recentHours: recent, ahead: ahead(24) }),
    poolUsage({ pool: 'cpu', resourceKind: 'cpu', total: 16000n, ahead: ahead(10) }),
    poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 16n * GiB, ahead: ahead(8) }),
  ];
}

function item(id: string, name: string, overrides: Partial<EvaluatedJob> = {}): EvaluatedJob {
  return {
    job: blankJob({ id, name, command: 'npm run build' }),
    demand: { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 },
    issues: [],
    handoffReady: true,
    fit: { status: 'idle' },
    nowStatus: 'unchecked',
    forecastStatus: 'room',
    start: Date.parse('2026-12-15T15:00:00Z'),
    pinned: false,
    afterPassed: false,
    occurrences: [{ start: Date.parse('2026-12-15T15:00:00Z'), end: Date.parse('2026-12-15T16:00:00Z'), status: 'room' }],
    nextOccurrences: [Date.parse('2026-12-15T15:00:00Z')],
    ...overrides,
  };
}

describe('ScheduleBoard', () => {
  it('shows the multi-series capacity timeline with scheduled load and editable job rows', () => {
    const select = vi.fn();
    const move = vi.fn();
    const add = vi.fn();
    const first = item('first', 'Nightly build');
    const second = item('second', 'Evening run', {
      forecastStatus: 'unknown', start: undefined, occurrences: [], nextOccurrences: [],
    });
    render(<ScheduleBoard pools={poolsWith()} observedAt={observedAt} clock={clock}
      items={[first, second]} activeItemId="first" onSelectJob={select} onMoveJob={move} onAdd={add} />);

    expect(screen.getByLabelText('Schedule preview')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Memory · GiB' })).toBeInTheDocument();
    expect(document.querySelector('.plan-timeline__canvas svg')).not.toBeNull();
    expect(screen.getByText('Scheduled load')).toBeInTheDocument();
    const inspect = screen.getByRole('slider', { name: 'Inspect capacity timeline' });
    fireEvent.change(inspect, { target: { value: '6' } });
    expect(inspect).toHaveAttribute('aria-valuetext', expect.stringContaining('Scheduled: 8.00 GiB'));
    expect(screen.getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'true');

    fireEvent.click(screen.getByRole('button', { name: 'CPU' }));
    expect(screen.getByRole('heading', { name: 'CPU · cores' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'CPU' })).toHaveAttribute('aria-pressed', 'true');

    const edit = screen.getByRole('button', { name: /Edit Nightly build/ });
    expect(edit).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(edit);
    expect(select).toHaveBeenCalledWith('first');
    expect(document.querySelectorAll('.schedule-board__block')).toHaveLength(1);
    expect(screen.getByRole('button', { name: /Edit Evening run/ })).toHaveAttribute('aria-pressed', 'false');
    expect(screen.getByText('Forecast unknown', { selector: '.schedule-board__status' })).toBeInTheDocument();
    expect(screen.getByText('Forecast unknown', { selector: '.schedule-board__track-note' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Add another job/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Add another job/ }));
    expect(add).toHaveBeenCalledOnce();
  });

  it('moves a job block with arrow keys and pointer drag and exposes a slider', () => {
    const move = vi.fn();
    render(<ScheduleBoard pools={poolsWith()} observedAt={observedAt} clock={clock}
      items={[item('first', 'Nightly build')]} activeItemId="first" onSelectJob={vi.fn()} onMoveJob={move} />);
    const slider = screen.getByRole('slider', { name: 'Move Nightly build time' });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Tue 15:00'));

    fireEvent.keyDown(slider, { key: 'ArrowRight' });
    expect(move).toHaveBeenLastCalledWith('first', Date.parse('2026-12-15T15:15:00Z'));
    fireEvent.keyDown(slider, { key: 'ArrowLeft' });
    expect(move).toHaveBeenLastCalledWith('first', Date.parse('2026-12-15T14:45:00Z'));

    slider.getBoundingClientRect = () => ({
      x: 0, y: 0, left: 0, top: 0, right: 1000, bottom: 40, width: 1000, height: 40, toJSON: () => ({}),
    });
    const xAtHour = (hoursFromHorizonStart: number) => (hoursFromHorizonStart / 29) * 1000;
    fireEvent.pointerDown(slider, { clientX: xAtHour(6), pointerId: 1, button: 0 });
    fireEvent.pointerMove(slider, { clientX: xAtHour(7), pointerId: 1 });
    fireEvent.pointerUp(slider, { clientX: xAtHour(7), pointerId: 1 });
    expect(move).toHaveBeenLastCalledWith('first', Date.parse('2026-12-15T16:00:00Z'));
  });

  it('keeps forecast gaps visible in the capacity timeline', () => {
    render(<ScheduleBoard pools={poolsWith(4)} observedAt={observedAt} clock={clock}
      items={[item('first', 'Nightly build', { occurrences: [], start: undefined, forecastStatus: 'unknown', nextOccurrences: [] })]} onSelectJob={vi.fn()} />);
    expect(screen.getByText('Unknown forecast')).toBeInTheDocument();
    const inspect = screen.getByRole('slider', { name: 'Inspect capacity timeline' });
    fireEvent.change(inspect, { target: { value: '9' } });
    expect(inspect).toHaveAttribute('aria-valuetext', expect.stringContaining('Forecast unknown'));
  });

  it('offers a simple empty planned state and an actual scheduled-work slot', () => {
    const add = vi.fn();
    render(<ScheduleBoard pools={poolsWith()} observedAt={observedAt} clock={clock} items={[]} onAdd={add}
      activeSlot={<div><h3>Scheduled work</h3><p>Nothing queued right now.</p></div>} summary="Next opening Tue 15:00" />);
    expect(screen.getByRole('heading', { name: 'Scheduled work' })).toBeInTheDocument();
    expect(screen.getByText('Nothing queued right now.')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Planned runs' })).toBeInTheDocument();
    expect(screen.getByText('No planned runs.')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Plan a job' }));
    expect(add).toHaveBeenCalledOnce();
  });

  it('keeps the compact composer preview non-interactive', () => {
    const { rerender } = render(<ScheduleBoard compact pools={poolsWith()} observedAt={observedAt} clock={clock}
      items={[item('first', 'Nightly build')]} activeItemId="first" />);
    expect(screen.queryByRole('button', { name: /Edit Nightly build/ })).toBeNull();
    expect(screen.queryByRole('slider', { name: 'Move Nightly build time' })).toBeNull();
    expect(screen.getByText('Nightly build')).toBeInTheDocument();

    rerender(<ScheduleBoard compact pools={[]} observedAt={observedAt} clock={clock} items={[]} />);
    expect(screen.queryByRole('heading', { name: 'Memory · GiB' })).toBeNull();
  });
});
