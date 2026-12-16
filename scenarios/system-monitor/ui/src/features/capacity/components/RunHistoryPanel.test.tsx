import { fireEvent, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { deferredJob, finishedJob, queueResponse } from '../../../test-utils/factories/capacity';
import { RunHistoryPanel } from './RunHistoryPanel';

describe('RunHistoryPanel', () => {
  it('compares planned and actual durations and keeps unplanned runs separate', () => {
    const onShowWindow = vi.fn();
    render(<RunHistoryPanel
      onShowWindow={onShowWindow}
      queue={queueResponse({
        finished: [
          finishedJob({ id: 'eval', owner: 'model-forge', series: 'Model evaluation', state: 'completed', ran: true, estimatedSeconds: 3600, actualSeconds: 4440, completedAt: '2026-12-15T11:00:00Z' }),
          finishedJob({ id: 'physics', owner: 'research', series: 'Physics run', state: 'completed', ran: true, estimatedSeconds: 5400, actualSeconds: 4140 }),
          finishedJob({ id: 'tests', owner: 'test-genie', series: 'Integration tests', state: 'completed', ran: true, estimatedSeconds: 0, actualSeconds: 90 }),
        ],
        waiting: [deferredJob({ owner: 'model-forge', series: 'Batch', hold: 'busyAhead', demand: { ramBytes: 8n * 1024n ** 3n, cpuMilli: 2000n } })],
      })}
    />);

    expect(screen.getByRole('heading', { name: 'Estimate accuracy' })).toBeInTheDocument();
    expect(screen.getByText(/individual misses total/)).toHaveTextContent('35m');
    expect(screen.getByText('+14m over')).toBeInTheDocument();
    expect(screen.getByText('−21m under')).toBeInTheDocument();
    expect(screen.getByText('Unplanned', { selector: 'small' })).toBeInTheDocument();
    expect(screen.getByRole('img', { name: /Model evaluation: planned 1h, took 1h 14m/ })).toBeInTheDocument();
    expect(screen.getByText('Deferred work')).toBeInTheDocument();
    expect(screen.getByText(/Waiting for a quiet stretch/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Show window/ }));
    expect(onShowWindow).toHaveBeenCalledOnce();
  });

  it('states queue failure and lets the reader retry', () => {
    const onRetry = vi.fn();
    const { rerender } = render(<RunHistoryPanel error="queue database locked" onRetry={onRetry} />);
    expect(screen.getByText('Queue unavailable')).toBeInTheDocument();
    expect(screen.getByText(/queue database locked/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry queue read' }));
    expect(onRetry).toHaveBeenCalledOnce();

    rerender(<RunHistoryPanel queue={queueResponse({ finished: [] })} />);
    expect(screen.getByText(/No finished jobs are recorded yet/)).toBeInTheDocument();
    expect(screen.getByText(/Nothing is waiting/)).toBeInTheDocument();
  });
});
