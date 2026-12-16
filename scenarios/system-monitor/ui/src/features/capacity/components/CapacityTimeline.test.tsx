import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, poolUsage } from '../../../test-utils/factories/capacity';
import { CapacityTimeline } from './CapacityTimeline';

const observedAt = '2026-12-15T14:30:00Z';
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

describe('CapacityTimeline', () => {
  it('shows recorded hours, forecast gaps and a proposed job without treating gaps as zero', () => {
    render(<CapacityTimeline observedAt={observedAt} pools={[memoryPool, cpuPool]} demand={{ cpuMillis: 2000, memoryMib: 8192, durationMinutes: 60 }} />);

    expect(screen.getByRole('heading', { name: 'Memory · GiB' })).toBeInTheDocument();
    const slider = screen.getByRole('slider', { name: 'Inspect capacity timeline' });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Reserved'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Accounted for: 26.0 GiB'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Cannot yield: 22.0 GiB'));
    expect(document.querySelector('.plan-timeline__now')).toHaveTextContent('Now');

    fireEvent.change(slider, { target: { value: '12' } });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Plan · forecast'));
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Forecast room: 12.0 GiB'));

    fireEvent.change(slider, { target: { value: '13' } });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('Forecast unknown'));
    expect(screen.getByText(/Gaps are not zero/)).toBeVisible();
    expect(screen.getByText(/Proposed job overlay/)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'CPU' }));
    expect(screen.getByRole('heading', { name: 'CPU · cores' })).toBeInTheDocument();
    expect(screen.getByRole('slider', { name: 'Inspect capacity timeline' })).toHaveAttribute('aria-valuetext', expect.stringContaining('cores'));
    expect(screen.getByRole('button', { name: 'Memory' })).toHaveAttribute('aria-pressed', 'false');
  });

  it('offers GPU memory only for recorded GPU pools and states an empty record honestly', () => {
    const { rerender } = render(<CapacityTimeline observedAt={observedAt} pools={[memoryPool, gpuPool]} />);
    expect(screen.getByRole('button', { name: 'GPU memory' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'CPU' })).toBeNull();

    rerender(<CapacityTimeline observedAt={observedAt} pools={[]} />);
    expect(screen.getByRole('heading', { name: 'Capacity timeline' })).toBeInTheDocument();
    expect(screen.getByText(/No usage record is available yet/)).toBeInTheDocument();
  });
});
