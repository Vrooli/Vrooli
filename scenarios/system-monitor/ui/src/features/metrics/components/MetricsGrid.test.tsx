import { fireEvent, screen } from '@testing-library/react';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it, vi } from 'vitest';
import type { MetricsResponse } from '../../../types';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { MetricsGrid } from './MetricsGrid';

vi.mock('./MetricCard', () => ({
  MetricCard: ({ type, metric, currentUnavailableReason, currentReadingsLoading, onOpenDetails }: {
    type: string; metric?: { state?: { case?: string; value?: number } } | null;
    currentUnavailableReason?: string; currentReadingsLoading?: boolean; onOpenDetails?: () => void;
  }) => <article data-signal={type} data-loading={Boolean(currentReadingsLoading)}>
    {type === 'disk' && <output>{metric?.state?.case === 'measured' ? metric.state.value : currentUnavailableReason ?? '—'}</output>}
    {onOpenDetails && <button onClick={onOpenDetails}>Open {type}</button>}
  </article>,
}));

const measured = (value: number, units = 'fixture-unit') => ({
  state: { case: 'measured', value }, units, provenance: 'fixture/native',
  observedAt: timestampFromDate(new Date()), freshnessSeconds: 0, freshnessBudgetSeconds: 30,
});

describe('overview signal ledger', () => {
  it('shows the five current signals and only the diagnosis shortcuts', () => {
    const open = vi.fn();
    render(<MetricsGrid metrics={{ cpu: measured(12), memory: measured(24), gpu: measured(30), connections: measured(5) } as unknown as MetricsResponse}
      diagnosticSearch="?machine=build-host" onOpenDetail={open} />);
    expect(screen.getByRole('heading', { name: 'Current signals' })).toBeInTheDocument();
    expect(Array.from(document.querySelectorAll('[data-signal]'), node => node.getAttribute('data-signal')))
      .toEqual(['cpu', 'memory', 'disk', 'network', 'gpu']);
    expect(screen.getByRole('link', { name: 'Top processes' })).toHaveAttribute('href', '/metrics/cpu?machine=build-host#process-monitor');
    expect(screen.getByRole('link', { name: 'Memory consumers' })).toHaveAttribute('href', '/metrics/memory?machine=build-host#memory-consumers');
    expect(screen.queryByText(/history|trend/i)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Open disk' }));
    expect(open).toHaveBeenCalledWith('disk');
  });

  it('keeps the ledger mounted during refresh without inventing readings', () => {
    render(<MetricsGrid metrics={null} currentReadingsLoading onOpenDetail={vi.fn()} />);
    expect(screen.getByRole('group', { name: 'Signal readings' })).toHaveAttribute('aria-busy', 'true');
    expect(document.querySelectorAll('[data-signal]')).toHaveLength(5);
    expect(Array.from(document.querySelectorAll('[data-loading]')).every(node => node.getAttribute('data-loading') === 'true')).toBe(true);
  });

  it('renders one shared RCL surface rather than nested cards', () => {
    const { container } = render(<MetricsGrid metrics={null} onOpenDetail={vi.fn()} />);
    const surface = container.querySelector('.metrics-grid__surface');
    expect(surface).toHaveAttribute('data-rcl-card');
    expect(surface?.querySelectorAll('[data-rcl-card]')).toHaveLength(0);
    expect(screen.getByRole('group', { name: 'Signal readings' }).children).toHaveLength(5);
  });
});
