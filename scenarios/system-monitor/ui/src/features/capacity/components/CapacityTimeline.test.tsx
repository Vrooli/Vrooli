import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { CapacityTimeline } from './CapacityTimeline';
import { blankJob, type EvaluatedJob } from '../scheduleModel';

const observedAt = '2026-12-15T14:30:00Z';
const clock = { zone: 'UTC', offsetSeconds: 0 };
const hour = (at: string) => ({ hour: at, samples: 5n, total: 32n * GiB, usedMean: 18n * GiB, usedPeak: 24n * GiB, firmPeak: 20n * GiB, heldPeak: 8n * GiB });

const memoryPool = poolUsage({
  pool: 'ram',
  resourceKind: 'ram',
  total: 32n * GiB,
  recentHours: [
    hour('2026-12-15T13:00:00Z'),
    { ...hour('2026-12-15T14:00:00Z'), usedPeak: 26n * GiB, firmPeak: 22n * GiB, heldPeak: 10n * GiB },
  ],
  ahead: [
    { hour: '2026-12-15T14:00:00Z', known: true, firm: 16n * GiB, room: 16n * GiB },
    { hour: '2026-12-15T15:00:00Z', known: true, firm: 20n * GiB, room: 12n * GiB },
    { hour: '2026-12-15T16:00:00Z', known: false, firm: 0n, room: 0n },
  ],
});

const cpuPool = poolUsage({
  pool: 'cpu',
  resourceKind: 'cpu',
  total: 16000n,
  recentHours: [{
    hour: '2026-12-15T14:00:00Z', samples: 5n, total: 16000n, usedMean: 5000n, usedPeak: 9000n, firmPeak: 8000n, heldPeak: 4000n,
  }],
  ahead: [{ hour: '2026-12-15T14:00:00Z', known: true, firm: 6000n, room: 10000n }],
});

const gpuPool = poolUsage({
  pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 16n * GiB,
});

const job: EvaluatedJob = {
  job: blankJob({ id: 'nightly', name: 'Nightly build' }),
  demand: { cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 },
  issues: [],
  handoffReady: false,
  fit: { status: 'idle' },
  nowStatus: 'unchecked',
  forecastStatus: 'room',
  start: Date.parse('2026-12-15T15:00:00Z'),
  pinned: false,
  afterPassed: false,
  occurrences: [{ start: Date.parse('2026-12-15T15:00:00Z'), end: Date.parse('2026-12-15T16:00:00Z'), status: 'room' }],
  nextOccurrences: [Date.parse('2026-12-15T15:00:00Z')],
};

describe('CapacityTimeline', () => {
  it('shows recorded hours, forecast gaps, a selected job and its job lane', () => {
    const select = vi.fn();
    render(<CapacityTimeline observedAt={observedAt} clock={clock} pools={[memoryPool, cpuPool]}
      jobs={[job]} selectedJobId="nightly" onSelectJob={select} summary={{ headline: 'Next opening Tue 15:00', detail: 'Nightly build can start then.' }} />);

    expect(screen.getByText('Next opening Tue 15:00')).toBeInTheDocument();
    expect(screen.getByText('Nightly build can start then.')).toBeInTheDocument();
    expect(screen.getByRole('heading', { name: 'Memory · GiB' })).toBeInTheDocument();
    const slider = screen.getByRole('slider', { name: 'Inspect capacity timeline' });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Reserved: 10.0 GiB'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Accounted for: 26.0 GiB'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Cannot yield: 22.0 GiB'));
    expect(document.querySelector('.plan-timeline__now')).toHaveTextContent('Now · 14:30');

    fireEvent.change(slider, { target: { value: '6' } });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Plan · forecast'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Forecast room: 12.0 GiB'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Scheduled: 8.00 GiB'));

    fireEvent.change(slider, { target: { value: '7' } });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Forecast unknown'));
    expect(screen.getByText(/Gaps are not zero/)).toBeVisible();

    const laneJob = screen.getByRole('button', { name: /Nightly build, 15:00–16:00, room forecast/ });
    expect(laneJob).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(laneJob);
    expect(select).toHaveBeenCalledWith('nightly');

    fireEvent.click(screen.getByRole('button', { name: 'CPU' }));
    expect(screen.getByRole('heading', { name: 'CPU · cores' })).toBeInTheDocument();
    expect(screen.getByRole('slider', { name: 'Inspect capacity timeline' })).toHaveAttribute('aria-valuetext', expect.stringContaining('cores'));
    expect(screen.getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'false');
  });

  it('offers GPU memory only for recorded GPU pools and states an empty record honestly', () => {
    const { rerender } = render(<CapacityTimeline observedAt={observedAt} pools={[memoryPool, gpuPool]} />);
    expect(screen.getByRole('button', { name: 'GPU memory' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'CPU' })).toBeNull();
    expect(screen.queryByRole('group', { name: 'Planned jobs on the timeline' })).toBeNull();

    rerender(<CapacityTimeline observedAt={observedAt} pools={[]} />);
    expect(screen.getByRole('heading', { name: 'Capacity timeline' })).toBeInTheDocument();
    expect(screen.getByText(/No usage record is available yet/)).toBeInTheDocument();
  });

  it('shows an empty job lane when the plan has no jobs yet', () => {
    render(<CapacityTimeline observedAt={observedAt} clock={clock} pools={[memoryPool]} jobs={[]} summary={{ headline: 'Add a job', detail: 'Nothing is reserved.' }} />);
    expect(screen.getByRole('group', { name: 'Planned jobs on the timeline' })).toBeInTheDocument();
    expect(screen.getByText('Plan a job and it will appear here.')).toBeInTheDocument();
  });
});
