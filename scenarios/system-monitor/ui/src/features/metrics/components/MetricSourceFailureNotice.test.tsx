import { act, fireEvent, screen } from '@testing-library/react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { describe, expect, it, vi } from 'vitest';
import { MetricSourceFailureNotice } from './MetricSourceFailureNotice';

describe('MetricSourceFailureNotice', () => {
  it('keeps stale readings visible and puts per-source diagnostics behind one disclosure', () => {
    render(<MetricSourceFailureNotice
      failures={[{ source: 'Current readings', message: 'relay timed out', hasPreviousData: true }]}
      onRetry={vi.fn()}
    />);

    expect(screen.getByRole('status')).toHaveTextContent('Showing last successful readings');
    expect(screen.getByText('Could not refresh current readings.')).toBeInTheDocument();
    expect(screen.queryByText('relay timed out')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('Failure details'));
    expect(screen.getByText(/relay timed out/)).toBeInTheDocument();
    expect(screen.getByText(/Last successful values remain visible/)).toBeInTheDocument();
  });

  it('raises unavailable readings as an alert and keeps retry direct', () => {
    const onRetry = vi.fn();
    render(<MetricSourceFailureNotice
      failures={[{ source: 'Remote readings', message: 'collector offline', hasPreviousData: false }]}
      onRetry={onRetry}
    />);

    expect(screen.getByRole('alert')).toHaveTextContent('Some readings unavailable');
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(onRetry).toHaveBeenCalledOnce();
  });

  it('locks retry immediately and delays its visible pending state', async () => {
    let finish!: () => void;
    const onRetry = vi.fn(() => new Promise<void>(resolve => { finish = resolve; }));
    render(<MetricSourceFailureNotice
      failures={[{ source: 'Current readings', message: 'relay timed out', hasPreviousData: true }]}
      onRetry={onRetry}
    />);

    vi.useFakeTimers();
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(screen.getByRole('button', { name: 'Retry' })).toBeDisabled();
    expect(onRetry).toHaveBeenCalledOnce();
    await act(async () => { await vi.advanceTimersByTimeAsync(300); });
    expect(screen.getByRole('button', { name: 'Refreshing…' })).toBeDisabled();

    await act(async () => { finish(); await Promise.resolve(); });
    expect(screen.getByRole('button', { name: 'Retry' })).toBeEnabled();
    vi.useRealTimers();
  });
});
