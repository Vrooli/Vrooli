import { describe, expect, it, vi, beforeEach } from 'vitest';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { WorkloadsPage, HistoryPage } from './CapacityPage';
import {
  GetCapacityOverviewResponseSchema,
  ReconcileCapacityResponseSchema,
  GetCapacityPolicyResponseSchema,
} from '../../../shared/api/proto-contracts';

vi.mock('../api', () => ({
  fetchCapacityOverview: vi.fn(),
  fetchCapacityReconciliation: vi.fn(),
  fetchCapacityUsage: vi.fn(),
  fetchCapacityQueue: vi.fn(),
  fetchCapacityFootprints: vi.fn(),
  fetchCapacityConsumers: vi.fn(),
  fetchCapacityPolicy: vi.fn(),
  setCapacityPolicy: vi.fn(),
}));

import {
  fetchCapacityOverview,
  fetchCapacityReconciliation,
  fetchCapacityUsage,
  fetchCapacityQueue,
  fetchCapacityFootprints,
  fetchCapacityConsumers,
  fetchCapacityPolicy,
  setCapacityPolicy,
} from '../api';
import { aheadFrom, consumer, consumersResponse, deferredJob, footprint, poolUsage, queueResponse, usageResponse, admission } from '../../../test-utils/factories/capacity';

const GiB = 1024 * 1024 * 1024;

const overview = create(GetCapacityOverviewResponseSchema, {
  success: true,
  sensingAvailable: true,
  warnings: [],
  gpus: [
    { index: 0, name: 'NVIDIA RTX', totalBytes: BigInt(16 * GiB), usedBytes: BigInt(13 * GiB), freeBytes: BigInt(3 * GiB), claimedBytes: BigInt(8 * GiB), memoryUtilizationPercent: 81 },
  ],
  claims: [
    { claimId: 'a', ownerKind: 'resource', ownerId: 'whisper', resourceKind: 'vram', gpuIndex: 0, amountBytes: BigInt(7 * GiB), priorityTier: 'interactive', protected: true, status: 'granted', activityState: 'active' },
  ],
});

const reconciliation = create(ReconcileCapacityResponseSchema, {
  success: true,
  findings: [
    { class: 'unclaimed', ownerId: 'rogue-proc', pid: 1234, severity: 'warn', message: 'unclaimed GPU consumer "rogue-proc" holds no capacity claim' },
  ],
});

const policyLevers = create(GetCapacityPolicyResponseSchema, {
  success: true,
  levers: [
    { key: 'enforce', value: 'advisory' },
    { key: 'idle_grace', value: '5m' },
  ],
}).levers;

const observed = new Date(2026, 12 - 1, 9, 14, 30);
const usage = usageResponse({
  observedAt: observed.toISOString(),
  zone: 'TST',
  utcOffsetSeconds: -observed.getTimezoneOffset() * 60,
  since: new Date(2026, 10, 9).toISOString(),
  pools: [
    poolUsage({ pool: 'ram', resourceKind: 'ram', total: BigInt(64 * GiB), now: { used: BigInt(20 * GiB), firm: BigInt(12 * GiB), held: BigInt(8 * GiB), free: BigInt(44 * GiB) }, ahead: aheadFrom(observed) }),
    poolUsage({ pool: 'vram:index-0', resourceKind: 'vram', gpuIndex: 0, total: BigInt(16 * GiB), now: { used: BigInt(14 * GiB), firm: BigInt(10 * GiB), held: BigInt(8 * GiB), free: BigInt(2 * GiB) }, ahead: aheadFrom(observed) }),
  ],
  admissions: [admission({ owner: 'model-forge', pool: 'vram:index-0', granted: 3n, denied: 1n, deniedBy: { insufficient: 1n } })],
});
const consumers = consumersResponse({
  units: 3, claiming: 1, totalMemoryBytes: BigInt(3 * GiB), totalCpuMillis: 1500n, totalTasks: 70n,
  mostCpu: consumer({ kind: 'resource', name: 'ollama', cpuMillis: 1500n }),
  mostTasks: consumer({ kind: 'agent', name: 'session-a', tasks: 40n }),
  consumers: [
    consumer({ scope: '/a', kind: 'resource', name: 'ollama', memoryBytes: BigInt(2 * GiB), cpuMillis: 1500n, claims: 1, claimed: { vram: BigInt(8 * GiB) } }),
    consumer({ scope: '/b', kind: 'agent', name: 'session-a', tasks: 40n, swapBytes: -1n }),
  ],
});
const queue = queueResponse({ waiting: [deferredJob({ owner: 'model-forge', hold: 'busyAhead', reason: 'the GPU is forecast busy' })] });

describe('Workloads and history', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    window.history.replaceState(null, '', '/');
    vi.mocked(fetchCapacityOverview).mockResolvedValue(overview);
    vi.mocked(fetchCapacityReconciliation).mockResolvedValue(reconciliation);
    vi.mocked(fetchCapacityUsage).mockResolvedValue(usage);
    vi.mocked(fetchCapacityQueue).mockResolvedValue(queue);
    vi.mocked(fetchCapacityConsumers).mockResolvedValue(consumers);
    vi.mocked(fetchCapacityFootprints).mockResolvedValue([
      footprint({ resource: 'whisper' }),
      footprint({ resource: 'model-forge', rung: 'operation', partial: true, samples: 12n }),
    ]);
    vi.mocked(fetchCapacityPolicy).mockResolvedValue(policyLevers);
    vi.mocked(setCapacityPolicy).mockResolvedValue(policyLevers);
  });

  it('reads only the workload sample when inspecting owners', async () => {
    const { container } = render(<WorkloadsPage />);
    await screen.findByText('resource:ollama', { selector: '.consumers__name' });
    expect(screen.getByText('resource:ollama', { selector: '.consumers__name' })).toBeInTheDocument();
    await userEvent.setup().click(screen.getByText('resource:ollama', { selector: '.consumers__name' }));
    await waitFor(() => { expect(container).toHaveTextContent('reserves 8.00 GiB GPU memory'); });
    expect(fetchCapacityConsumers).toHaveBeenCalledWith('memory', expect.any(AbortSignal));
    expect(fetchCapacityUsage).not.toHaveBeenCalled();
    expect(fetchCapacityPolicy).not.toHaveBeenCalled();
  });

  it('reads admission history without sensing consumers or fetching policy', async () => {
    const { container } = render(<HistoryPage />);
    await screen.findByText('Requests answered');
    expect(container).toHaveTextContent('Denied 1× because it did not fit.');
    expect(fetchCapacityConsumers).not.toHaveBeenCalled();
    expect(fetchCapacityPolicy).not.toHaveBeenCalled();
  });

  it('aligns pools by elapsed hour, retains gaps, and uses historical capacity across clock changes', async () => {
    const observedAt = '2026-11-01T06:30:00Z';
    const at = (hour: string, total: bigint) => ({ hour, total, samples: 2n, usedMean: 1000n, usedPeak: 2000n });
    vi.mocked(fetchCapacityUsage).mockResolvedValue(usageResponse({ observedAt, pools: [
      poolUsage({ pool: 'cpu', total: 8000n, recentHours: [at('2026-11-01T03:00:00Z', 1500n), at('2026-11-01T05:00:00Z', 4000n), at('2026-11-01T06:00:00Z', 8000n)] }),
      poolUsage({ pool: 'ram', recentHours: [] }),
    ] }));
    const { container } = render(<HistoryPage />);
    await userEvent.setup().click(await screen.findByText('24 hours'));
    const slider = screen.getByRole('slider', { name: 'Inspect recorded hour' });
    const selected = () => container.querySelector('.hourly-columns [data-current=true] i');
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('06:00 UTC'));
    expect(selected()).toHaveStyle({ height: '25%' });
    fireEvent.change(slider, { target: { value: '22' } });
    expect(slider).toHaveAttribute('aria-valuetext', expect.stringContaining('05:00 UTC'));
    expect(selected()).toHaveStyle({ height: '50%' });
    fireEvent.change(slider, { target: { value: '21' } });
    expect(container.querySelectorAll('[data-current=true][data-gap=true]')).toHaveLength(2);
    fireEvent.change(slider, { target: { value: '20' } });
    expect(screen.getByText('Peak exceeded capacity by 0.5 cores')).toBeVisible();
    expect(selected()).toHaveStyle({ height: '100%' });
    expect(fetchCapacityUsage).toHaveBeenCalledExactlyOnceWith(expect.any(AbortSignal), true);
  });

  it('distinguishes the latest sampled hour from the full history and preserves gaps', async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCapacityUsage).mockResolvedValue(usageResponse({ pools: [
      poolUsage({ pool: 'cpu', total: 16000n, hours: 2, meanUsedPct: 40, peakUsedPct: 95,
        lastHour: { hour: observed.toISOString(), total: 8000n, samples: 17n, usedMean: 2000n, usedPeak: 4000n } }),
      poolUsage({ pool: 'ram', hours: 0 }),
    ] }));
    const { container } = render(<HistoryPage />);
    await user.click(await screen.findByText('CPU'));
    expect(screen.getByText('17')).toBeVisible();
    expect(container.querySelector('.capacity-hour__bars .capacity-hour__peak')).toHaveStyle({ width: '50%' });
    await user.click(screen.getByRole('button', { name: 'All recorded hours' }));
    expect(container).toHaveTextContent('2 recorded hours');
    expect(container).toHaveTextContent('Memory · No samples recorded');
    expect(container.querySelector('.capacity-hour__bars .capacity-hour__peak')).toHaveStyle({ width: '95%' });
    expect(fetchCapacityUsage).toHaveBeenCalledTimes(1);
  });

  it('says who is using the machine could not be read, never an empty list', async () => {
    vi.mocked(fetchCapacityConsumers).mockRejectedValue(new Error('cannot read the host units'));
    const { container } = render(<WorkloadsPage />);

    await waitFor(() => expect(screen.getByText('Who is using the machine could not be read')).toBeInTheDocument());
    expect(screen.getByText(/cannot read the host units/)).toBeInTheDocument();
    expect(screen.getByText(/This page cannot say who is using the machine/)).toBeInTheDocument();
    expect(container.querySelector('.consumers')).toBeNull();
    expect(screen.getByRole("button", { name: "Refresh" })).toBeEnabled();
  });

  it('keeps the last reading of the units and says the refresh failed', async () => {
    const user = userEvent.setup();
    render(<WorkloadsPage />);
    await waitFor(() => expect(screen.getByText('resource:ollama', { selector: '.consumers__name' })).toBeInTheDocument());

    vi.mocked(fetchCapacityConsumers).mockRejectedValue(new Error('timed out'));
    await user.click(screen.getByRole('button', { name: 'Tasks' }));
    await waitFor(() => expect(screen.getByText('Who is using the machine could not be read')).toBeInTheDocument());
    expect(screen.getByText(/The last successful reading remains visible/)).toBeInTheDocument();
    expect(screen.getByText('resource:ollama', { selector: '.consumers__name' })).toBeInTheDocument();
  });
});
