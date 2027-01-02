import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { InvestigationSchema } from '@vrooli/proto-types/system-monitor/v1/investigations/investigations_pb';
import { InvestigationStatus } from '@vrooli/proto-types/system-monitor/v1/investigations/investigation_enums_pb';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { InvestigationScript } from '../../../types';
import { InvestigationScriptsPanel } from './InvestigationScriptsPanel';
import { InvestigationsPanel } from './InvestigationsPanel';
import { InvestigationScriptSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';

const mocks = vi.hoisted(() => ({
  protoFetch: vi.fn(),
  apiFetch: vi.fn(),
  showApiError: vi.fn(),
}));

vi.mock('../../../shared/api/apiFetch', () => ({
  protoFetch: mocks.protoFetch,
  apiFetch: mocks.apiFetch,
  extractErrorMessage: (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback,
}));
vi.mock('../../../shared/api/proto-contracts/metrics-details', () => ({
  parseDetailedMetrics: vi.fn(),
  parseProcessMonitorData: vi.fn(),
  parseInfrastructureMonitorData: vi.fn(),
}));
vi.mock('../../../shared/api/proto-contracts/scripts', () => ({
  parseListScriptsResponse: vi.fn(),
  parseListRunsResponse: vi.fn(),
  parseGetScriptResponse: vi.fn(),
}));
vi.mock('../../../shared/api/proto-contracts/investigations', () => ({
  parseInvestigation: vi.fn(),
}));
vi.mock('../../../shared/hooks/usePolling', () => ({ usePolling: vi.fn() }));
vi.mock('../../../shared/notifications/useApiErrorNotification', () => ({
  useApiErrorNotification: () => mocks.showApiError,
}));

const timestamp = timestampFromDate(new Date('2026-01-01T00:00:00Z'));

const scripts: InvestigationScript[] = [
  create(InvestigationScriptSchema, { id: 'disk-check', name: 'Disk check', description: 'Inspect disk pressure', category: 'storage', author: 'system', enabled: true, executionMode: 'native' }),
  create(InvestigationScriptSchema, { id: 'cpu-check', name: 'CPU check', description: 'Inspect CPU pressure', category: 'performance', author: 'system', enabled: true, executionMode: 'native' }),
  create(InvestigationScriptSchema, { id: 'disabled', name: 'Disabled check', description: 'Not available', category: 'system', author: 'system', enabled: false, executionMode: 'shell', skipReason: 'tool missing' }),
];

describe('investigation operator panels', () => {
  afterEach(() => {
    vi.clearAllMocks();
    vi.useRealTimers();
  });

  it('loads, filters, opens, refreshes, and creates investigation scripts', async () => {
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/investigations/scripts') return Promise.resolve({ scripts });
      if (url === '/investigations/runs?limit=5') return Promise.resolve({ runs: [
        { id: 'run-1', entryId: 'disk-check', status: 'completed', durationSeconds: 0.12 },
      ] });
      return Promise.resolve({ script: scripts[0], content: 'echo disk' });
    });
    const onOpen = vi.fn();
    const onShowAll = vi.fn();
    render(<InvestigationScriptsPanel onOpenScriptEditor={onOpen} maxVisible={1} onShowAll={onShowAll} />);
    expect(await screen.findByText('INVESTIGATION SCRIPTS')).toBeInTheDocument();
    expect(await screen.findByText('Disk check')).toBeInTheDocument();
    expect(screen.queryByText('Disabled check')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Show More Scripts' }));
    expect(onShowAll).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByText('Disk check'));
    await waitFor(() => { expect(onOpen).toHaveBeenCalledWith(scripts[0], 'echo disk', 'view'); });
    fireEvent.click(screen.getByRole('button', { name: 'New script' }));
    expect(onOpen).toHaveBeenCalledWith(undefined, '', 'create');
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledTimes(3); });
    fireEvent.click(screen.getByRole('button', { name: /history/i }));
    expect(await screen.findByText(/Recent runs: disk-check completed/)).toBeInTheDocument();
  });

  it('shows script loading failures, retries them, and supports embedded empty state', async () => {
    mocks.protoFetch.mockRejectedValueOnce(new Error('scripts unavailable')).mockResolvedValueOnce({ scripts: [] });
    const onOpen = vi.fn();
    render(<InvestigationScriptsPanel onOpenScriptEditor={onOpen} />);
    expect(await screen.findByRole('alert')).toHaveTextContent('Failed to load scripts');
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    await waitFor(() => expect(screen.getByText('No scripts available')).toBeInTheDocument());
    render(<InvestigationScriptsPanel onOpenScriptEditor={onOpen} embedded />);
    expect(await screen.findByText('No scripts available')).toBeInTheDocument();
  });

  it('keeps the last successful script list visible when a refresh fails', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ scripts: [scripts[0]] }).mockRejectedValueOnce(new Error('refresh unavailable'));
    render(<InvestigationScriptsPanel onOpenScriptEditor={vi.fn()} />);
    expect(await screen.findByText('Disk check')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Refresh' }));
    expect(await screen.findByText('Refresh failed')).toBeInTheDocument();
    expect(screen.getByText('Disk check')).toBeInTheDocument();
    expect(screen.queryByText('No scripts available')).not.toBeInTheDocument();
  });

  it('settles a stalled initial inventory read into a retryable failure', async () => {
    vi.useFakeTimers();
    mocks.protoFetch.mockImplementation(() => new Promise(() => {}));
    render(<InvestigationScriptsPanel onOpenScriptEditor={vi.fn()} />);

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });

    expect(screen.getByRole('alert')).toHaveTextContent('Failed to load scripts');
    expect(screen.getByRole('button', { name: 'Retry' })).toBeEnabled();
    expect(screen.getByRole('region', { name: 'INVESTIGATION SCRIPTS' })).not.toHaveAttribute('aria-busy', 'true');
    expect(mocks.protoFetch.mock.calls[0]?.[2]?.signal.aborted).toBe(true);
  });

  it('handles empty and unavailable run history', async () => {
    mocks.protoFetch.mockImplementation((url: string) => {
      if (url === '/investigations/scripts') return Promise.resolve({ scripts: [scripts[0]] });
      if (url === '/investigations/runs?limit=5') return Promise.resolve({});
      return Promise.resolve({});
    });
    render(<InvestigationScriptsPanel onOpenScriptEditor={vi.fn()} />);
    expect(await screen.findByText('INVESTIGATION SCRIPTS')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /history/i }));
    await waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledWith('/investigations/runs?limit=5', expect.anything(), expect.objectContaining({ signal: expect.any(AbortSignal) })); });
    expect(screen.queryByText(/Recent runs:/)).not.toBeInTheDocument();

    mocks.protoFetch.mockRejectedValueOnce(new Error('history unavailable'));
    fireEvent.click(screen.getByRole('button', { name: /history/i }));
    await waitFor(() => { expect(mocks.showApiError).toHaveBeenCalledWith(expect.any(Error)); });
  });

  it('filters scripts by metadata', async () => {
    mocks.protoFetch.mockResolvedValue({ scripts });
    render(<InvestigationScriptsPanel onOpenScriptEditor={vi.fn()} searchFilter="storage" />);
    expect(await screen.findByText('Disk check')).toBeInTheDocument();
    expect(screen.queryByText('CPU check')).not.toBeInTheDocument();
  });

  it('shows source loading on the selected shared script row', async () => {
    let finishSource: ((value: { script?: InvestigationScript; content?: string }) => void) | undefined;
    mocks.protoFetch.mockImplementation((url: string) => url === '/investigations/scripts'
      ? Promise.resolve({ scripts: [scripts[0]] })
      : new Promise(resolve => { finishSource = resolve; }));
    render(<InvestigationScriptsPanel onOpenScriptEditor={vi.fn()} />);

    const row = await screen.findByRole('button', { name: /Disk check/ });
    fireEvent.click(row);
    expect(row).toHaveAttribute('aria-busy', 'true');
    finishSource?.({ script: scripts[0], content: 'echo disk' });
    await waitFor(() => expect(row).not.toHaveAttribute('aria-busy', 'true'));
  });

  it('renders investigation metadata, empty states, and trigger failures', async () => {
    mocks.apiFetch.mockResolvedValue({});
    const investigation = create(InvestigationSchema, {
      id: 'inv-1', status: InvestigationStatus.COMPLETED, startTime: timestamp,
      findings: 'Disk is healthy', progress: 70, confidenceScore: 0.8,
      details: {
        operation_mode: 'auto-fix', risk_level: 'low', agent_model: 'model-x',
        agent_resource: 'ollama', user_note: 'check storage', auto_fix: true,
      },
    });
    render(<InvestigationsPanel investigations={[investigation]} />);
    expect(screen.getByText('Investigation inv-1')).toBeInTheDocument();
    expect(screen.getByText('Investigation inv-1').closest('[data-rcl-card]')).toHaveAttribute('data-variant', 'inset');
    expect(screen.getByText('completed').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'success');
    expect(screen.getByText('Auto-Fix').closest('[data-rcl-status-badge]')).toHaveAttribute('data-tone', 'info');
    expect(screen.getByText('Disk is healthy')).toBeInTheDocument();
    expect(screen.getByText('Progress: 70%')).toBeInTheDocument();
    expect(screen.getByRole('progressbar', { name: 'Investigation inv-1 progress' })).toHaveAttribute('aria-valuenow', '70');
    expect(screen.getByText('80%')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /run anomaly check/i }));
    await waitFor(() => { expect(mocks.apiFetch).toHaveBeenCalledWith('/investigations/trigger', expect.objectContaining({ method: 'POST' })); });

    mocks.apiFetch.mockRejectedValueOnce(new Error('investigation blocked'));
    fireEvent.click(screen.getByRole('button', { name: /run anomaly check/i }));
    await waitFor(() => { expect(mocks.showApiError).toHaveBeenCalledWith(expect.any(Error)); });
    render(<InvestigationsPanel investigations={[]} embedded />);
    expect(screen.getByText('No investigations yet')).toBeInTheDocument();
    const emptyState = screen.getByRole('region', { name: 'No investigations yet' });
    expect(emptyState).toHaveAttribute('data-density', 'compact');
    fireEvent.click(screen.getByRole('button', { name: 'Run anomaly check' }));
    await waitFor(() => { expect(mocks.apiFetch).toHaveBeenCalledWith('/investigations/trigger', expect.objectContaining({ method: 'POST' })); });
  });

  it('reuses the same idempotency key after a timed-out trigger', async () => {
    vi.useFakeTimers();
    mocks.apiFetch.mockImplementationOnce(() => new Promise(() => {})).mockResolvedValueOnce({});
    render(<InvestigationsPanel investigations={[]} embedded />);
    fireEvent.click(screen.getByRole('button', { name: 'Run anomaly check' }));

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    expect(mocks.showApiError).toHaveBeenCalledOnce();
    const retry = screen.getByRole('button', { name: 'Retry same request' });
    expect(retry).toBeEnabled();
    await act(async () => { fireEvent.click(retry); await Promise.resolve(); await Promise.resolve(); });
    expect(mocks.apiFetch).toHaveBeenCalledTimes(2);
    const firstHeaders = mocks.apiFetch.mock.calls[0]?.[1]?.headers as Record<string, string>;
    const retryHeaders = mocks.apiFetch.mock.calls[1]?.[1]?.headers as Record<string, string>;
    expect(firstHeaders['Idempotency-Key']).toBeTruthy();
    expect(retryHeaders['Idempotency-Key']).toBe(firstHeaders['Idempotency-Key']);
  });

  it.each([Number.NaN, -1, 101])('does not render invalid investigation progress (%s)', progress => {
    const investigation = create(InvestigationSchema, {
      id: 'invalid-progress', status: InvestigationStatus.IN_PROGRESS, progress,
    });
    render(<InvestigationsPanel investigations={[investigation]} />);
    expect(screen.queryByRole('progressbar')).not.toBeInTheDocument();
    expect(screen.queryByText(/Progress:/)).not.toBeInTheDocument();
  });

  it('distinguishes a filtered empty list and clears its search', () => {
    const onClearFilter = vi.fn();
    render(<InvestigationsPanel investigations={[]} embedded isFiltered onClearFilter={onClearFilter} />);
    expect(screen.getByRole('region', { name: 'No investigations match this search' })).toBeInTheDocument();
    expect(screen.queryByText('No investigations yet')).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Clear search' }));
    expect(onClearFilter).toHaveBeenCalledOnce();
  });
});
