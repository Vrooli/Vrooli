import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { fromJson } from '@bufbuild/protobuf';
import { GraphSchema } from '@vrooli/proto-types/system-monitor/v1/devicegraph/devicegraph_pb';
import { vi } from 'vitest';
import { DeviceGraphPanel } from './DeviceGraphPanel';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';

describe('DeviceGraphPanel', () => {
  it('reserves space and announces a delayed first load instead of rendering blank', async () => {
    const { container } = render(<DeviceGraphPanel graph={null} loading />);
    expect(container.querySelector('.device-graph-panel')).toHaveAttribute('data-initial-loading', '');

    const pending = await screen.findByRole('status', { name: 'Loading device graph' });
    expect(pending).toHaveAttribute('aria-busy', 'true');
    expect(pending.querySelectorAll('[data-rcl-skeleton]')).toHaveLength(3);
    await waitFor(() => expect(container.querySelector('.device-graph-panel__loading')).toBeInTheDocument());
  });

  it('releases reserved first-load space when the graph arrives', () => {
    const { container, rerender } = render(<DeviceGraphPanel graph={null} loading />);
    const panel = container.querySelector('.device-graph-panel');
    if (!panel) throw new Error('device graph panel was not rendered');
    expect(panel).toHaveAttribute('data-initial-loading', '');

    const graph = fromJson(GraphSchema, { platform: 'linux', available: true, devices: [], subsystems: [] });
    rerender(<DeviceGraphPanel graph={graph} loading={false} />);

    expect(panel).not.toHaveAttribute('data-initial-loading');
    expect(screen.queryByRole('status', { name: 'Loading device graph' })).not.toBeInTheDocument();
  });

  it('never shows a delayed skeleton in the same commit as a completed graph', async () => {
    vi.useFakeTimers();
    const { container, rerender } = render(<DeviceGraphPanel graph={null} loading />);
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(container.querySelector('.device-graph-panel__loading')).toBeInTheDocument();

    const graph = fromJson(GraphSchema, { platform: 'linux', available: true, devices: [], subsystems: [] });
    rerender(<DeviceGraphPanel graph={graph} loading={false} />);

    expect(container.querySelector('.device-graph-panel__loading')).not.toBeInTheDocument();
    vi.useRealTimers();
  });

  it('renders platform, measured hardware and graded gaps', () => {
    const graph = fromJson(GraphSchema, {
      collectedAt: '2026-08-26T22:00:00Z',
      platform: 'darwin',
      available: true,
      devices: [{
        id: 'block:disk0',
        class: 'storage',
        model: 'APPLE SSD',
        readings: { capacity_bytes: 251000193024 },
        rungs: [
          { rung: 'RUNG_IDENTITY', grade: 'RUNG_GRADE_MEASURED' },
          { rung: 'RUNG_TELEMETRY', grade: 'RUNG_GRADE_UNAVAILABLE', reason: 'SMART is not installed' },
        ],
      }],
      subsystems: [],
    });

    render(<DeviceGraphPanel graph={graph} />);

    expect(screen.getByRole('region', { name: 'Device graph' })).toBeInTheDocument();
    expect(screen.getByText(/darwin/)).toBeInTheDocument();
    expect(screen.getByText('APPLE SSD')).toBeInTheDocument();
    expect(screen.getByText('251000193024')).toBeInTheDocument();
    expect(screen.getByText('unavailable')).toBeInTheDocument();
    expect(screen.getByText('SMART is not installed')).toBeInTheDocument();
  });

  it('does not turn an unavailable graph into an empty hardware claim', () => {
    const graph = fromJson(GraphSchema, {
      platform: 'darwin',
      available: false,
      unavailableReason: 'device walk failed',
      devices: [],
      subsystems: [],
    });

    render(<DeviceGraphPanel graph={graph} />);

    expect(screen.getByRole('status')).toHaveTextContent('Device graph unavailable: device walk failed.');
    expect(screen.queryByText('No graded devices were observed.')).not.toBeInTheDocument();
  });

  it('keeps the last graph visible and explains a failed refresh once', () => {
    const graph = fromJson(GraphSchema, {
      platform: 'linux', available: true, devices: [], subsystems: [],
    });

    render(<DeviceGraphPanel graph={graph} error="collector timed out" />);

    expect(screen.getByRole('status')).toHaveTextContent('Refresh failed: collector timed out Showing the last received graph.');
    expect(screen.getByText('No graded devices were observed.')).toBeInTheDocument();
  });

  it('locks source-specific retry immediately and delays visible pending state', async () => {
    const onRetry = vi.fn();
    const { rerender } = render(<DeviceGraphPanel graph={null} error="collector timed out" onRetry={onRetry} />);

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(onRetry).toHaveBeenCalledOnce();

    vi.useFakeTimers();
    rerender(<DeviceGraphPanel graph={null} error="collector timed out" loading onRetry={onRetry} />);
    expect(screen.getByRole('button', { name: 'Retry' })).toBeDisabled();
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(screen.getByRole('button', { name: 'Retrying…' })).toBeDisabled();
    vi.useRealTimers();
  });
});
