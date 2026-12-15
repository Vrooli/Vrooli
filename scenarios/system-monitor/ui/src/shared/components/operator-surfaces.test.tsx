import { act, fireEvent, render, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ToastManagerProvider, useToastActions } from '@vrooli/react-component-library/ToastManager/1';
import { Toast } from '@vrooli/react-component-library/Toast/1';
import { useApiErrorNotification } from '../notifications/useApiErrorNotification';
import { StatusIndicator } from './StatusIndicator';
import { ConnectionStatusBanner } from './ConnectionStatusBanner';

function ToastHarness() {
  const actions = useToastActions();
  const showApiError = useApiErrorNotification();
  return <>
    <button type="button" onClick={() => { actions.push({ tone: 'info', title: 'Info message', dedupeKey: 'info-message', durationMs: 0 }); }}>info</button>
    <button type="button" onClick={() => { actions.push({ tone: 'success', title: 'Success message' }); }}>success</button>
    <button type="button" onClick={() => { showApiError({ error: 'Needs auth', detail: { recovery: 'authenticate', retryable: false, code: 'unauthorized', message: 'Needs auth' } }); }}>auth</button>
    <button type="button" onClick={() => { showApiError(new Error('ordinary')); }}>ordinary</button>
    <Toast />
  </>;
}

describe('operator feedback surfaces', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
  });

  it('adds, deduplicates, retries, and dismisses toasts', async () => {
    const retry = vi.fn();
    function RetryHarness() {
      const showApiError = useApiErrorNotification();
      return <button type="button" onClick={() => { showApiError({ error: 'Retry me', detail: { recovery: 'wait', retryable: true, code: 'unavailable', message: 'Retry me' } }, retry); }}>retry</button>;
    }
    render(<ToastManagerProvider><RetryHarness /><ToastHarness /></ToastManagerProvider>);
    fireEvent.click(screen.getByRole('button', { name: 'info' }));
    fireEvent.click(screen.getByRole('button', { name: 'info' }));
    expect(screen.getAllByTestId('feedback.toast')).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: 'auth' }));
    expect(screen.getAllByText('Needs auth. Please sign in and try again').length).toBeGreaterThan(0);
    fireEvent.click(screen.getByRole('button', { name: 'ordinary' }));
    expect(screen.getAllByText('ordinary').length).toBeGreaterThanOrEqual(2);
    fireEvent.click(screen.getByRole('button', { name: 'retry' }));
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(retry).toHaveBeenCalledOnce();
    const dismissButtons = screen.getAllByRole('button', { name: 'Dismiss notification' });
    const lastDismiss = dismissButtons[dismissButtons.length - 1];
    if (!lastDismiss) throw new Error('toast dismiss button was not rendered');
    fireEvent.click(lastDismiss);
    await waitFor(() => { expect([...document.querySelectorAll('[data-rcl-toast-title]')].some((node) => node.textContent?.includes('Retry me'))).toBe(false); });
  });

  it('shows status details, refreshes, toggles, and handles unavailable health', async () => {
    const toggle = vi.fn().mockResolvedValue(undefined);
    const refresh = vi.fn().mockResolvedValue(undefined);
    const statusView = render(<StatusIndicator
      healthStatus={{ status: 'healthy', service: 'system-monitor', processor_active: true, maintenance_state: 'active', timestamp: 1770000000 }}
      healthError={null} onToggleMonitoring={toggle} onRefreshHealth={refresh} isLoading={false}
    />);
    // Queried by accessible name rather than by title: the button now states
    // the health it is reporting, which is the text alternative for a dot that
    // otherwise carries state in colour alone.
    const statusButton = screen.getByRole('button', { name: /System status: .*View status details/i });
    fireEvent.click(statusButton);
    expect(screen.getByRole('dialog', { name: 'System status details' })).toBeInTheDocument();
    expect(screen.getByText('system-monitor')).toBeInTheDocument();
    expect(screen.getByText('Processor').parentElement).toHaveTextContent('Active');
    fireEvent.click(screen.getByRole('button', { name: 'Refresh status' }));
    await waitFor(() => { expect(refresh).toHaveBeenCalledOnce(); });
    fireEvent.click(screen.getByTitle('Pause monitoring'));
    await waitFor(() => { expect(toggle).toHaveBeenCalledOnce(); });
    fireEvent.pointerDown(document.body);
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    fireEvent.click(statusButton);
    await screen.findByRole('dialog', { name: 'System status details' });
    fireEvent.keyDown(window, { key: 'Escape' });
    await waitFor(() => { expect(screen.queryByRole('dialog')).not.toBeInTheDocument(); });
    expect(statusButton).toHaveFocus();

    statusView.unmount();
    render(<StatusIndicator healthStatus={null} healthError="health unavailable" onToggleMonitoring={toggle} onRefreshHealth={refresh} isLoading={false} />);
    fireEvent.click(screen.getByRole('button', { name: /System status: error/ }));
    expect(screen.getByText('Refresh failed')).toBeInTheDocument();
  });

  it('never labels a failed refresh as healthy and retains the last observation for context', () => {
    render(<StatusIndicator
      healthStatus={{ status: 'healthy', service: 'system-monitor', processor_active: true }}
      healthError="connection refused" onToggleMonitoring={vi.fn()} onRefreshHealth={vi.fn()} isLoading={false}
    />);
    fireEvent.click(screen.getByRole('button', { name: /System status: error/ }));
    const popover = screen.getByRole('dialog', { name: 'System status details' });
    expect(popover).toHaveTextContent('OverallRefresh failed');
    expect(popover).toHaveTextContent('system-monitor');
    expect(popover).toHaveTextContent('connection refused');
    expect(popover).not.toHaveTextContent('OverallHealthy');
  });

  it('names the health it reports in every state, not just when healthy', () => {
    // The dot carries health in colour alone and is aria-hidden, so this
    // accessible name is the ONLY text alternative for the state. Each branch
    // must produce a distinct one.
    const noop = vi.fn().mockResolvedValue(undefined);

    const loading = render(<StatusIndicator
      healthStatus={null} healthError={null}
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading
    />);
    expect(screen.getByRole('button', { name: /System status: loading/i })).toBeInTheDocument();
    expect(loading.container.querySelector('.status-dot-button')).not.toHaveClass('loading');
    loading.unmount();

    const offline = render(<StatusIndicator
      healthStatus={{ status: 'unhealthy' }} healthError={null}
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
    />);
    expect(screen.getByRole('button', { name: /System status: unhealthy/i })).toBeInTheDocument();
    offline.unmount();

    const errored = render(<StatusIndicator
      healthStatus={null} healthError="health unavailable"
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
    />);
    expect(screen.getByRole('button', { name: /System status: error/i })).toBeInTheDocument();
    errored.unmount();
  });

  it('uses neutral for unknown health and explicit tones for known states', () => {
    const noop = vi.fn().mockResolvedValue(undefined);
    const cases = [
      { status: 'healthy', className: 'status-dot--healthy' },
      { status: 'degraded', className: 'status-dot--degraded' },
      { status: 'unhealthy', className: 'status-dot--unhealthy' },
      { status: 'future-status', className: 'status-dot--unknown' },
    ];
    for (const { status, className } of cases) {
      const view = render(<StatusIndicator
        healthStatus={{ status }} healthError={null}
        onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
      />);
      expect(view.container.querySelector('.status-dot')).toHaveClass(className);
      view.unmount();
    }
  });

  it('states the monitoring toggle as a pressed state and an action, not a bare word', () => {
    // The visible label is the STATE while the control does the OPPOSITE, so
    // the accessible name has to carry both or the button is unusable
    // non-visually.
    const noop = vi.fn().mockResolvedValue(undefined);

    const active = render(<StatusIndicator
      healthStatus={{ status: 'healthy', processor_active: true }} healthError={null}
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
    />);
    const pressed = screen.getByRole('button', { name: /Monitoring active\. Pause monitoring/i });
    expect(pressed).toHaveAttribute('aria-pressed', 'true');
    active.unmount();

    render(<StatusIndicator
      healthStatus={{ status: 'healthy', processor_active: false, maintenance_state: 'inactive' }} healthError={null}
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
    />);
    const unpressed = screen.getByRole('button', { name: /Monitoring inactive\. Activate monitoring/i });
    expect(unpressed).toHaveAttribute('aria-pressed', 'false');
  });

  it('does not infer an inactive processor when its state is missing', () => {
    const noop = vi.fn().mockResolvedValue(undefined);
    render(<StatusIndicator
      healthStatus={{ status: 'healthy' }} healthError={null}
      onToggleMonitoring={noop} onRefreshHealth={noop} isLoading={false}
    />);

    const toggle = screen.getByRole('button', { name: 'Monitoring state unavailable' });
    expect(toggle).toHaveTextContent('Unknown');
    expect(toggle).toBeDisabled();
    expect(toggle).not.toHaveAttribute('aria-pressed');
    fireEvent.click(screen.getByRole('button', { name: /System status: healthy/i }));
    expect(screen.getByText('Processor').parentElement).toHaveTextContent('Unknown');
  });

  it('renders stale connection age and calls manual refresh', () => {
    const refresh = vi.fn();
    render(<ConnectionStatusBanner isStale lastSuccessfulFetch={new Date(Date.now() - 65000)} onRefresh={refresh} />);
    expect(screen.getByText('Updates delayed', { exact: true })).toBeInTheDocument();
    expect(screen.getByText(/1m ago/)).toBeInTheDocument();
    expect(screen.queryByText(/retrying every/)).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(/Updates delayed.*Showing the last known reading/);
    expect(document.querySelector('[data-rcl-alert]')).toHaveAttribute('aria-live', 'polite');
    fireEvent.click(screen.getByRole('button', { name: 'Refresh now' }));
    expect(refresh).toHaveBeenCalledOnce();
    const { container } = render(<ConnectionStatusBanner isStale={false} lastSuccessfulFetch={null} onRefresh={refresh} />);
    expect(container).toBeEmptyDOMElement();
  });

  it('keeps automatic age refreshes out of the live announcement', () => {
    vi.useFakeTimers();
    const now = Date.now();
    vi.setSystemTime(now);
    render(<ConnectionStatusBanner isStale lastSuccessfulFetch={new Date(now - 65_000)} onRefresh={vi.fn()} />);

    const status = screen.getByRole('status');
    expect(status).toHaveTextContent(/Updates delayed.*Showing the last known reading/);
    expect(status.querySelector('time')).toHaveAttribute('aria-hidden', 'true');
    act(() => { vi.advanceTimersByTime(60_000); });

    expect(screen.getByText(/2m ago/)).toBeInTheDocument();
    expect(status).toHaveTextContent(/Updates delayed.*Showing the last known reading/);
    expect(status).not.toHaveTextContent(/minute|second/);
  });

  it('does not claim a previous reading before the first successful sample', () => {
    render(<ConnectionStatusBanner isStale lastSuccessfulFetch={null} onRefresh={vi.fn()} />);
    expect(screen.getByRole('status')).toHaveTextContent('No reading has arrived yet.');
    expect(screen.getByText('No readings yet')).toBeInTheDocument();
  });

  it('does not claim automatic retries while monitoring is paused', () => {
    render(<ConnectionStatusBanner paused isStale lastSuccessfulFetch={new Date(Date.now() - 65_000)} onRefresh={vi.fn()} />);
    expect(screen.getByText('Monitoring paused', { exact: true })).toBeInTheDocument();
    expect(screen.getByText(/1m ago/)).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent(/Monitoring paused.*Showing the last known reading/);
  });
});
