import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { DetailedMetrics, MetricHistory, StorageIOInfo } from '../../../types';
import { DiskDetailView } from './DiskDetailView';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn(), phone: false }));
const activityMocks = vi.hoisted(() => ({ fetchDiskReadActivity: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', async importOriginal => ({
  ...await importOriginal<typeof import('../../../shared/api/apiFetch')>(),
  protoFetch: mocks.protoFetch,
}));
vi.mock('../../../shared/api/proto-contracts/metrics-details', () => ({ parseDiskDetailResponse: vi.fn() }));
vi.mock('../diskReadActivity', () => ({ fetchDiskReadActivity: activityMocks.fetchDiskReadActivity }));
vi.mock('@vrooli/react-component-library/useMediaQuery/1', () => ({ useMediaQuery: () => mocks.phone, useBreakpoint: () => true }));
vi.mock('./MetricDetailViews', async importOriginal => {
  const actual = await importOriginal<typeof import('./MetricDetailViews')>();
  return {
    ...actual,
    MetricLineChart: ({ data, seriesLabel, unit, yDomain }: { data: unknown[]; seriesLabel?: string; unit?: string; yDomain?: unknown }) => <div data-testid="chart" data-series-label={seriesLabel} data-unit={unit} data-y-domain={JSON.stringify(yDomain)}>{data.length} chart points</div>,
  };
});

const timestamp = timestampFromDate(new Date());
const diskResponse = {
  activeMount: '/', depth: 2, timestamp,
  partitions: [
    { mountPoint: '/', device: '/dev/test', filesystemType: 'ext4', usedBytes: BigInt(8), sizeBytes: BigInt(10), availableBytes: BigInt(2), usePercent: 80, sizeHuman: '10 GiB', usedHuman: '8 GiB', availableHuman: '2 GiB', status: 'measured', provenance: 'native statfs', observedAt: timestamp, freshnessBudgetSeconds: 60 },
    { mountPoint: '/data', device: '/dev/data', usedBytes: BigInt(4), sizeBytes: BigInt(10), availableBytes: BigInt(6), usePercent: 40, sizeHuman: '10 GiB', usedHuman: '4 GiB', availableHuman: '6 GiB', status: 'measured', provenance: 'native statfs', observedAt: timestamp, freshnessBudgetSeconds: 60 },
    { mountPoint: '/Volumes/Archive', device: '/dev/external', filesystemType: 'exFAT', usedBytes: BigInt(35), sizeBytes: BigInt(100), availableBytes: BigInt(65), usePercent: 35, sizeHuman: '100 GiB', usedHuman: '35 GiB', availableHuman: '65 GiB', status: 'measured', provenance: 'native statfs', observedAt: timestamp, freshnessBudgetSeconds: 60 },
  ],
  topDirectories: [{ path: '/var', sizeHuman: '2 GiB' }],
  largestFiles: [{ path: '/var/log/app.log', sizeHuman: '60 MiB' }],
  notes: ['scan complete'],
};
const detailedMetrics = {
  timestamp,
  memoryDetails: { diskUsage: { used: BigInt(8), total: BigInt(10), percent: 80, status: 'measured', provenance: 'native statfs', observedAt: timestamp, freshnessBudgetSeconds: 60 } },
  systemDetails: {
    fileDescriptors: { used: 80, max: 100, percent: 80, status: 'measured', provenance: 'linux procfs', observedAt: timestamp },
    inotifyWatchers: { supported: false, status: 'unsupported', reason: 'per-user attribution is unavailable' },
  },
} as unknown as DetailedMetrics;
const storageIO = {
  diskQueueDepth: 0, ioWaitPercent: 0, readMbPerSec: 0, writeMbPerSec: 0,
  diskQueueDepthState: { state: { case: 'unsupportedReason', value: 'Disk queue depth is not collected' } },
  ioWaitState: { state: { case: 'unsupportedReason', value: 'Disk I/O wait is not collected' } },
  readRate: { state: { case: 'measured', value: 2 }, units: 'MB/s', provenance: 'fixture/native', observedAt: timestamp, freshnessSeconds: 0, freshnessBudgetSeconds: 30 },
  writeRate: { state: { case: 'measured', value: 3 }, units: 'MB/s', provenance: 'fixture/native', observedAt: timestamp, freshnessSeconds: 0, freshnessBudgetSeconds: 30 },
} as unknown as StorageIOInfo;
const history = { windowSeconds: 3600, diskRead: [{ timestamp: '2026-01-01T00:00:00Z', value: 1 }], diskWrite: [{ timestamp: '2026-01-01T00:00:00Z', value: 2 }], diskUsage: [{ timestamp: '2026-01-01T00:00:00Z', value: 80 }] } as unknown as MetricHistory;
const openSection = async (title: string) => {
  const summary = screen.getByText(title);
  const details = summary.closest('details');
  if (!details) throw new Error(`Section "${title}" has no disclosure`);
  if (!details.open) fireEvent.click(summary);
  await waitFor(() => expect(details.querySelector('.metric-detail-section__content')).toBeInTheDocument());
};

describe('DiskDetailView', () => {
  beforeEach(() => {
    window.history.replaceState({}, '', '/');
    vi.clearAllMocks();
    mocks.phone = false;
    mocks.protoFetch.mockResolvedValue(diskResponse);
  });

  it('reads only volume health until a directory scan is requested', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ ...diskResponse, depth: 0, topDirectories: [], largestFiles: [] });
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    expect(mocks.protoFetch.mock.calls[0]?.[0]).toBe('/metrics/disk/details?mount=%2F&volumes_only=true');
    expect(window.location.search).not.toContain('disk_depth');
    expect(screen.queryByText('Top directories')).toBeNull();
    expect(screen.queryByText('Largest files')).toBeNull();
    await openSection('Directory scan');
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '3' } });
    expect(mocks.protoFetch).toHaveBeenCalledTimes(1);
    fireEvent.click(screen.getByRole('button', { name: 'Scan directories' }));
    await screen.findByRole('button', { name: 'Refresh Scan' });
    expect(mocks.protoFetch.mock.calls[1]?.[0]).toBe('/metrics/disk/details?mount=%2F&depth=3&limit=8');
    await openSection('Top directories');
    expect(screen.getByText('/var')).toBeVisible();
  });

  it('retries inventory failures without starting a scan', async () => {
    mocks.protoFetch.mockRejectedValueOnce(new Error('Volume read failed'));
    render(<DiskDetailView detailedMetrics={null} metricHistory={null} onBack={vi.fn()} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Retry volumes' }));
    expect(await screen.findByText('Volumes · 3')).toBeVisible();
    expect(mocks.protoFetch.mock.calls[1]?.[0]).toContain('volumes_only=true');
  });

  it('renders disk evidence, mounted volumes, analysis controls, and scan results', async () => {
    window.history.replaceState({}, '', '?disk_depth=2');
    const onBack = vi.fn();
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={onBack} />);
    expect(Array.from(document.querySelectorAll('[data-detail-section]')).slice(0, 3).map(section => section.getAttribute('data-detail-section')))
      .toEqual(['disk-usage-history', 'mounted-volumes', 'disk-io-history']);
    expect(document.querySelector('[data-detail-section="disk-usage-history"] details')).toHaveAttribute('open');
    expect(document.querySelector('[data-detail-section="mounted-volumes"] details')).not.toHaveAttribute('open');
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    expect(screen.getByTestId('chart')).toBeVisible();
    expect(screen.getAllByText('1 chart points')).toHaveLength(1);
    expect(await screen.findByText('Storage')).toBeInTheDocument();
    expect(screen.getByText('80.0% utilized on /')).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Capacity · /' })).not.toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Disk I/O history' })).not.toBeInTheDocument();
    await openSection('Volumes · 3');
    await openSection('Disk I/O history');
    expect(screen.getAllByText('1 chart points')).toHaveLength(2);
    const externalVolume = screen.getByRole('button', { name: /\/Volumes\/Archive/ });
    expect(externalVolume).toHaveTextContent('exFAT');
    expect(externalVolume).toHaveTextContent('35 GiB of 100 GiB used');
    expect(externalVolume).toHaveTextContent('65 GiB available');
    await openSection('Top directories');
    await openSection('Storage overview');
    await openSection('Largest files');
    const diskHeading = screen.getByTestId('metric-detail-heading-disk');
    expect(diskHeading).toHaveTextContent('native statfs');
    expect(diskHeading).toHaveTextContent('Usage');
    expect(diskHeading).toHaveTextContent('Scan');
    expect(screen.getByText('/dev/test · ext4')).toBeInTheDocument();
    expect(screen.getByText('2 GiB available')).toBeInTheDocument();
    expect(screen.queryByText('2.00 B')).not.toBeInTheDocument();
    expect(await screen.findByText('/var')).toBeInTheDocument();
    await openSection('Analysis notes');
    await waitFor(() => { expect(document.body.textContent).toContain('scan complete'); });
    expect(screen.getByText(/Physical-device total/)).toBeInTheDocument();
    expect(screen.getByText('Not collected: Disk queue depth is not collected')).toBeInTheDocument();
    expect(screen.getByText('Not collected: Disk I/O wait is not collected')).toBeInTheDocument();
    expect(screen.getByText('2.00 MB/s')).toBeInTheDocument();
    expect(screen.getAllByText('1 chart points')).toHaveLength(2);
    const throughputChart = screen.getAllByTestId('chart').find(chart => chart.getAttribute('data-unit') === ' MB/s');
    if (!throughputChart) throw new Error('disk throughput chart was not rendered');
    expect(throughputChart).toHaveAttribute('data-y-domain', '[0,"auto"]');
    expect(screen.getByText('File Descriptor Utilization')).toBeInTheDocument();
    expect(screen.getByText('80 / 100')).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'File descriptor utilization' })).toHaveAttribute('aria-valuenow', '80');
    expect(screen.getByText('Inotify Watcher Utilization')).toBeInTheDocument();
    expect(screen.getByText('Unavailable: per-user attribution is unavailable')).toBeInTheDocument();
    await openSection('Directory scan');
    expect(screen.getByRole('combobox')).toHaveAttribute('data-variant', 'field');
    expect(screen.queryByText('80 / 100 watches')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Find Largest Files (>50MB)' }));
    expect(await screen.findByText('/var/log/app.log')).toBeInTheDocument();
    fireEvent.change(screen.getByRole('combobox'), { target: { value: '3' } });
    await waitFor(() => { expect(screen.getByRole('button', { name: 'Refresh Scan' })).toBeEnabled(); });
    fireEvent.click(screen.getByRole('button', { name: 'Refresh Scan' }));
    fireEvent.click(screen.getByRole('button', { name: /Back to overview/ }));
    await waitFor(() => { expect(onBack).toHaveBeenCalledOnce(); });
    expect(mocks.protoFetch.mock.calls.some(([url]) => String(url).includes('include_files=true'))).toBe(true);
  }, 10_000);

  it('rejects a disk rate whose source unit disagrees with its display unit', async () => {
    const mismatchedStorage = {
      ...storageIO,
      readRate: { ...storageIO.readRate, units: 'Mbps' },
    } as unknown as StorageIOInfo;
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={mismatchedStorage} metricHistory={history} onBack={vi.fn()} />);
    await openSection('Storage overview');
    expect(screen.getByText('Measurement unit does not match expected MB/s')).toBeInTheDocument();
    expect(screen.queryByText('2.00 MB/s')).not.toBeInTheDocument();
    expect(screen.getByText('3.00 MB/s')).toBeInTheDocument();
  });

  it('shows an unreadable external volume as unavailable without zero-capacity claims', async () => {
    window.history.replaceState({}, '', '/?disk_mount=%2FVolumes%2FOffline');
    mocks.protoFetch.mockResolvedValue({
      ...diskResponse,
      activeMount: '/Volumes/Offline',
      partitions: [{
        mountPoint: '/Volumes/Offline', device: '/dev/disk9s1',
        status: 'failed', reason: 'filesystem read timed out', provenance: 'native statfs', observedAt: timestamp,
      }],
      topDirectories: [], largestFiles: [],
    });
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Usage for /Volumes/Offline is unavailable')).toBeInTheDocument();
    await openSection('Volumes · 1');
    expect(screen.getByText('Unavailable')).toBeInTheDocument();
    expect(screen.getByText('filesystem read timed out')).toBeInTheDocument();
    expect(screen.queryByText(/0\.0% utilized on \/Volumes\/Offline/)).not.toBeInTheDocument();
    expect(screen.queryByText('Used 0 B')).not.toBeInTheDocument();
  });

  it('keeps summary capacity available when a successful inventory has no volume rows', async () => {
    mocks.protoFetch.mockResolvedValue({ ...diskResponse, partitions: [] });
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Capacity')).toBeInTheDocument();
    await openSection('Capacity');
    expect(await screen.findByRole('heading', { name: 'Capacity · /' })).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'Disk utilization' })).toBeInTheDocument();
  });

  it('shows unavailable state instead of placeholder utilization for failed descriptors', async () => {
    const details = {
      ...detailedMetrics,
      systemDetails: {
        fileDescriptors: { status: 'failed', reason: 'procfs denied', provenance: 'linux procfs' },
        inotifyWatchers: { supported: false, status: 'unsupported', reason: 'per-user attribution unavailable' },
      },
    } as unknown as DetailedMetrics;
    render(<DiskDetailView detailedMetrics={details} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Storage')).toBeInTheDocument();
    await openSection('Storage overview');
    expect(screen.getByText('Unavailable: procfs denied')).toBeInTheDocument();
    expect(screen.getByText('Unavailable: per-user attribution unavailable')).toBeInTheDocument();
    expect(screen.queryByText('0 / 0')).not.toBeInTheDocument();
  });

  it('rejects out-of-range percentages before rendering utilization bars', async () => {
    const details = {
      ...detailedMetrics,
      systemDetails: {
        fileDescriptors: { ...detailedMetrics.systemDetails?.fileDescriptors, percent: 140 },
        inotifyWatchers: {
          supported: true,
          status: 'measured',
          reason: '',
          provenance: 'linux procfs',
          observedAt: timestamp,
          watchesUsed: 80,
          watchesMax: 100,
          watchesPercent: 120,
          instancesUsed: 2,
          instancesMax: 10,
          instancesPercent: 20,
        },
      },
    } as unknown as DetailedMetrics;
    render(<DiskDetailView detailedMetrics={details} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);

    expect(await screen.findByText('Storage')).toBeInTheDocument();
    await openSection('Storage overview');
    expect(screen.getByText('File descriptor capacity is unavailable.')).toBeInTheDocument();
    expect(screen.getByText('Inotify watcher metrics are unavailable.')).toBeInTheDocument();
    expect(screen.queryByRole('progressbar', { name: 'File descriptor utilization' })).not.toBeInTheDocument();
    expect(screen.queryByRole('progressbar', { name: 'Inotify watch utilization' })).not.toBeInTheDocument();
    expect(screen.queryByText('140.0%')).not.toBeInTheDocument();
  });

  it('shows unavailable platform data and reports scan failures', async () => {
    window.history.replaceState({}, '', '?disk_files=true');
    mocks.protoFetch.mockRejectedValue(new Error('disk scan failed'));
    render(<DiskDetailView detailedMetrics={null} storageIO={null} metricHistory={null} diskLastUpdated="2026-01-01T00:00:00Z" onBack={vi.fn()} />);
    expect(await screen.findByText('Awaiting disk telemetry')).toBeInTheDocument();
    expect(await screen.findByText('Volumes · unavailable')).toBeInTheDocument();
    await openSection('Volumes · unavailable');
    await openSection('Storage overview');
    await openSection('Directory scan');
    await openSection('Top directories');
    await openSection('Largest files');
    expect(screen.getByText('Storage I/O metrics unavailable.')).toBeInTheDocument();
    expect(screen.getByText('Volume inventory unavailable: disk scan failed')).toBeInTheDocument();
    expect(await screen.findByText('No successful directory scan is available for this request.')).toBeInTheDocument();
    expect(screen.getByText('No successful largest-file scan is available for this request.')).toBeInTheDocument();
    expect(screen.queryByText('No directories exceeded the scan threshold at this depth.')).not.toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Stop scan' })).not.toBeInTheDocument();
  });

  it('does not report a healthy empty scan when filesystem attribution is unavailable', async () => {
    window.history.replaceState({}, '', '?disk_depth=2');
    mocks.protoFetch.mockResolvedValue({
      ...diskResponse,
      topDirectories: [],
      largestFiles: [],
      notes: [
        'Directory attribution is unavailable: permission denied',
        'Largest-file attribution is unavailable: permission denied',
      ],
    });
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    await openSection('Volumes · 3');
    await openSection('Directory scan');
    await openSection('Top directories');
    expect(await screen.findByText('Directory results are unavailable; see the analysis notes for the read failure.')).toBeInTheDocument();
    await openSection('Analysis notes');
    await openSection('Directory scan');
    await openSection('Largest files');
    fireEvent.click(screen.getByRole('button', { name: 'Find Largest Files (>50MB)' }));
    expect(await screen.findByText('Largest-file results are unavailable; see the analysis notes for the read failure.')).toBeInTheDocument();
  });

  it('samples host-wide process reads on demand and keeps the prior sample after refresh failure', async () => {
    activityMocks.fetchDiskReadActivity
      .mockResolvedValueOnce({
        status: 'partial', platform: 'linux', windowSeconds: 2, matched: 12, permissionDenied: 3,
        firstObservedAt: '2026-01-01T00:00:00Z', lastObservedAt: '2026-01-01T00:00:02Z',
        rows: [], storageRows: [{ pid: 42, name: 'writer', owner: 'scenario-a', storageBytesPerSecond: 2_000_000, returnedBytesPerSecond: 5_000_000, intervalSeconds: 2, observedChildExits: 0 }],
        semantics: 'host-wide; process rows may overlap',
      })
      .mockRejectedValueOnce(new Error('activity sample failed'));
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    await openSection('Process read activity');
    fireEvent.click(screen.getByRole('button', { name: 'Sample process reads (2-second sample)' }));

    expect(await screen.findByText('writer')).toBeInTheDocument();
    expect(screen.getByText('2.00')).toBeInTheDocument();
    expect(screen.getByText('5.00')).toBeInTheDocument();
    expect(activityMocks.fetchDiskReadActivity.mock.calls[0]?.[0]).toBeInstanceOf(AbortSignal);
    expect(screen.getByText(/not attributed to \//)).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Sample process reads (2-second sample)' }));
    expect(await screen.findByRole('alert')).toHaveTextContent('activity sample failed');
    expect(screen.getByRole('alert')).toHaveTextContent('The previous dated sample remains visible.');
    expect(screen.getByText('writer')).toBeInTheDocument();
  });

  it('keeps the last successful mount results and retries only the failed mount scan', async () => {
    window.history.replaceState({}, '', '?disk_depth=2');
    const recovered = {
      ...diskResponse,
      activeMount: '/data',
      topDirectories: [{ path: '/data/cache', sizeHuman: '1 GiB' }],
      largestFiles: [],
    };
    mocks.protoFetch
      .mockResolvedValueOnce(diskResponse)
      .mockRejectedValueOnce(new Error('mount read failed'))
      .mockResolvedValueOnce(recovered);
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    await openSection('Volumes · 3');
    await openSection('Directory scan');
    await openSection('Top directories');
    expect(await screen.findByText('/var')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /\/data/ }));
    expect(await screen.findByRole('alert')).toHaveTextContent('Disk analysis was not completed for /data');
    expect(screen.getByRole('alert')).toHaveTextContent('Still showing the last successful results for / at depth 2');
    expect(screen.getByText('/var')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Retry this scan' }));
    expect(await screen.findByText('/data/cache')).toBeInTheDocument();
    expect(mocks.protoFetch).toHaveBeenCalledTimes(3);
    expect(String(mocks.protoFetch.mock.calls[2]?.[0])).toContain('mount=%2Fdata');
  });

  it('cancels an in-flight mount walk while retaining the last successful results', async () => {
    window.history.replaceState({}, '', '?disk_depth=2');
    let scanSignal: AbortSignal | undefined;
    const recovered = { ...diskResponse, activeMount: '/data', topDirectories: [{ path: '/data/cache', sizeHuman: '1 GiB' }] };
    mocks.protoFetch
      .mockResolvedValueOnce(diskResponse)
      .mockImplementationOnce((_url, _parser, options) => {
        scanSignal = (options as RequestInit | undefined)?.signal ?? undefined;
        return new Promise((_resolve, reject) => {
          scanSignal?.addEventListener('abort', () => {
            const error = new Error('The operation was aborted');
            error.name = 'AbortError';
            reject(error);
          }, { once: true });
        });
      })
      .mockResolvedValueOnce(recovered);
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    await openSection('Volumes · 3');
    await openSection('Directory scan');
    await openSection('Top directories');
    expect(await screen.findByText('/var')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: /\/data/ }));
    await waitFor(() => { expect(scanSignal).toBeDefined(); });
    expect(screen.getByText('Scanning /data · depth 2')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Stop scan' }));

    expect(scanSignal?.aborted).toBe(true);
    expect(screen.getByRole('alert')).toHaveTextContent('Scan stopped before it completed');
    expect(screen.getByRole('alert')).toHaveTextContent('Still showing the last successful results for / at depth 2');
    expect(screen.getByText('/var')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Retry this scan' }));
    expect(await screen.findByText('/data/cache')).toBeInTheDocument();
    expect(String(mocks.protoFetch.mock.calls[2]?.[0])).toContain('mount=%2Fdata');
  });

  it('keeps dated disk history visible when refresh fails', async () => {
    render(<DiskDetailView
      detailedMetrics={detailedMetrics}
      storageIO={storageIO}
      metricHistory={{ ...history, windowStart: '2026-01-01T00:00:00Z' }}
      historyError={{ error: 'timeline read failed' }}
      onBack={vi.fn()}
    />);
    expect(Array.from(document.querySelectorAll('[data-detail-section]')).slice(0, 3).map(section => section.getAttribute('data-detail-section')))
      .toEqual(['disk-usage-history', 'mounted-volumes', 'disk-io-history']);
    expect(screen.getByTestId('chart')).toBeVisible();
    expect(screen.queryByRole('heading', { name: 'Capacity · /' })).not.toBeInTheDocument();
    await openSection('Disk I/O history');
    expect(screen.getAllByText('1 chart points')).toHaveLength(2);
    expect(mocks.protoFetch).toHaveBeenCalledTimes(1);
  });

  it('keeps history and scan recovery actions visible together on a phone', async () => {
    mocks.phone = true;
    mocks.protoFetch.mockResolvedValueOnce(diskResponse).mockRejectedValueOnce(new Error('scan failed'));
    render(<DiskDetailView
      detailedMetrics={detailedMetrics}
      storageIO={storageIO}
      metricHistory={{ ...history, windowStart: '2026-01-01T00:00:00Z' }}
      historyError={{ error: 'timeline read failed' }}
      onBack={vi.fn()}
    />);

    await openSection('Directory scan');
    const scanButton = screen.getByRole('button', { name: 'Find Largest Files (>50MB)' });
    await waitFor(() => { expect(scanButton).toBeEnabled(); });
    fireEvent.click(scanButton);
    expect(await screen.findByText(/Disk analysis was not completed/)).toBeVisible();
    const retryScan = await screen.findByRole('button', { name: 'Retry this scan' });
    expect(retryScan).toBeVisible();
    expect(retryScan).toBeEnabled();
    expect(screen.getByTestId('chart')).toBeVisible();
    expect(Array.from(document.querySelectorAll('[data-detail-section]')).slice(0, 3).map(section => section.getAttribute('data-detail-section')))
      .toEqual(['disk-usage-history', 'mounted-volumes', 'disk-io-history']);
    expect(document.querySelector('[data-detail-section="disk-usage-history"] details')).toHaveAttribute('open');
  });

  it('ends a stalled scan at the shared deadline and exposes the retry action', async () => {
    window.history.replaceState({}, '', '?disk_depth=2');
    render(<DiskDetailView detailedMetrics={detailedMetrics} storageIO={storageIO} metricHistory={history} onBack={vi.fn()} />);
    expect(await screen.findByText('Volumes · 3')).toBeInTheDocument();
    await openSection('Directory scan');
    mocks.protoFetch.mockImplementationOnce(() => new Promise(() => {}));

    vi.useFakeTimers();
    try {
      fireEvent.click(screen.getByRole('button', { name: 'Refresh Scan' }));
      expect(screen.getByRole('button', { name: 'Scanning…' })).toBeDisabled();
      await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });

      expect(screen.getByRole('alert')).toHaveTextContent('Request timed out');
      expect(screen.getByRole('alert')).toHaveTextContent('Still showing the last successful results for / at depth 2');
      expect(screen.getByRole('button', { name: 'Retry this scan' })).toBeEnabled();
      expect(screen.getByRole('button', { name: 'Refresh Scan' })).toBeEnabled();
    } finally {
      vi.useRealTimers();
    }
  });
});
