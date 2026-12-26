import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import axe from 'axe-core';
import { ReconcileCapacityResponseSchema } from '../../../shared/api/proto-contracts/capacity';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { GiB, claim, emptyWeek, poolUsage, weekFrom } from '../../../test-utils/factories/capacity';
import { expectNoMissingValueText } from '../../../test-utils/renderedText';
import type { CapacityOverview, GpuCapacity } from '../types';
import { CapacityInsights } from './CapacityInsights';

const clock = { zone: 'UTC', offsetSeconds: 0 };

const week = Array.from({ length: 7 }, () => [
  ...Array.from({ length: 6 }, () => 12),
  ...Array.from({ length: 6 }, () => 65),
  ...Array.from({ length: 6 }, () => 88),
  ...Array.from({ length: 6 }, () => 30),
]);

const memory = poolUsage({
  pool: 'ram', resourceKind: 'ram', total: 64n * GiB,
  now: { measured: 20n * GiB, used: 20n * GiB, held: 0n, firm: 18n * GiB, free: 44n * GiB },
  week: weekFrom(week),
  ahead: [
    { hour: '2026-12-15T14:00:00Z', known: true, firm: 40n * GiB, room: 24n * GiB },
    { hour: '2026-12-15T17:00:00Z', known: true, firm: 50n * GiB, room: 14n * GiB },
  ],
});

const gpu = poolUsage({
  pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: 16n * GiB,
  now: { measured: 9n * GiB, used: 10n * GiB, held: 1n * GiB, firm: 10n * GiB, free: 6n * GiB },
});

const overview = {
  claims: [
    claim({ claimId: 'a', ownerId: 'ollama', resourceKind: 'vram', gpuIndex: 0, amountBytes: 6n * GiB, priorityTier: 'service', protected: true, yieldWhenIdle: true, activityState: 'active', idleReclaimState: 'warm_idle' }),
    claim({ claimId: 'b', ownerId: 'image-tools', ownerKind: 'scenario', resourceKind: 'ram', gpuIndex: undefined, amountBytes: 4n * GiB, priorityTier: 'batch', yieldWhenIdle: true, activityState: 'active', idleReclaimState: 'cold_idle' }),
  ],
} as unknown as CapacityOverview;

const reconciliation = create(ReconcileCapacityResponseSchema, {
  success: true,
  findings: [
    { class: 'unclaimed', ownerId: 'rogue-proc', processName: 'rogue-proc', gpuIndex: 0, pid: 4821, observedBytes: 2n * GiB, severity: 'warn', message: 'No reservation' },
    { class: 'over_claim', ownerId: 'ollama', processName: 'ollama', gpuIndex: 0, pid: 0, pids: [11, 12], observedBytes: 8n * GiB, claimedBytes: 6n * GiB, severity: 'warn', message: 'Over reserved' },
    { class: 'claimed', ownerId: 'whisper', processName: 'whisper', gpuIndex: 0, pid: 5, observedBytes: 1n * GiB, severity: 'info', message: 'Matches reservation' },
  ],
});

describe('CapacityInsights', () => {
  it('explains reservations, GPU use to review and good timing in plain words', async () => {
    const { container } = render(<CapacityInsights
      overview={overview}
      reconciliation={reconciliation}
      reconciliationError={null}
      sensingAvailable
      pools={[memory, gpu]}
      gpus={[] as GpuCapacity[]}
      clock={clock}
    />);

    expect(screen.getByRole('heading', { name: 'Reserved space' })).toBeInTheDocument();
    const ollama = screen.getByTitle('resource/ollama').closest('li');
    expect(ollama).toHaveTextContent('ollama');
    expect(ollama).toHaveTextContent('Service · kept while active · idle, still protected');
    expect(ollama).toHaveTextContent('6.00 GiB');
    expect(ollama).toHaveTextContent('GPU 0');
    const tools = screen.getByTitle('scenario/image-tools').closest('li');
    expect(tools).toHaveTextContent('Batch · gives way when idle · idle, can be reclaimed');
    expect(tools).toHaveTextContent('4.00 GiB');

    expect(screen.getByRole('heading', { name: 'GPU use to review' })).toBeInTheDocument();
    expect(screen.getByText('rogue-proc', { selector: 'strong' })).toBeInTheDocument();
    expect(screen.getByText(/PID 4821 · not reserved/)).toBeInTheDocument();
    expect(screen.getByText(/2 processes · more than reserved/)).toBeInTheDocument();
    expect(screen.getByText('reserved 6.00 GiB')).toBeInTheDocument();
    expect(screen.queryByText('whisper')).not.toBeInTheDocument();

    expect(screen.getByRole('heading', { name: 'Good times for heavy work' })).toBeInTheDocument();
    expect(screen.getByText('Tightest now')).toBeInTheDocument();
    expect(screen.getByText(/GPU 0 · 63% used · 6.00 GiB free/)).toBeInTheDocument();
    expect(screen.getByText('Most headroom now')).toBeInTheDocument();
    expect(screen.getByText(/Memory · 31% used · 44.0 GiB free/)).toBeInTheDocument();
    expect(screen.getByText(/Memory · 00:00–06:00 · 12% used/)).toBeInTheDocument();
    expect(screen.getByText('Most room next 24 h')).toBeInTheDocument();
    expect(screen.getByText(/Memory · 14:00 · 24.0 GiB free/)).toBeInTheDocument();
    expect(screen.getByText('Tightest forecast hour')).toBeInTheDocument();
    expect(screen.getByText(/Memory · 17:00 · 14.0 GiB free/)).toBeInTheDocument();

    expect((await axe.run(container)).violations).toEqual([]);
    expectNoMissingValueText(container);
  });

  it('stays honest with no reservations, no GPU or unreadable sensing', () => {
    const { container, rerender } = render(<CapacityInsights
      overview={null}
      reconciliation={null}
      reconciliationError={null}
      sensingAvailable
      pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, week: weekFrom(emptyWeek()) })]}
      gpus={[]}
      clock={clock}
    />);
    expect(screen.getByText(/Nothing has reserved space yet/)).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'GPU use to review' })).not.toBeInTheDocument();
    expect(screen.getByText(/current reading unavailable/)).toBeInTheDocument();
    expect(screen.getByText(/Weekly pattern/)).toBeInTheDocument();

    rerender(<CapacityInsights
      overview={null}
      reconciliation={null}
      reconciliationError={null}
      sensingAvailable={false}
      pools={[poolUsage({ pool: 'ram', resourceKind: 'ram', total: 64n * GiB, week: weekFrom(emptyWeek()) })]}
      gpus={[]}
      clock={clock}
    />);
    expect(screen.getByRole('heading', { name: 'GPU use to review' })).toBeInTheDocument();
    expect(screen.getByText(/GPU usage can’t be read on this host right now/)).toBeInTheDocument();

    rerender(<CapacityInsights
      overview={null}
      reconciliation={null}
      reconciliationError="reconcile failed"
      sensingAvailable
      pools={[gpu]}
      gpus={[]}
      clock={clock}
    />);
    expect(screen.getByText(/Couldn’t check GPU activity right now/)).toBeInTheDocument();
    expectNoMissingValueText(container);
  });
});
