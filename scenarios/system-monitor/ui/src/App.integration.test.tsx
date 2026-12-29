// provider-free-exception: App is the root component and owns BrowserRouter plus all application providers.
import { act, fireEvent, render, screen, waitFor, cleanup, within } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import App, { LazyActionFallback } from './App';
import * as shellScroll from './shared/dom/appShellScroll';
import { clearLogsRouteSnapshot } from './features/logs/pages/LogsPage';
import { revealWorkspace } from './shared/dom/revealWorkspace';
import { LOADING_INDICATOR_DELAY_MS } from './shared/asyncPresentation';
import { GetCapacityConsumersResponseSchema } from './shared/api/proto-contracts/capacity';
import { create, fromJson } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { GraphSchema } from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';
import type { Alert } from './types';

type Parser = (value: unknown) => unknown;

const mocks = vi.hoisted(() => ({
  getProxyInfo: vi.fn((): { generatedAt: string; primary: { path: string }; basePath: string } | null => null),
  useSystemMonitor: vi.fn(),
  useServerAlerts: vi.fn(),
  useInvestigationAgents: vi.fn(),
  useScriptExecution: vi.fn(),
  protoFetch: vi.fn(),
  apiFetch: vi.fn(),
  fetchForensicsSummary: vi.fn(),
  fetchCapacityOverview: vi.fn(),
  fetchCapacityReconciliation: vi.fn(),
  fetchCapacityUsage: vi.fn(),
  fetchCapacityQueue: vi.fn(),
  fetchCapacityFootprints: vi.fn(),
  fetchCapacityConsumers: vi.fn(),
  fetchCapacityPolicy: vi.fn(),
  setCapacityPolicy: vi.fn(),
  fetchLogs: vi.fn(),
  fetchUnits: vi.fn(),
  fetchBoots: vi.fn(),
}));

vi.mock('@vrooli/api-base/client/detect', () => ({ getProxyInfo: mocks.getProxyInfo }));
vi.mock('./features/monitoring/hooks/useServerAlerts', () => ({ useServerAlerts: mocks.useServerAlerts }));
vi.mock('./features/monitoring/hooks/useSystemMonitor', () => ({
  useSystemMonitor: mocks.useSystemMonitor,
}));
vi.mock('./features/investigations/hooks/useInvestigationAgents', () => ({
  useInvestigationAgents: mocks.useInvestigationAgents,
}));
vi.mock('./features/investigations/hooks/useScriptExecution', () => ({
  useScriptExecution: mocks.useScriptExecution,
}));
vi.mock('./shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  apiFetch: mocks.apiFetch,
  // The Plan page asks for its own data, and nothing answers it here.
  authorizedFetch: () => Promise.reject(new TypeError('no server in this test')),
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback,
  isApiError: () => false,
  toApiError: (error: unknown) => ({ error: error instanceof Error ? error.message : 'request failed' }),
}));
vi.mock('./features/forensics/api', () => ({
  fetchForensicsSummary: mocks.fetchForensicsSummary,
}));
vi.mock('./features/capacity/api', () => ({
  fetchCapacityOverview: mocks.fetchCapacityOverview,
  fetchCapacityReconciliation: mocks.fetchCapacityReconciliation,
  fetchCapacityUsage: mocks.fetchCapacityUsage,
  fetchCapacityQueue: mocks.fetchCapacityQueue,
  fetchCapacityFootprints: mocks.fetchCapacityFootprints,
  fetchCapacityConsumers: mocks.fetchCapacityConsumers,
  fetchCapacityPolicy: mocks.fetchCapacityPolicy,
  setCapacityPolicy: mocks.setCapacityPolicy,
}));
vi.mock('./features/logs/api', () => ({
  fetchLogs: mocks.fetchLogs,
  fetchUnits: mocks.fetchUnits,
  fetchBoots: mocks.fetchBoots,
}));

const timestamp = timestampFromDate(new Date());
const metric = (value: number, units = 'percent') => ({
  state: { case: 'measured' as const, value },
  units,
  provenance: 'fixture/native',
  observedAt: timestamp,
  freshnessSeconds: 0,
  freshnessBudgetSeconds: 30,
});

const systemMetrics = {
  timestamp,
  cpu: metric(22),
  memory: metric(44),
  gpu: metric(12),
  disk: metric(67),
  connections: metric(8, 'connections'),
};

const detailedMetrics = {
  timestamp,
  cpuDetails: {
    usage: 22,
    loadAverage: [0.2, 0.3, 0.4],
    contextSwitches: 12,
    totalGoroutines: 7,
    topProcesses: [{ name: 'api', pid: 10, cpuPercent: 3, memoryMb: 40 }],
  },
  memoryDetails: {
    usage: 44,
    diskUsage: { used: BigInt(7), total: BigInt(10), percent: 70, status: 'measured', provenance: 'fixture/disk', observedAt: timestamp, freshnessBudgetSeconds: 60 },
    swapUsage: { used: BigInt(1), total: BigInt(4), percent: 25 },
    topProcesses: [{ name: 'api', pid: 10, cpuPercent: 3, memoryMb: 40 }],
  },
  networkDetails: {
    tcpStates: { total: 8, established: 5, listening: 2, timeWait: 1 },
    networkStats: { bandwidthInMbps: 1.2, bandwidthOutMbps: 0.8, packetLoss: 0.1, dnsSuccessRate: 99, dnsLatencyMs: 4 },
    portUsage: { used: 8, total: 64, status: 'measured' },
    connectionPools: [{ name: 'db', active: 2, idle: 3, waiting: 0, maxSize: 10, leakRisk: 'low', healthy: true }],
  },
  gpuDetails: {
    driverVersion: 'test-driver',
    primaryModel: 'Test GPU',
    summary: { deviceCount: 1, averageUtilizationPercent: 12, usedMemoryMb: 100, totalMemoryMb: 1000, averageTemperatureC: 42 },
    devices: [{ index: 0, uuid: 'gpu-0', name: 'Test GPU', utilizationPercent: 12, memoryUsedMb: 100, memoryTotalMb: 1000, temperatureC: 42, processes: [] }],
    errors: [],
  },
  systemDetails: {
    fileDescriptors: { used: 10, max: 100, percent: 10 },
    inotifyWatchers: { supported: true, watchesUsed: 2, watchesMax: 10, watchesPercent: 20, instancesUsed: 1, instancesMax: 10, instancesPercent: 10 },
    serviceDependencies: [{ name: 'api', status: 'healthy', latencyMs: 2 }],
    certificates: [{ domain: 'localhost', status: 'valid', daysToExpiry: 100 }],
  },
};

const infrastructureData = {
  timestamp,
  databasePools: [{ name: 'db', active: 1, idle: 2, maxSize: 10, healthy: true }],
  httpClientPools: [{ name: 'http', active: 1, waiting: 0, maxSize: 10, healthy: true, leakRisk: 'low' }],
  messageQueues: { redisPubsub: { subscribers: 1, channels: 2 }, backgroundJobs: { pending: 0, active: 1, failed: 0 } },
  storageIo: { readMbPerSec: 1, writeMbPerSec: 2, diskQueueDepth: 0.2, ioWaitPercent: 1 },
};

const processMonitorData = {
  processHealth: { totalProcesses: 10, zombieProcesses: [], highThreadCount: [], leakCandidates: [] },
};

const history = {
  windowSeconds: 3600,
  sampleIntervalSeconds: 60,
  cpu: [{ timestamp: '2026-02-02T00:00:00Z', value: 22 }],
  memory: [{ timestamp: '2026-02-02T00:00:00Z', value: 44 }],
  network: [{ timestamp: '2026-02-02T00:00:00Z', value: 8 }],
  gpu: [{ timestamp: '2026-02-02T00:00:00Z', value: 12 }],
  diskUsage: [{ timestamp: '2026-02-02T00:00:00Z', value: 67 }],
  diskRead: [{ timestamp: '2026-02-02T00:00:00Z', value: 1 }],
  diskWrite: [{ timestamp: '2026-02-02T00:00:00Z', value: 2 }],
};

const forensicsSummary = {
  generatedAt: '2026-02-02T00:00:00Z',
  pstore: { available: false, reason: 'pstore unavailable' },
  bootHistory: { available: true, data: { boots: [] } },
  mce: { available: true, data: { window: '1h', uncorrected: 0, corrected: 0 } },
  autoheal: { available: true, checks: [{ checkId: 'disk', status: 'OK', message: 'healthy' }] },
};

const fleet = [
  { id: '', name: 'This machine', os: 'linux', arch: 'x86_64', online: true, heartbeat_fresh: true, dispatchable: true, status: 'local' },
  { id: 'minimouse-id', name: 'minimouse', os: 'darwin', arch: 'amd64', online: true, heartbeat_fresh: true, heartbeat_age_seconds: 8, dispatchable: true, status: 'NODE_STATUS_ONLINE', grant: 'Read and operate; destructive actions withheld', grant_level: 'operate', comparison_binding: 'mini/1/1', scopes: ['*:read', '*:write'] },
  { id: 'swarminator-id', name: 'swarminator', os: 'linux', arch: 'amd64', online: false, heartbeat_fresh: false, heartbeat_age_seconds: 639479, dispatchable: false, status: 'NODE_STATUS_OFFLINE', readiness: [{ identity: 'registry_record', passed: true }, { identity: 'heartbeat_fresh', passed: false }] },
];

const machineConnect = {
  bridge_available: true,
  enrollment_available: true,
  error: undefined,
  local: { id: 'control', name: 'swarminator', online: true, heartbeat_fresh: true, dispatchable: true, status: 'NODE_STATUS_ONLINE', read_access: true },
  pending_requests: [],
  presets: [],
};

function installFixtures() {
  mocks.useServerAlerts.mockReset();
  mocks.useServerAlerts.mockReturnValue({ alerts: [], feed: { status: 'loading', ruleIssues: [] } });
  // The dashboard asks for the fleet on mount and checks pending join requests.
  // An unmocked apiFetch resolves to undefined, which the machine control
  // cannot tell apart from "no machines".
  mocks.apiFetch.mockImplementation((path: string) => {
    if (path === '/machines') return Promise.resolve(fleet);
    if (path === '/machines/connect') return Promise.resolve(machineConnect);
    return Promise.resolve(undefined);
  });
  mocks.useSystemMonitor.mockReturnValue({
    metrics: systemMetrics,
    detailedMetrics,
    processMonitorData,
    infrastructureData,
    investigations: [],
    metricHistory: history,
    isLoading: false,
    error: null,
    subsystemErrors: {},
    isStale: false,
    lastSuccessfulFetch: new Date('2026-02-02T00:00:00Z'),
    lastAttemptAt: new Date('2026-02-02T00:00:00Z'),
    retryIntervalSeconds: 5,
    healthStatus: { status: 'healthy', service: 'system-monitor', maintenance_state: 'active' },
    healthError: null,
    isCheckingHealth: false,
    toggleMonitoring: vi.fn().mockResolvedValue(undefined),
    refreshHealth: vi.fn().mockResolvedValue(undefined),
    refresh: vi.fn(),
    refreshMetrics: vi.fn(),
  });
  mocks.useInvestigationAgents.mockReturnValue({
    agents: [],
    isSpawningAgent: false,
    spawnAgentError: null,
    stoppingAgentIds: new Set<string>(),
    agentErrors: {},
    refreshAgents: vi.fn().mockResolvedValue(undefined),
    spawnAgent: vi.fn().mockResolvedValue(undefined),
    stopAgent: vi.fn().mockResolvedValue(undefined),
  });
  mocks.useScriptExecution.mockReturnValue({
    modalState: { reportModal: { isOpen: false, loading: false }, scriptEditor: { isOpen: false, mode: 'view' }, scriptResults: { isOpen: false } },
    openScriptEditor: vi.fn(),
    closeScriptEditor: vi.fn(),
    closeScriptResults: vi.fn(),
    executeScript: vi.fn().mockResolvedValue(undefined),
    saveScript: vi.fn().mockResolvedValue(undefined),
  });
  mocks.fetchForensicsSummary.mockResolvedValue(forensicsSummary);
  mocks.fetchCapacityOverview.mockResolvedValue({ success: true, sensingAvailable: true, warnings: [], gpus: [], claims: [] });
  mocks.fetchCapacityReconciliation.mockResolvedValue({ success: true, findings: [] });
  mocks.fetchCapacityUsage.mockResolvedValue({ success: true, observedAt: '', since: '', quietHours: '23:00-07:00', zone: 'UTC', utcOffsetSeconds: 0, pools: [], admissions: [] });
  mocks.fetchCapacityQueue.mockResolvedValue({ success: true, observedAt: '', waiting: [], running: [], finished: [] });
  mocks.fetchCapacityFootprints.mockResolvedValue([]);
  mocks.fetchCapacityConsumers.mockResolvedValue(create(GetCapacityConsumersResponseSchema, { success: true, windowSeconds: 1, sort: 'memory' }));
  mocks.fetchCapacityPolicy.mockResolvedValue([]);
  mocks.setCapacityPolicy.mockResolvedValue([]);
  mocks.fetchUnits.mockResolvedValue({ available: true, units: ['systemd'] });
  mocks.fetchBoots.mockResolvedValue({ available: true, boots: [] });
  mocks.fetchLogs.mockResolvedValue({ available: true, entries: [], nextCursor: undefined });
  mocks.protoFetch.mockImplementation((url: string, parser: Parser) => {
    if (url === '/settings') return parser({ success: true, settings: {} });
    if (url === '/reports') return parser({ reports: [] });
    if (url === '/investigations/scripts') return parser({ scripts: [] });
    if (url.includes('/metrics/disk/details')) return parser({ active_mount: '/', depth: 2, partitions: [], top_directories: [], largest_files: [] });
    return parser({});
  });
}

async function openPath(path: string) {
  window.history.pushState({}, '', path);
  window.dispatchEvent(new PopStateEvent('popstate'));
  // Each caller waits for the route-specific landmark below. Waiting for a
  // generic loading string here races lazy route transitions and can leave a
  // valid route test timing out on an unrelated fallback surface.
  await act(async () => { await Promise.resolve(); });
}

async function openDiagnosisTools() {
  await screen.findByRole('navigation', { name: 'Diagnosis tools' });
}

async function openDetailSection(title: string) {
  const summary = (await screen.findByText(title)).closest('summary');
  if (!summary) throw new Error(`Expected ${title} disclosure`);
  if (!summary.parentElement?.hasAttribute('open')) fireEvent.click(summary);
  await waitFor(() => expect(summary.parentElement?.querySelector('.metric-detail-section__content')).toBeInTheDocument());
}

describe('App production surfaces', () => {
  beforeEach(() => {
    clearLogsRouteSnapshot();
    installFixtures();
    mocks.getProxyInfo.mockReturnValue(null);
    Object.defineProperty(window, 'innerWidth', { value: 1440, configurable: true });
    window.history.replaceState({}, '', '/');
  });

  afterEach(() => {
    cleanup();
    vi.clearAllMocks();
  });

  it('activates high-frequency telemetry only on overview and metric diagnosis routes', async () => {
    window.history.replaceState({}, '', '/logs');
    render(<App />);
    expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ active: false }));

    await openPath('/metrics/cpu');
    await waitFor(() => {
      expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(), expect.objectContaining({ active: true }));
    });
  });

  it('leads with the current system assessment before the signal ledger', async () => {
    render(<App />);
    const lead = await screen.findByRole('region', { name: 'Current system assessment' }, { timeout: 5000 });
    expect(within(lead).getByRole('heading', { level: 1 })).toHaveAttribute('data-testid', 'system-monitor-dashboard');
    expect(screen.queryByRole('heading', { name: 'Overview' })).not.toBeInTheDocument();
    await waitFor(() => { expect(document.querySelector('.metrics-grid')).not.toBeNull(); });
    const signals = document.querySelector('.metrics-grid');
    if (!signals) throw new Error('Signal ledger was not rendered');
    expect(Boolean(lead.compareDocumentPosition(signals) & Node.DOCUMENT_POSITION_FOLLOWING)).toBe(true);
  });

  it('keeps the initial overview honest and stable while current readings arrive', async () => {
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({
      ...base,
      metrics: null,
      infrastructureData: null,
      metricHistory: null,
      isLoading: true,
      healthStatus: null,
      isCheckingHealth: true,
    });
    mocks.useServerAlerts.mockImplementation(() => ({ alerts: [], feed: { status: 'loading', ruleIssues: [] } }));

    render(<App />);

    expect(await screen.findByRole('region', { name: 'Current system assessment' })).toHaveAttribute('data-state', 'loading');
    expect(screen.getByRole('heading', { name: 'Collecting readings' })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Current signals' })).not.toHaveAttribute('aria-busy');
    expect(screen.getByRole('group', { name: 'Signal readings' })).toHaveAttribute('aria-busy', 'true');
    expect(document.querySelectorAll('.metric-card [role="status"]:not([aria-hidden="true"])')).toHaveLength(0);
    expect(screen.queryByText('Disk throughput is not currently measured')).not.toBeInTheDocument();
  });

  it('shows health loading from the health request, independently of telemetry loading', () => {
    mocks.useSystemMonitor.mockReturnValue({
      ...mocks.useSystemMonitor(),
      metrics: systemMetrics,
      isLoading: false,
      healthStatus: null,
      isCheckingHealth: true,
    });
    render(<App />);

    expect(screen.getByRole('button', { name: 'System status: loading. View status details' })).toBeDisabled();
  });

  it('delays lazy action announcement and indicator together', () => {
    vi.useFakeTimers();
    render(<LazyActionFallback label="system settings" />);
    expect(screen.queryByRole('status')).not.toBeInTheDocument();
    expect(document.querySelector('.lazy-action-fallback')).not.toBeInTheDocument();
    act(() => { vi.advanceTimersByTime(LOADING_INDICATOR_DELAY_MS); });
    expect(screen.getByRole('status')).toHaveTextContent('Opening system settings…');
    expect(document.querySelector('.lazy-action-fallback')).toBeInTheDocument();
    vi.useRealTimers();
  });

  it('discloses the complete device graph without inventing a count for unknown states', async () => {
    const base = mocks.useSystemMonitor();
    const view = render(<App />);
    const summary = screen.getByText('Device inventory').closest('summary');
    if (!summary) throw new Error('Device inventory summary was not rendered');
    const graphStatus = summary.querySelector('[aria-live="polite"]');
    if (!graphStatus) throw new Error('Device graph status was not rendered');
    expect(graphStatus).toHaveTextContent('Loading');
    expect(summary.parentElement).not.toHaveAttribute('open');
    mocks.useSystemMonitor.mockReturnValue({ ...base, error: { error: 'unrelated metrics failure' } });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('Loading');
    expect(summary).not.toHaveTextContent('unrelated metrics failure');
    mocks.useSystemMonitor.mockReturnValue({ ...base, subsystemErrors: { deviceGraph: { error: 'device read failed' } } });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('Unavailable');
    const unavailable = fromJson(GraphSchema, { available: false, unavailableReason: 'not supported' });
    mocks.useSystemMonitor.mockReturnValue({ ...base, deviceGraph: unavailable });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('Unavailable');
    fireEvent.click(summary);
    expect(await screen.findByText('Device graph unavailable: not supported.')).toBeInTheDocument();
    const empty = fromJson(GraphSchema, { available: true, devices: [], subsystems: [] });
    mocks.useSystemMonitor.mockReturnValue({ ...base, deviceGraph: empty });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('0 devices · 0 subsystems');
    mocks.useSystemMonitor.mockReturnValue({ ...base, deviceGraph: empty, subsystemErrors: { deviceGraph: { error: 'refresh failed' } } });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('0 devices · 0 subsystems · Refresh failed');
    expect(summary.parentElement).toHaveAttribute('open');
    expect(await screen.findByText('No graded devices were observed.')).toBeVisible();
    mocks.useSystemMonitor.mockReturnValue({ ...base, deviceGraph: empty });
    view.rerender(<App />);
    expect(summary.querySelector('[aria-live="polite"]')).toHaveTextContent('0 devices · 0 subsystems');
    fireEvent.click(summary);
    expect(summary.parentElement).not.toHaveAttribute('open');
  });

  it('keeps the originating process group evidence and returns to its incident action', async () => {
    window.history.replaceState({}, '', '/incidents');
    mocks.useServerAlerts.mockReturnValue({
      alerts: [{id: 'process-1', category: 'sustained_process_cpu', severity: 'critical',
        message: 'image-tools · sd-cli · 509.0% average CPU at opening', details: '161 samples', timestamp: '2026-11-12T22:36:00Z', resolved: false}],
      feed: {status: 'error', ruleIssues: []},
    });
    render(<App />);
    const inspect = await screen.findByRole('button', {name: 'Inspect last known CPU'});
    inspect.focus();
    fireEvent.click(inspect);
    const context = await screen.findByRole('region', {name: 'Originating condition'}, {timeout: 5000});
    expect(context).toHaveTextContent('image-tools · sd-cli');
    expect(screen.getByText('161 samples')).toBeVisible();
    fireEvent.click(screen.getByRole('link', {name: 'Back to incidents'}));
    await waitFor(() => expect(screen.getByRole('button', {name: 'Inspect last known CPU'})).toHaveFocus());
    expect(window.location.pathname).toBe('/incidents');
  });

  it('carries the selected condition snapshot into detail and restores its action on return', async () => {
    mocks.useServerAlerts.mockReturnValue({ alerts: [{ id: 'cpu-other', category: 'cpu_other', severity: 'critical', message: 'Other CPU condition', timestamp: '2026-02-02T00:01:00Z', resolved: false }, { id: 'cpu-alert', category: 'cpu_usage', severity: 'critical', message: 'CPU elevated', timestamp: '2026-02-02T00:00:00Z', resolved: false }], feed: { status: 'error', error: 'offline', ruleIssues: [] } });
    render(<App />);
    const actions = await screen.findAllByRole('button', { name: 'Inspect last known CPU' }, { timeout: 5000 });
    const action = actions.at(1);
    if (!action) throw new Error('Expected the second CPU inspection action');
    action.focus();
    fireEvent.click(action);
    const context = await screen.findByRole('region', { name: 'Originating condition' }, { timeout: 5000 });
    expect(context).toHaveTextContent('CRITICAL · cpu_usage');
    fireEvent.click(screen.getByText('Condition evidence'));
    expect(context).toHaveTextContent('CPU elevated');
    expect(context).toHaveTextContent('Status not rechecked');
    expect(context).toHaveTextContent('Overview window at navigation: bounds unavailable');
    fireEvent.click(await screen.findByRole('button', { name: /Back to overview/i }, { timeout: 5000 }));
    await waitFor(() => { expect(screen.getAllByRole('button', { name: 'Inspect last known CPU' })[1]).toHaveFocus(); });
    expect(screen.queryByRole('region', { name: 'Originating condition' })).not.toBeInTheDocument();
  }, 15000);

  it('centers the logs link on each individual incident', async () => {
    window.history.replaceState({}, '', '/incidents');
    const cpu: Alert = { id: 'cpu-critical', category: 'cpu_usage', severity: 'critical', message: 'CPU elevated', timestamp: '2026-02-02T00:00:00Z', resolved: false };
    const memory: Alert = { ...cpu, id: 'memory-warning', category: 'memory_pressure', severity: 'warning', message: 'Memory elevated', timestamp: '2026-02-02T00:01:00Z' };
    mocks.useServerAlerts.mockReturnValue({ alerts: [memory, cpu], feed: { status: 'error', error: 'offline', ruleIssues: [] } });
    render(<App />);
    for (const alert of [cpu, memory]) {
      const link = await screen.findByRole('link', { name: 'Logs around alert · ' + alert.message }, { timeout: 5000 });
      if (!(link instanceof HTMLAnchorElement)) throw new Error("Missing incident link");
      const url = new URL(link.href);
      expect(url.pathname).toBe('/logs');
      const since = Date.parse(url.searchParams.get('since') ?? '');
      const until = Date.parse(url.searchParams.get('until') ?? '');
      expect((since + until) / 2).toBe(Date.parse(alert.timestamp));
    }
  }, 15000);

  it('offers one alert-list path to the highest-severity last-known condition', async () => {
    const cpu: Alert = { id: 'cpu-critical', category: 'cpu_usage', severity: 'critical', message: 'CPU elevated', timestamp: '2026-02-02T00:00:00Z', resolved: false };
    const memory: Alert = { id: 'memory-warning', category: 'memory_pressure', severity: 'warning', message: 'Memory elevated', timestamp: '2026-02-02T00:01:00Z', resolved: false };
    mocks.useServerAlerts.mockReturnValue({ alerts: [memory, cpu], feed: { status: 'error', error: 'offline', ruleIssues: [] } });
    render(<App />);

    const inspect = await screen.findByRole('button', { name: 'Inspect last known CPU' });
    expect(screen.getAllByRole('button', { name: 'Inspect last known CPU' })).toHaveLength(1);
    fireEvent.click(inspect);
    const context = await screen.findByRole('region', { name: 'Originating condition' }, { timeout: 5000 });
    expect(context).toHaveTextContent('CRITICAL · cpu_usage');
    fireEvent.click(screen.getByText('Condition evidence'));
    expect(context).toHaveTextContent('CPU elevated');
    expect(context).toHaveTextContent('Status not rechecked');
  });

  it('shows one refresh affordance when alert evaluation failed without a known condition', async () => {
    mocks.useServerAlerts.mockReturnValue({ alerts: [], feed: { status: 'error', error: 'offline', ruleIssues: [] }, refresh: vi.fn() });
    render(<App />);

    await screen.findByRole('region', { name: 'Current system assessment' }, { timeout: 5000 });
    expect(await screen.findByRole('button', { name: 'Retry alerts' }, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: 'Refresh evaluation status' })).not.toBeInTheDocument();
  }, 12000);

  it('records the evaluated condition and observation window at navigation', async () => {
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({ ...base, metricHistory: { ...history, windowStart: '2026-02-01T23:00:00Z', windowEnd: '2026-02-02T00:00:00Z' } });
    mocks.useServerAlerts.mockReturnValue({ alerts: [{ id: 'cpu-alert', category: 'cpu_usage', severity: 'critical', message: 'CPU elevated', timestamp: '2026-02-01T23:57:00Z', resolved: false }], feed: { status: 'ready', evaluatedAt: '2026-02-02T00:00:00Z', ruleIssues: [] } });
    render(<App />);
    fireEvent.click(screen.getByRole('button', { name: 'Inspect last known CPU' }));
    const context = await screen.findByRole('region', { name: 'Originating condition' }, { timeout: 5000 });
    expect(context).toHaveTextContent('Status not rechecked');
    expect(context).toHaveTextContent('Last evaluation at navigation:');
    expect(context).toHaveTextContent('Overview window at navigation:');
    expect(context).not.toHaveTextContent('bounds unavailable');
  });

  it('makes the machine the subject of the app, and puts it in the URL', async () => {
    render(<App />);

    const picker = await screen.findByTestId('machine-picker');
    expect(picker).toHaveTextContent('This machine');
    fireEvent.click(picker);
    fireEvent.click(await screen.findByRole('option', { name: /minimouse/ }));

    // Keep the selected remote identity and its state concise in the strip.
    const identity = (await screen.findByTestId('machine-identity-strip')).querySelector('.machine-strip__identity');
    expect(identity?.firstElementChild).toHaveTextContent('minimouse · darwin/amd64');
    expect(identity?.lastElementChild).toHaveTextContent('Remote');

    // In the URL, so a reload keeps the subject and the view is shareable.
    expect(window.location.search).toBe('?machine=minimouse-id');

    fireEvent.click(screen.getByTestId('back-to-local'));
    expect(window.location.search).toBe('');
    expect(await screen.findByTestId('machine-picker')).toHaveTextContent('This machine');
  });

  it('keeps the subject visible and retries machine discovery after failure', async () => {
    window.history.replaceState({}, '', '/logs');
    mocks.apiFetch.mockImplementationOnce(() => Promise.reject(new Error('unavailable')));
    render(<App />);
    const retry = await screen.findByRole('button', { name: 'This machine; machine list unavailable; retry' });
    fireEvent.click(retry);
    const picker = await screen.findByTestId('machine-picker');
    expect(picker).toHaveTextContent('This machine');
    await waitFor(() => expect(picker).toHaveFocus(), { timeout: 3000 });
    expect(window.location.pathname).toBe('/logs');
  });

  it('does not steal focus if the operator moves away while discovery retries', async () => {
    let resolveRetry!: (value: typeof fleet) => void;
    mocks.apiFetch.mockImplementationOnce(() => Promise.reject(new Error('unavailable')))
      .mockImplementationOnce(() => new Promise(resolve => { resolveRetry = resolve; }));
    render(<App />);
    const retry = await screen.findByRole('button', { name: 'This machine; machine list unavailable; retry' });
    retry.focus();
    fireEvent.click(retry);
    const range = screen.getByLabelText('Shared time range');
    range.focus();
    act(() => { resolveRetry(fleet); });
    expect(await screen.findByTestId('machine-picker')).toBeInTheDocument();
    expect(range).toHaveFocus();
  });

  it('retains a remote subject and withholds local Logs while discovery recovers', async () => {
    window.history.replaceState({}, '', '/logs?machine=minimouse-id');
    mocks.apiFetch.mockImplementationOnce(() => Promise.reject(new Error('unavailable')));
    render(<App />);
    const retry = await screen.findByRole('button', { name: 'minimouse-id; machine list unavailable; retry' });
    expect(window.location.search).toBe('?machine=minimouse-id');
    expect(mocks.fetchLogs).not.toHaveBeenCalled();
    fireEvent.click(retry);
    expect(await screen.findByTestId('machine-picker')).toHaveTextContent('minimouse');
    expect(window.location.search).toBe('?machine=minimouse-id');
    await waitFor(() => { expect(mocks.fetchLogs).toHaveBeenCalled(); });
  });

  it('opens on the machine the link names', async () => {
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    render(<App />);
    await waitFor(() => {
      const identity = screen.getByTestId('machine-identity-strip').querySelector('.machine-strip__identity');
      expect(identity?.firstElementChild).toHaveTextContent('minimouse · darwin/amd64');
      expect(identity?.lastElementChild).toHaveTextContent('Remote');
    });
  });

  it('suspends monitoring on revocation and retries discovery before reading again', async () => {
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    render(<App />);
    await screen.findByTestId('machine-identity-strip');
    expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(),
      expect.objectContaining({ active: true, binding: 'mini/1/1' }));
    let refreshed = false;
    mocks.apiFetch.mockImplementation((path: string) => {
      if (path === '/machines/connect') return Promise.resolve(machineConnect);
      if (path === '/machines' && !refreshed) {
        refreshed = true;
        return Promise.resolve(fleet.map(machine => ({ ...machine, comparison_binding: undefined, grant_level: 'none' })));
      }
      if (path === '/machines') return Promise.resolve(fleet);
      return Promise.resolve(undefined);
    });
    fireEvent(document, new Event('visibilitychange'));
    await screen.findByText('Access needed');
    expect(mocks.useServerAlerts).toHaveBeenLastCalledWith(false, 'minimouse-id:');
    expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(),
      expect.objectContaining({ active: false, binding: undefined }));
    fireEvent.click(screen.getByTestId('machine-strip-retry'));
    await waitFor(() => { expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(),
      expect.objectContaining({ active: true, binding: 'mini/1/1' })); });
  });

  it('checks the registry again when an unreachable machine recovers', async () => {
    window.history.replaceState({}, '', '/?machine=swarminator-id');
    render(<App />);
    const retry = await screen.findByTestId('machine-strip-retry');
    expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(),
      expect.objectContaining({ active: false }));
    mocks.apiFetch.mockResolvedValueOnce([{ ...fleet[1], id: 'swarminator-id', comparison_binding: 'swarminator/2/1' }]);
    fireEvent.click(retry);
    await waitFor(() => { expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.anything(),
      expect.objectContaining({ active: true, binding: 'swarminator/2/1' })); });
  });

  it('keeps remote retry single-flight until the selected-machine refresh settles', async () => {
    let finishRefresh!: () => void;
    const current = mocks.useSystemMonitor();
    const refresh = vi.fn();
    const refreshMetrics = vi.fn(() => new Promise<void>(resolve => { finishRefresh = resolve; }));
    mocks.useSystemMonitor.mockReturnValue({ ...current, isStale: true, refresh, refreshMetrics });
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    render(<App />);

    const retry = await screen.findByTestId('machine-strip-retry');
    fireEvent.click(retry);
    expect(retry).toBeDisabled();
    fireEvent.click(retry);
    expect(refreshMetrics).toHaveBeenCalledOnce();
    expect(refresh).not.toHaveBeenCalled();

    await act(async () => { finishRefresh(); await Promise.resolve(); });
    expect(retry).toBeEnabled();
  });

  it('explains a remote reading failure and offers retry before a first sample', async () => {
    const current = mocks.useSystemMonitor();
    const refresh = vi.fn();
    const refreshMetrics = vi.fn();
    mocks.useSystemMonitor.mockReturnValue({ ...current, metrics: null, lastSuccessfulFetch: null, subsystemErrors: { metrics: { error: 'remote node is not available' } }, refresh, refreshMetrics });
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    render(<App />);
    const machine = await screen.findByTestId('machine-identity-strip');
    expect(machine).toHaveTextContent('Readings unavailable');
    expect(machine).toHaveTextContent('remote node is not available');
    fireEvent.click(screen.getByRole('button', { name: 'Retry now' }));
    expect(refreshMetrics).toHaveBeenCalledOnce();
    expect(refresh).not.toHaveBeenCalled();
  });

  it('keeps a history failure visible independently of current readings and offers retry', async () => {
    const current = mocks.useSystemMonitor();
    const refresh = vi.fn();
    mocks.useSystemMonitor.mockReturnValue({ ...current, metricHistory: { ...history, windowStart: '2026-02-01T23:00:00Z' }, subsystemErrors: { history: { error: 'timeline unavailable' } }, refresh });
    render(<App />);
    await screen.findByTestId('system-monitor-dashboard', {}, { timeout: 5000 });
    expect(await screen.findByText('Readings may be out of date')).toBeInTheDocument();
    expect(screen.getByText('Could not refresh metric history.')).toBeInTheDocument();
    fireEvent.click(screen.getByText('Failure details'));
    expect(screen.getByText(/timeline unavailable.*Previous values may be out of date/)).toBeInTheDocument();
    act(() => { fireEvent.click(screen.getByRole('button', { name: 'Retry' })); });
    expect(refresh).toHaveBeenCalledOnce();
  });

  it('keeps timeline integrity detail available without crowding the overview', async () => {
    const current = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({ ...current, metricHistory: { ...history, missingTimestampCount: 2, invalidTimestampCount: 1 } });
    render(<App />);
    expect(await screen.findByText('3 samples omitted')).toBeInTheDocument();
    expect(screen.getByText('Data quality').closest('[data-rcl-alert]')).toHaveAttribute('data-tone', 'warning');
    expect(screen.getByText('3 samples omitted').closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('3 samples omitted'));
    expect(screen.getByText('2 lacked timestamps; 1 had invalid or future timestamps. Omitted samples are excluded from trends.')).toBeInTheDocument();
  });

  it('exposes dashboard workspace links on the local overview', async () => {
    render(<App />);
    await openDiagnosisTools();
    expect(screen.queryByText('More diagnostics')).not.toBeInTheDocument();
    expect(screen.getByRole('link', { name: 'Top processes' })).toHaveAttribute('href', '/metrics/cpu#process-monitor');
    expect(screen.getByRole('link', { name: 'Memory consumers' })).toHaveAttribute('href', '/metrics/memory#memory-consumers');
    const secondaryRoutes = screen.getByRole('navigation', { name: 'Diagnosis tools' });
    expect(secondaryRoutes.textContent).not.toMatch(/Top processes|Memory consumers/);
    expect(screen.getByRole('link', { name: 'Infrastructure' })).toHaveAttribute('href', '#infrastructure-workspace');
    expect(screen.getByRole('link', { name: 'Investigations' })).toHaveAttribute('href', '#investigations-workspace');
  });

  it('loads only the selected below-fold workspace', async () => {
    vi.useFakeTimers();
    try {
      render(<App />);
      act(() => { vi.advanceTimersByTime(3000); });
      expect(mocks.useServerAlerts.mock.calls.at(-1)?.[0]).toBe(true);
      expect(screen.queryByLabelText('Infrastructure workspace')).not.toBeInTheDocument();
      expect(screen.queryByLabelText('Investigations workspace')).not.toBeInTheDocument();
      expect(mocks.useInvestigationAgents.mock.calls.at(-1)?.[0]?.enabled).toBe(false);

      vi.useRealTimers();
      await openDiagnosisTools();
      fireEvent.click(screen.getByRole('link', { name: 'Infrastructure' }));
      expect(await screen.findByLabelText('Infrastructure workspace')).toBeInTheDocument();
      expect(screen.queryByLabelText('Investigations workspace')).not.toBeInTheDocument();
      fireEvent.click(screen.getByRole('link', { name: 'Investigations' }));
      expect(await screen.findByLabelText('Investigations workspace')).toBeInTheDocument();
      await waitFor(() => { expect(mocks.useInvestigationAgents.mock.calls.at(-1)?.[0]?.enabled).toBe(true); });
      expect(window.location.hash).toBe('#investigations-workspace');
      expect(screen.queryByLabelText('Infrastructure workspace')).not.toBeInTheDocument();
      fireEvent.click(screen.getByTestId('nav-incidents'));
      fireEvent.click(await screen.findByTestId('nav-logs'));
      await waitFor(() => { expect(window.location.pathname).toBe('/logs'); });
      await waitFor(() => { expect(mocks.useServerAlerts.mock.calls.at(-1)?.[0]).toBe(false); });
      await waitFor(() => { expect(mocks.useInvestigationAgents.mock.calls.at(-1)?.[0]?.enabled).toBe(false); });
      fireEvent.click(screen.getByTestId('nav-dashboard'));
      await waitFor(() => { expect(window.location.pathname).toBe('/'); });
      await waitFor(() => { expect(mocks.useServerAlerts.mock.calls.at(-1)?.[0]).toBe(true); });
    } finally {
      vi.useRealTimers();
    }
  });

  it('restores a deferred workspace from a shared overview hash on direct load', async () => {
    window.history.replaceState({}, '', '/#investigations-workspace');
    render(<App />);
    expect(await screen.findByLabelText('Investigations workspace')).toBeInTheDocument();
    expect(await screen.findByText('Investigations panel loaded. Data may still be loading.', {}, { timeout: 5000 })).toHaveAttribute('role', 'status');
  });

  it('opens the ownership workspace at the existing process section', async () => {
    const scroll = vi.spyOn(shellScroll, 'revealInMain');
    render(<App />);
    await screen.findByTestId('system-monitor-dashboard', {}, { timeout: 15_000 });
    fireEvent.click(await screen.findByRole('link', { name: 'Top processes' }, { timeout: 5000 }));
    const destination = await screen.findByLabelText('Process monitor', {}, { timeout: 10_000 });
    expect(destination).toHaveAttribute('tabindex', '-1');
    await waitFor(() => { expect(destination).toHaveFocus(); });
    await waitFor(() => { expect(scroll).toHaveBeenCalledWith(destination); });
    scroll.mockRestore();
  });

  it('opens CPU and memory investigation fragments on direct load', async () => {
    const scroll = vi.spyOn(shellScroll, 'revealInMain');
    try {
      for (const [path, section] of [
        ['/metrics/cpu#process-monitor', 'process-monitor'],
        ['/metrics/memory#memory-consumers', 'memory-consumers'],
      ]) {
        cleanup();
        window.history.replaceState({}, '', path);
        render(<App />);
        const destination = await screen.findByLabelText(section === 'process-monitor' ? 'Process monitor' : 'Top memory consumers', {}, { timeout: 10_000 });
        await waitFor(() => { expect(destination).toHaveFocus(); });
        await waitFor(() => { expect(scroll).toHaveBeenCalledWith(destination); });
        scroll.mockClear();
      }
    } finally {
      scroll.mockRestore();
    }
  }, 15000);

  it('keeps a delayed workspace visible until the user takes control', async () => {
    const target = document.createElement('section');
    target.getBoundingClientRect = () => new DOMRect(0, window.innerHeight + 100, 0, 0);
    const main = document.createElement('main');
    main.id = 'vega-main';
    document.body.appendChild(main);
    main.appendChild(target);
    const scrollMain = vi.spyOn(main, 'scrollTop', 'set');
    const stop = revealWorkspace(() => target);
    await waitFor(() => { expect(scrollMain).toHaveBeenCalledTimes(1); });
    const unrelated = document.createElement('div');
    document.body.appendChild(unrelated);
    unrelated.appendChild(document.createElement('p'));
    await new Promise(resolve => setTimeout(resolve, 50));
    expect(scrollMain).toHaveBeenCalledTimes(1);
    unrelated.remove();
    target.appendChild(document.createElement('p'));
    await waitFor(() => { expect(scrollMain).toHaveBeenCalledTimes(2); });
    window.dispatchEvent(new Event('wheel'));
    target.appendChild(document.createElement('p'));
    await new Promise(resolve => setTimeout(resolve, 50));
    expect(scrollMain).toHaveBeenCalledTimes(2);
    stop();
    main.remove();
  });

  it('opens a phone detail disclosure before revealing a deep-linked section', async () => {
    const target = document.createElement('section');
    target.dataset.detailSection = 'process-monitor';
    const disclosure = document.createElement('details');
    disclosure.append(document.createElement('summary'), document.createElement('div'));
    target.append(disclosure);
    document.body.append(target);
    const stop = revealWorkspace(() => target);
    await waitFor(() => expect(disclosure).toHaveAttribute('open'));
    stop();
    target.remove();
  });

  it('focuses a delayed keyboard destination without reclaiming focus after user input', async () => {
    const target = document.createElement('section');
    target.tabIndex = -1;
    let mounted = false;
    const stop = revealWorkspace(() => mounted ? target : null, true);
    document.body.appendChild(target);
    mounted = true;
    target.appendChild(document.createElement('p'));
    await waitFor(() => expect(target).toHaveFocus());
    const other = document.createElement('button');
    document.body.appendChild(other);
    window.dispatchEvent(new Event('keydown'));
    other.focus();
    target.appendChild(document.createElement('p'));
    await new Promise(resolve => setTimeout(resolve, 50));
    expect(other).toHaveFocus();
    stop();
    target.remove();
    other.remove();
  });

  it('announces a requested lazy workspace panel without claiming its data is ready', async () => {
    render(<App />);
    await openDiagnosisTools();
    fireEvent.click(screen.getByRole('link', { name: 'Investigations' }), { detail: 0 });
    expect(await screen.findByText('Investigations panel loaded. Data may still be loading.')).toHaveAttribute('role', 'status');
    fireEvent.click(screen.getByTestId('nav-incidents'));
    fireEvent.click(await screen.findByTestId('nav-logs'));
    await waitFor(() => { expect(window.location.pathname).toBe('/logs'); });
    await waitFor(() => expect(screen.queryByText('Investigations panel loaded. Data may still be loading.')).not.toBeInTheDocument());
    fireEvent.click(screen.getByTestId('nav-dashboard'));
    await waitFor(() => { expect(window.location.pathname).toBe('/'); });
    expect(await screen.findByLabelText('Investigations workspace')).toBeInTheDocument();
    await waitFor(() => expect(screen.queryByText('Investigations panel loaded. Data may still be loading.')).not.toBeInTheDocument());
  });

  it('keeps five machine-scoped destinations in one phone navigation bar', async () => {
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    vi.spyOn(window, 'matchMedia').mockImplementation(query => ({
      matches: query === '(max-width: 48rem)',
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => false,
    }));
    render(<App />);

    expect(screen.getAllByRole('navigation', { name: 'Primary' })).toHaveLength(1);
    const compositions = await screen.findAllByTestId('overview-composition');
    expect(compositions).toHaveLength(1);
    expect(compositions[0]).toHaveClass('overview-composition');
    const destinations = (root: Element) => Array.from(root.querySelectorAll<HTMLAnchorElement>('a[data-testid^="nav-"]')).map(link => {
      const target = new URL(link.href);
      return [link.dataset.testid, target.pathname, target.search];
    });
    const tabs = screen.getByTestId('app-shell-tabs');
    const tabDestinations = destinations(tabs);
    expect(tabDestinations).toEqual([
      ['nav-dashboard', '/', '?machine=minimouse-id'],
      ['nav-plan', '/plan', '?machine=minimouse-id'],
      ['nav-workloads', '/workloads', '?machine=minimouse-id'],
      ['nav-history', '/history', '?machine=minimouse-id'],
      ['nav-incidents', '/incidents', '?machine=minimouse-id'],
    ]);

    fireEvent.click(screen.getByTestId('nav-incidents'));
    await waitFor(() => {
      expect(window.location.pathname).toBe('/incidents');
      expect(window.location.search).toBe('?machine=minimouse-id');
    });
    expect(await screen.findByRole('heading', { name: 'Incidents' })).toBeInTheDocument();
  });

  it('keeps copied navigation links inside the hosted proxy and on the selected machine', async () => {
    mocks.getProxyInfo.mockReturnValue({
      generatedAt: '2026-12-09T00:00:00Z',
      primary: { path: '/apps/system-monitor/proxy' },
      basePath: '/apps/system-monitor/proxy',
    });
    window.history.replaceState({}, '', '/apps/system-monitor/proxy/?machine=minimouse-id');
    render(<App />);

    const incidentsLink = await screen.findByTestId('nav-incidents');
    expect(incidentsLink).toHaveAttribute('href', '/apps/system-monitor/proxy/incidents?machine=minimouse-id');
    fireEvent.click(incidentsLink);
    await waitFor(() => { expect(window.location.pathname).toBe('/apps/system-monitor/proxy/incidents'); });
    expect(window.location.search).toBe('?machine=minimouse-id');
  });

  it('follows and restores Logs scroll in the main pane', async () => {
    render(<App />);
    fireEvent.click(screen.getByTestId('nav-incidents'));
    fireEvent.click(await screen.findByTestId('nav-logs'));
    await screen.findByRole('heading', { name: 'Logs' });

    const main = screen.getByTestId('app-shell-main');
    main.scrollTop = 36;
    fireEvent.scroll(main);
    expect(await screen.findByText(/Log updates paused/)).toHaveTextContent('Host collection continues');
    fireEvent.click(screen.getByRole('button', { name: 'Return to latest' }));
    await waitFor(() => { expect(main.scrollTop).toBe(0); });
  });

  it('makes Reports a single directly navigable workspace', async () => {
    render(<App />);
    fireEvent.click(screen.getByTestId('nav-incidents'));
    fireEvent.click(await screen.findByTestId('nav-reports'));
    await waitFor(() => { expect(window.location.pathname).toBe('/reports'); });
    expect(await screen.findByRole('heading', { name: 'Reports' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generate daily' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generate weekly' })).toBeInTheDocument();
  });

  it('does not retain a local workspace announcement after changing subject', async () => {
    render(<App />);
    await openDiagnosisTools();
    fireEvent.click(screen.getByRole('link', { name: 'Investigations' }), { detail: 0 });
    // The chunk may already be warm; don't require a transient loading frame.
    expect(await screen.findByText('Investigations panel loaded. Data may still be loading.', {}, { timeout: 15000 })).toBeInTheDocument();
    fireEvent.click(await screen.findByTestId('machine-picker'));
    fireEvent.click(await screen.findByRole('option', { name: /minimouse/ }));
    await waitFor(() => expect(screen.queryByText('Investigations panel loaded. Data may still be loading.')).not.toBeInTheDocument());
    fireEvent.click(await screen.findByTestId('machine-picker'));
    fireEvent.click(await screen.findByRole('option', { name: /This machine/ }));
    await waitFor(() => { expect(window.location.search).toBe(''); });
    expect(screen.queryByText('Investigations panel loaded. Data may still be loading.')).not.toBeInTheDocument();
  }, 15000);

  it('retains an unknown subject until the operator deliberately returns locally', async () => {
    window.history.replaceState({}, '', '/?machine=retired-node');
    render(<App />);

    expect(await screen.findByRole('status')).toHaveTextContent('retired-node');
    await waitFor(() => { expect(screen.getByRole('status')).toHaveTextContent('No readings are shown.'); });
    expect(window.location.search).toBe('?machine=retired-node');
    expect(screen.queryByText(/OPEN CPU DETAIL/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Back to this computer' }));
    expect(window.location.search).toBe('');
  });

  it('does not describe this computer under another machine\'s name', async () => {
    window.history.replaceState({}, '', '/?machine=minimouse-id');
    render(<App />);

    await screen.findByTestId('machine-identity-strip');
    // Remote overview renders the same machine-scoped evidence panels as local,
    // using the selected node's own alerts, investigations and history.
    expect(screen.queryByTestId('local-only-panels')).not.toBeInTheDocument();
    expect(screen.queryByText('Remote alerts aren\'t evaluated')).not.toBeInTheDocument();
  });

  it('loads process detail on a remote CPU detail route through the relay', async () => {
    window.history.replaceState({}, '', '/metrics/cpu?machine=minimouse-id');
    render(<App />);
    await openDetailSection('Process monitor');
    expect(await screen.findByText(/Total Processes/)).toBeInTheDocument();
    expect(screen.queryByText(/Process detail is not available for remote machines/)).not.toBeInTheDocument();
  });

  it('opens remote disk detail without the local-only notice', async () => {
    window.history.replaceState({}, '', '/metrics/disk?machine=minimouse-id');
    render(<App />);
    expect(await screen.findByText('Storage', {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByText('Disk detail is local only')).not.toBeInTheDocument();
  }, 15000);

  it('renders machine workspaces for a remote subject with writes disabled', async () => {
    window.history.replaceState({}, '', '/incidents?machine=minimouse-id');
    render(<App />);
    expect(await screen.findByRole('heading', { name: 'Incidents' })).toBeInTheDocument();
    expect(screen.queryByText('Incidents is local only')).not.toBeInTheDocument();

    await openPath('/plan?machine=minimouse-id');
    expect(await screen.findByTestId('system-monitor-capacity', {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByText('Plan is local only')).not.toBeInTheDocument();

    await openPath('/scripts?machine=minimouse-id');
    expect(await screen.findByRole('heading', { name: 'Scripts' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /New script/i })).toBeDisabled();

    await openPath('/reports?machine=minimouse-id');
    expect(await screen.findByRole('heading', { name: 'Reports' })).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Generate daily' })).toBeDisabled();
  }, 15000);

  it('has one computer picker on Plan, and leaves the other pages on the last computer when all are shown', async () => {
    window.history.replaceState({}, '', '/plan?machine=minimouse-id');
    render(<App />);
    const picker = await screen.findByRole('combobox', { name: 'Computer' }, { timeout: 5000 });
    expect(screen.queryByTestId('machine-picker')).not.toBeInTheDocument();
    fireEvent.change(picker, { target: { value: '' } });
    await waitFor(() => { expect(window.location.search).toBe(''); });
    expect(new URL(screen.getByTestId<HTMLAnchorElement>('nav-plan').href).search).toBe('');
    fireEvent.click(screen.getByTestId('nav-history'));
    await waitFor(() => { expect(window.location.pathname + window.location.search).toBe('/history?machine=minimouse-id'); });
    expect(await screen.findByTestId('machine-picker')).toHaveTextContent('minimouse');
  }, 15000);

  it.each([
    ['/logs', 'Logs'], ['/forensics', 'Crash Forensics'],
  ])('opens %s for a remote subject and fetches its node-scoped data', async (path, heading) => {
    window.history.replaceState({}, '', `${path}?machine=minimouse-id`);
    render(<App />);
    expect(await screen.findByText(heading, { selector: 'h1, h2, h3' }, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.queryByText(/is local only/)).not.toBeInTheDocument();
    if (path === '/logs') await waitFor(() => { expect(mocks.fetchLogs).toHaveBeenCalled(); });
    else await waitFor(() => { expect(mocks.fetchForensicsSummary).toHaveBeenCalled(); });
  }, 15000);

  it('shows no readings at all for a machine it cannot reach', async () => {
    window.history.replaceState({}, '', '/?machine=swarminator-id');
    render(<App />);

    const machine = await screen.findByTestId('machine-identity-strip');
    expect(machine).toHaveTextContent('Unavailable');
    expect(machine).toHaveTextContent('No readings');
    // Empty metric cards under this note would read as measurements of zero.
    expect(screen.queryByText(/OPEN CPU DETAIL/i)).not.toBeInTheDocument();
    // And it does not report vitals, so it must not be said to.
    expect(screen.queryByTestId('local-only-panels')).not.toBeInTheDocument();
  });

  it('renders the live dashboard and deferred operator sections', async () => {
    render(<App />);

    expect(within(screen.getByTestId('app-shell')).getByRole('link', { name: 'Vega home' })).toHaveTextContent('Overview');
    expect(screen.getByTestId('nav-dashboard')).toHaveAttribute('aria-current', 'page');
    expect(screen.getByText('CPU usage')).toBeInTheDocument();
    expect(screen.getByText('Disk I/O')).toBeInTheDocument();
    expect(screen.getByRole('article', { name: 'Disk I/O' })).not.toHaveTextContent('space used');
    await openDiagnosisTools();
    fireEvent.click(screen.getByRole('link', { name: 'Infrastructure' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Infrastructure' })).toBeInTheDocument(), { timeout: 5000 });
    fireEvent.click(screen.getByRole('link', { name: /Investigations/ }));
    await waitFor(() => { expect(screen.getAllByRole('heading', { name: /^REPORTS$/i }).length).toBeGreaterThan(0); }, { timeout: 5000 });
    expect(screen.getByText('No qualifying changes found in this window.')).toBeInTheDocument();
  }, 15000);

  it('uses one all-clear summary instead of repeating an empty alert card', async () => {
    const base = mocks.useSystemMonitor();
    const observedAt = timestampFromDate(new Date());
    const currentMetric = (value: number) => ({ ...metric(value), observedAt });
    mocks.useSystemMonitor.mockReturnValue({
      ...base,
      metrics: { ...base.metrics, cpu: currentMetric(22), memory: currentMetric(44) },
      healthStatus: { ...base.healthStatus, processor_active: true },
    });
    mocks.useServerAlerts.mockReturnValue({
      alerts: [],
      feed: { status: 'ready', evaluatedAt: new Date().toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] },
    });

    render(<App />);

    expect(await screen.findByRole('heading', { name: 'No active alerts' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Active alerts' })).not.toBeInTheDocument();
    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    const signals = screen.getByRole('region', { name: 'Current signals' });
    const context = screen.getByRole('complementary', { name: 'Supporting diagnostics' });
    expect(assessment.compareDocumentPosition(signals) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(signals.compareDocumentPosition(context) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('keeps the overview compact until alert content is actionable', async () => {
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({
      ...base,
      metrics: null,
      isLoading: true,
      healthStatus: null,
      isCheckingHealth: true,
    });
    mocks.useServerAlerts.mockReturnValue({ alerts: [], feed: { status: 'loading', ruleIssues: [] } });

    const view = render(<App />);
    const composition = await screen.findByTestId('overview-composition');
    const assessment = screen.getByRole('region', { name: 'Current system assessment' });
    const alertStatus = assessment.querySelector('.overview-assessment__alerts');
    expect(alertStatus).toBeNull();
    expect(composition.querySelector('.overview-composition__context--paired')).toBeNull();
    const signals = composition.querySelector('.overview-composition__signals');
    const context = composition.querySelector('.overview-composition__context');
    expect(screen.getByRole('heading', { name: 'Collecting readings' })).toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Current system assessment' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Active alerts' })).not.toBeInTheDocument();

    const now = timestampFromDate(new Date());
    const currentMetric = (value: number) => ({ ...metric(value), observedAt: now });
    mocks.useSystemMonitor.mockReturnValue({
      ...base,
      metrics: { ...base.metrics, cpu: currentMetric(22), memory: currentMetric(44) },
      healthStatus: { ...base.healthStatus, processor_active: true },
      isCheckingHealth: false,
    });
    mocks.useServerAlerts.mockReturnValue({
      alerts: [],
      feed: { status: 'ready', evaluatedAt: new Date().toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] },
    });
    view.rerender(<App />);

    expect(screen.getByTestId('overview-composition')).toBe(composition);
    expect(assessment.querySelector('.overview-assessment__alerts')).toBeNull();
    expect(composition.querySelector('.overview-composition__context--paired')).toBeNull();
    expect(composition.querySelector('.overview-composition__signals')).toBe(signals);
    expect(composition.querySelector('.overview-composition__context')).toBe(context);
    expect(screen.getByRole('heading', { name: 'No active alerts' })).toBeInTheDocument();
    expect(screen.queryByRole('heading', { name: 'Active alerts' })).not.toBeInTheDocument();

    mocks.useServerAlerts.mockReturnValue({
      alerts: [{ id: 'cpu-critical', category: 'cpu_usage', severity: 'critical', message: 'CPU elevated', timestamp: new Date().toISOString(), resolved: false }],
      feed: { status: 'ready', evaluatedAt: new Date().toISOString(), evaluationIntervalSeconds: 20, ruleIssues: [] },
    });
    view.rerender(<App />);

    expect(screen.getByTestId('overview-composition')).toBe(composition);
    expect(assessment.querySelector('.overview-assessment__alerts')).not.toBeNull();
    expect(composition.querySelector('.overview-composition__context--paired')).toBeNull();
    expect(composition.querySelector('.overview-composition__signals')).toBe(signals);
    expect(composition.querySelector('.overview-composition__context')).toBe(context);
    expect(screen.getByRole('region', { name: 'Current system assessment' })).toBe(assessment);
    expect(assessment).toContainElement(screen.getByRole('heading', { name: 'Active alerts' }));
    expect(assessment.querySelectorAll('[data-rcl-badge]')).toHaveLength(1);
    expect(composition.querySelectorAll('.metric-card [data-rcl-badge]')).toHaveLength(0);
    expect(screen.getByRole('heading', { name: 'System needs attention' })).toBeInTheDocument();
    expect(composition.querySelector('.overview-composition__context--paired')).toBeNull();
  });

  it('does not present a stale processor observation as an all-clear', async () => {
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({ ...base, healthStale: true });

    render(<App />);

    const assessment = await screen.findByRole('region', { name: 'Current system assessment' });
    expect(assessment).toHaveAttribute('data-state', 'unknown');
    expect(await screen.findByRole('heading', { name: 'Checks incomplete' })).toBeInTheDocument();
    fireEvent.click(screen.getByText('Why?'));
    expect(screen.getByText(/monitoring processor status is stale/)).toBeInTheDocument();
  });

  it('keeps one retry and source diagnostics when a detail page loses its connection', async () => {
    window.history.replaceState({}, '', '/metrics/memory');
    const error = { error: 'connection interrupted' };
    mocks.useSystemMonitor.mockReturnValue({
      ...mocks.useSystemMonitor(), isStale: true,
      subsystemErrors: { metrics: error, history: error, detailedMetrics: error },
    });
    render(<App />);
    expect(await screen.findByText('Failure details')).toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: /^Retry$/ })).toHaveLength(1);
    expect(screen.queryByText('Updates delayed')).toBeNull();
    expect(screen.queryByText('Refresh now')).toBeNull();
  });

  it('keeps the global stale notice and refresh action after removing duplicate overview labels', async () => {
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({ ...base, isStale: true });

    render(<App />);

    expect(await screen.findByText('Updates delayed')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: /Refresh now/ })).toBeInTheDocument();
    expect(screen.queryByText('Current readings are stale')).not.toBeInTheDocument();
    expect(screen.queryByText(/^Stale ·/)).not.toBeInTheDocument();
  });

  it('loads every governed route and returns to the dashboard', async () => {
    render(<App />);
    const routes: Array<[string, RegExp]> = [
      ['/forensics', /Crash Forensics/], ['/logs', /Logs/], ['/capacity', /^Plan$/], ['/workloads', /^Workloads$/], ['/history', /^History$/], ['/incidents', /^Incidents$/], ['/scripts', /^Scripts$/],
      ['/metrics/cpu', /^CPU$/], ['/metrics/memory', /^Memory$/], ['/metrics/network', /^Network$/],
      ['/metrics/gpu', /^GPU$/], ['/metrics/disk', /^Storage$/],
    ];
    for (const [route, title] of routes) {
      await openPath(route);
      await waitFor(() => {
        const landmark = route.startsWith('/metrics/')
          ? screen.getByRole('heading', { level: 1, name: title })
          : screen.getAllByText(title, { selector: 'h1, h2, h3' })[0];
        expect(landmark).toBeInTheDocument();
      }, { timeout: 5000 });
      expect(document.querySelector('main')).toBeTruthy();
    }
    await openPath('/');
    expect(await screen.findByText('CPU usage')).toBeInTheDocument();
  }, 20000);

  it('enables process collection only while CPU diagnosis is open', async () => {
    render(<App />);
    expect(mocks.useSystemMonitor.mock.calls.at(-1)?.[1]).toMatchObject({ processes: false });

    await openPath('/metrics/cpu');
    await waitFor(() => { expect(mocks.useSystemMonitor.mock.calls.at(-1)?.[1]).toMatchObject({ processes: true }); });

    await openPath('/metrics/memory');
    await waitFor(() => { expect(mocks.useSystemMonitor.mock.calls.at(-1)?.[1]).toMatchObject({ processes: false }); });
  });

  it('shows honest detail states while its first current reading is pending', async () => {
    window.history.replaceState({}, '', '/metrics/memory');
    const base = mocks.useSystemMonitor();
    mocks.useSystemMonitor.mockReturnValue({ ...base, metrics: null, detailedMetrics: null, isLoading: true });

    render(<App />);

    expect(await screen.findByRole('heading', { name: 'Memory' })).toBeInTheDocument();
    expect(screen.getByText('Utilization not measured')).toBeInTheDocument();
    expect(screen.getByText('Memory pressure has not been measured.')).toBeInTheDocument();
    expect(screen.queryByRole('status', { name: 'Opening view' })).not.toBeInTheDocument();
  });

  it('requests interface history only while the packet chart is open and supports deep links', async () => {
    render(<App />);
    await openPath('/metrics/network');
    const title = 'Packet rate by interface';
    await screen.findByText(title);
    const requested = (enabled: boolean) => {
      expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(expect.any(Number), expect.objectContaining({ interfaceHistory: enabled }));
    };
    requested(false);
    await openDetailSection(title);
    await waitFor(() => { requested(true); });
    expect(new URLSearchParams(window.location.search).get('packets')).toBe('1');
    fireEvent.click(screen.getByText(title));
    await waitFor(() => { requested(false); });
    await openPath('/metrics/network?packets=1');
    await waitFor(() => { requested(true); });
    expect(screen.getByText(title).closest('details')).toHaveAttribute('open');
    await openPath('/metrics/cpu?packets=1');
    await waitFor(() => { requested(false); });
  });

  it('opens disk diagnosis with history, switches mounted volumes, and shares its time range', async () => {
    const fallback = mocks.protoFetch.getMockImplementation();
    mocks.protoFetch.mockImplementation((url: string, parser: Parser, options?: unknown) => {
      if (url.startsWith('/metrics/disk/details')) {
        const activeMount = url.includes('mount=%2Fdata') ? '/data' : '/';
        return Promise.resolve(parser({
          active_mount: activeMount,
          depth: 2,
          partitions: [
            { device: '/dev/root', mount_point: '/', size_bytes: '10000000000', size_human: '10 GB', used_bytes: '8000000000', used_human: '8 GB', available_bytes: '2000000000', available_human: '2 GB', use_percent: 80, status: 'measured', provenance: 'fixture/mounts', observed_at: new Date().toISOString(), freshness_budget_seconds: 60 },
            { device: '/dev/data', mount_point: '/data', size_bytes: '20000000000', size_human: '20 GB', used_bytes: '4000000000', used_human: '4 GB', available_bytes: '16000000000', available_human: '16 GB', use_percent: 20, status: 'measured', provenance: 'fixture/mounts', observed_at: new Date().toISOString(), freshness_budget_seconds: 60 },
          ],
          top_directories: [],
          largest_files: [],
          notes: [],
        }));
      }
      return fallback?.(url, parser, options);
    });

    render(<App />);
    await openPath('/metrics/disk');
    expect(await screen.findByText('Storage', {}, { timeout: 5000 })).toBeInTheDocument();
    expect(screen.getByText('Root volume history').closest('summary')).toBeInTheDocument();
    expect(document.querySelector('[role="img"][aria-label="Root volume usage history"]')).toBeInTheDocument();
    expect(screen.getAllByText('Sample 1 of 1')).toHaveLength(1);
    await openDetailSection('Disk I/O history');
    expect(document.querySelector('[role="img"][aria-label="Disk I/O history"]')).toBeInTheDocument();
    expect(screen.getAllByText('Sample 1 of 1')).toHaveLength(2);
    await openDetailSection('Volumes · 2');
    expect(await screen.findByRole('button', { name: /\/data/ })).toHaveAttribute('aria-pressed', 'false');
    fireEvent.click(screen.getByRole('button', { name: /\/data/ }));
    await waitFor(() => expect(screen.getByText('20.0% utilized on /data')).toBeInTheDocument());
    expect(mocks.protoFetch).toHaveBeenCalledWith(expect.stringContaining('mount=%2Fdata'), expect.any(Function), expect.anything());

    const user = await import('@testing-library/user-event').then(module => module.default.setup());
    await user.selectOptions(screen.getByLabelText('Shared time range'), '24h');
    expect(mocks.useSystemMonitor).toHaveBeenLastCalledWith(24 * 60 * 60, expect.anything());
  }, 15000);

  it('exercises operator controls and shared time state', async () => {
    const user = await import('@testing-library/user-event').then(module => module.default.setup());
    render(<App />);
    await user.selectOptions(screen.getByLabelText('Shared time range'), '24h');
    expect(screen.queryByText(/Showing Past/)).not.toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Pause monitoring view updates' }));
    expect(screen.getByRole('button', { name: 'Resume monitoring view updates' })).toHaveAttribute('aria-pressed', 'true');
    await user.click(screen.getByRole('button', { name: 'Open tools' }));
    await user.click(screen.getByTitle('Toggle system output'));
    await user.click(screen.getByRole('button', { name: 'Open tools' }));
    await user.click(screen.getByTitle('Open system settings'));
    await waitFor(() => expect(screen.getByText('Vega settings')).toBeInTheDocument(), { timeout: 5000 });
  }, 15000);

  it('toggles dashboard cards and deferred panels in both directions', async () => {
    render(<App />);
    await openDiagnosisTools();
    fireEvent.click(screen.getByRole('link', { name: 'Infrastructure' }));
    await waitFor(() => expect(screen.getByRole('button', { name: 'Infrastructure' })).toBeInTheDocument(), { timeout: 5000 });
    const cpuCard = screen.getByText('CPU usage').closest('.metric-card');
    if (!cpuCard) throw new Error('CPU card was not rendered');
    fireEvent.click(cpuCard);
    fireEvent.click(cpuCard);
    const infrastructure = screen.getByRole('button', { name: 'Infrastructure' });
    fireEvent.click(infrastructure);
    fireEvent.click(infrastructure);
  });

});
