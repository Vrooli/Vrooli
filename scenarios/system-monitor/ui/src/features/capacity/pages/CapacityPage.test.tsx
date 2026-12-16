import { describe, expect, it, vi, beforeEach } from 'vitest';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { CapacityPage, WorkloadsPage, HistoryPage } from './CapacityPage';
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
import { expectNoMissingValueText } from '../../../test-utils/renderedText';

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

const observed = new Date(2026, 11, 9, 14, 30);
const usage = usageResponse({
  observedAt: observed.toISOString(),
  // The machine on the reader's own clock; the other-zone case is its own test.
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

describe('CapacityPage', () => {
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

  it('answers the page questions in order: now, when busy, waiting, claims, policy', async () => {
    // provider-free-exception: page uses local fetch adapters and no shared provider context.
    const { container } = render(<CapacityPage />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'GPU 0 memory' })).toBeInTheDocument());
    expect(screen.getByText(/Usage snapshot ·/)).toBeInTheDocument();
    expect(container).not.toHaveTextContent(/claims refresh every|usage record, queue and who is using it every minute/i);
    await waitFor(() => expect(screen.getByLabelText(/Admission enforcement mode/)).toBeInTheDocument());
    expect(screen.getByLabelText('Idle claim grace period')).toHaveAttribute('data-rcl-input', 'true');
    const headings = screen.getAllByRole('heading', { level: 3 }).map(heading => heading.textContent);
    expect(headings).toEqual(['Right now', 'When it is busy', 'Waiting work', 'Claims', 'GPU use against claims', 'Policy levers']);
    // The GPU's pool row carries the device name the overview reported; GPUs read first.
    expect(screen.getByText('NVIDIA RTX')).toBeInTheDocument();
    const poolTitles = screen.getAllByRole('heading', { level: 4 }).map(heading => heading.textContent);
    expect(poolTitles.indexOf('GPU 0 memory')).toBeLessThan(poolTitles.indexOf('Memory'));
    expect(fetchCapacityConsumers).not.toHaveBeenCalled();
    // One heat map at a time, chosen by pool.
    expect(screen.getAllByRole('grid', { name: /Hourly firm use/ })).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'GPU 0' })).toHaveAttribute('aria-pressed', 'true');
    // Waiting work in words.
    expect(screen.getByText('Waiting for a quiet stretch')).toBeInTheDocument();

    // Claim row
    expect(screen.getByText(/resource\/whisper/)).toBeInTheDocument();
    // Sizing evidence sits under the claims, folded.
    const evidence = screen.getByText('Evidence: 2 measurements (1 in part)').closest('details');
    expect(evidence).not.toHaveAttribute('open');
    // Machine and reader share a clock here, so no zone note.
    expect(container).not.toHaveTextContent("machine's local time");
    // Unclaimed finding warning
    expect(screen.getByText(/unclaimed GPU consumer/i)).toBeInTheDocument();
    // Policy levers
    expect(screen.getByLabelText(/Admission enforcement mode/)).toHaveAttribute('data-variant', 'field');
    expect(screen.getByLabelText(/Idle claim grace period/)).toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it('shows the capacity timeline and switches between plan views', async () => {
    const user = userEvent.setup();
    render(<CapacityPage />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'Memory · GiB' })).toBeInTheDocument());
    expect(screen.queryByText('Where can this run?')).toBeNull();
    expect(screen.getByRole('slider', { name: 'Inspect capacity timeline' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Compare machines' })).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Run history' }));
    expect(screen.getByRole('heading', { name: 'Estimate accuracy' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Right now' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Compare machines' })).toBeNull();

    await user.click(screen.getByRole('button', { name: 'Timeline' }));
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Right now' })).toBeInTheDocument());
    expect(screen.queryByText('Where can this run?')).toBeNull();
  });

  it('keeps the claims and policy when the usage record and queue cannot be read', async () => {
    vi.mocked(fetchCapacityUsage).mockRejectedValue(new Error('capacity store does not keep a usage record'));
    vi.mocked(fetchCapacityQueue).mockRejectedValue(new Error('queue database locked'));
    const { container } = render(<CapacityPage />);

    await waitFor(() => expect(screen.getByText('Usage record unavailable')).toBeInTheDocument());
    expect(screen.getByText(/capacity store does not keep a usage record/)).toBeInTheDocument();
    expect(screen.getByText('Queue unavailable')).toBeInTheDocument();
    expect(screen.getByText(/queue database locked/)).toBeInTheDocument();
    // Keep device identity and claims without inventing a usage reading.
    expect(screen.getByRole('heading', { name: 'Capacity unavailable' })).toBeInTheDocument();
    expect(screen.getByText(/Measured on device/)).toHaveTextContent('13.0 GiB. Available capacity is unknown.');
    await waitFor(() => expect(screen.getByText(/resource\/whisper/)).toBeInTheDocument());
    expect(screen.queryByRole('heading', { name: 'When it is busy' })).not.toBeInTheDocument();
    expectNoMissingValueText(container);
  });

  it("says once that times are the machine's when the reader's clock differs", async () => {
    // The machine is three and a half hours ahead of whatever zone this runs in.
    const offset = -observed.getTimezoneOffset() * 60 + 3.5 * 3600;
    vi.mocked(fetchCapacityUsage).mockResolvedValue(usageResponse({ ...usage, zone: 'MCH', utcOffsetSeconds: offset }));
    const { container } = render(<CapacityPage />);

    await waitFor(() => expect(screen.getByRole('heading', { name: 'When it is busy' })).toBeInTheDocument());
    const sign = offset < 0 ? '\u2212' : '+';
    const minutes = Math.abs(offset) / 60;
    const rest = minutes % 60;
    const amount = `${String(Math.floor(minutes / 60))}${rest ? `:${String(rest).padStart(2, '0')}` : ''}`;
    const expected = offset === 0 ? "Times are the machine's local time, UTC (MCH)." : `Times are the machine's local time, UTC${sign}${amount} (MCH).`;
    expect(screen.getByText(expected)).toBeInTheDocument();
    expect(container.textContent?.split("machine's local time")).toHaveLength(2);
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

  it('keeps the claims when the sizing evidence cannot be read', async () => {
    vi.mocked(fetchCapacityFootprints).mockRejectedValue(new Error('footprint store locked'));
    render(<CapacityPage />);
    await waitFor(() => expect(screen.getByText('Sizing evidence unavailable')).toBeInTheDocument());
    expect(screen.getByText(/footprint store locked/)).toBeInTheDocument();
    expect(screen.getByText(/resource\/whisper/)).toBeInTheDocument();
  });

  it('surfaces sensing-unavailable findings honestly', async () => {
    vi.mocked(fetchCapacityOverview).mockResolvedValue(create(GetCapacityOverviewResponseSchema, {
      success: true,
      sensingAvailable: false,
      warnings: ['nvidia-smi binary not found'],
      gpus: [],
      claims: [],
    }));
    // provider-free-exception: page uses local fetch adapters and no shared provider context.
    render(<CapacityPage />);

    await waitFor(() =>
      expect(screen.getByText(/consumer status is unknown/i)).toBeInTheDocument(),
    );
    expect(screen.getByText(/nvidia-smi binary not found/i)).toBeInTheDocument();
    // The page must NOT claim the host has no GPU when it could not look. An
    // empty list under unavailable sensing is blindness, not a finding, and
    // this assertion previously required the page to state the opposite.
    expect(screen.queryByText(/No GPUs detected/i)).not.toBeInTheDocument();
    expect(screen.getByText(/GPU contention unreadable/i)).toBeInTheDocument();
    expect(screen.getByText(/No GPU probe answered on this host/i)).toBeInTheDocument();
  });

  it('separates a failed request from a sensing warning', async () => {
    // These were previously the same neutral card, so a request that failed
    // outright and a reading that came back with caveats looked identical.
    vi.mocked(fetchCapacityOverview).mockRejectedValue(new Error('capacity backend unreachable'));
    render(<CapacityPage />);

    await waitFor(() =>
      expect(screen.getByRole('alert')).toHaveTextContent(/Capacity request failed/i),
    );
    expect(screen.getByText(/capacity backend unreachable/i)).toBeInTheDocument();
  });

  it('shows sensing warnings as caution when sensing itself did work', async () => {
    vi.mocked(fetchCapacityOverview).mockResolvedValue(create(GetCapacityOverviewResponseSchema, {
      success: true,
      sensingAvailable: true,
      warnings: ['gpu 1 reported no serial'],
      gpus: [],
      claims: [],
    }));
    render(<CapacityPage />);

    await waitFor(() => expect(screen.getByText(/Sensing warnings/i)).toBeInTheDocument());
    expect(screen.getByText('Sensing warnings').closest('[data-rcl-alert]')).toHaveAttribute('data-tone', 'warning');
    expect(screen.getByText(/gpu 1 reported no serial/i)).toBeInTheDocument();
    // Sensing worked and returned nothing, so an empty list IS a finding here
    // and the honest message is the one that states it.
    expect(screen.getByText(/No GPUs detected on this host/i)).toBeInTheDocument();
    expect(screen.queryByText(/GPU contention unreadable/i)).not.toBeInTheDocument();
  });

  it('keeps policy recovery available in the shared danger notice', async () => {
    const user = userEvent.setup();
    vi.mocked(fetchCapacityPolicy).mockRejectedValueOnce(new Error('policy backend unreachable'));
    render(<CapacityPage />);

    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent('Policy refresh failed'));
    await user.click(screen.getByRole('button', { name: 'Retry policy read' }));
    await waitFor(() => { expect(fetchCapacityPolicy).toHaveBeenCalledTimes(2); });
    expect(screen.queryByText('Policy refresh failed')).not.toBeInTheDocument();
  });

  it('saves a policy lever change', async () => {
    const user = userEvent.setup();
    // provider-free-exception: page uses local fetch adapters and no shared provider context.
    render(<CapacityPage />);

    await waitFor(() => expect(screen.getByLabelText(/Admission enforcement mode/)).toBeInTheDocument());

    const select = screen.getByLabelText(/Admission enforcement mode/);
    await user.selectOptions(select, 'on');
    const policyField = select.closest<HTMLElement>('.policy-lever-field');
    if (!policyField) throw new Error('Expected the policy control to have its own review row');
    const review = within(policyField);
    await user.click(review.getByRole('button', { name: 'Review' }));
    const reviewPanel = review.getByRole('group', { name: 'Review Admission enforcement mode' });
    expect(reviewPanel).toHaveAttribute('data-rcl-card');
    expect(reviewPanel).toHaveAttribute('data-variant', 'inset');
    expect(reviewPanel).toHaveTextContent('Current advisory');
    expect(reviewPanel).toHaveTextContent('New on');
    await user.click(review.getByRole('button', { name: 'Save' }));

    await waitFor(() => { expect(vi.mocked(setCapacityPolicy)).toHaveBeenCalledWith('enforce', 'on', expect.any(AbortSignal)); });
  });

  it('shows an error banner when the overview fetch fails', async () => {
    vi.mocked(fetchCapacityOverview).mockRejectedValue(new Error('boom'));
    // provider-free-exception: page uses local fetch adapters and no shared provider context.
    render(<CapacityPage />);
    await waitFor(() => expect(screen.getByRole('alert')).toHaveTextContent(/boom|Failed to load/i));
  });
});
