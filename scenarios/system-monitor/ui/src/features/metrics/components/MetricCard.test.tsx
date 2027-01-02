import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { act, cleanup, fireEvent, screen } from '@testing-library/react';
import { vi } from 'vitest';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { expectNoA11yViolations } from '@vrooli/api-base/testing';
import { MetricValueSchema, type MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { ProcessInfoSchema } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb';
import { MetricCard, type MetricCardProps } from './MetricCard';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';

const card = (overrides: Partial<MetricCardProps> = {}) => (
  <MetricCard type="cpu" {...overrides} />
);
const renderCard = (overrides: Partial<MetricCardProps> = {}) =>
  // provider-free-exception: MetricCard is a pure presentational component;
  // the shared provider package currently ships a conflicting React major.
  render(card(overrides));

const measuredMetric = (value: number, overrides: Omit<Partial<MetricValue>, '$typeName' | '$unknown'> = {}) => create(MetricValueSchema, {
  state: { case: 'measured', value },
  units: 'percent',
  provenance: 'fixture/native-source',
  observedAt: timestampFromDate(new Date()),
  freshnessSeconds: 0,
  freshnessBudgetSeconds: 30,
  ...overrides,
});
describe('MetricCard metric states', () => {
  it.each([
    ['cpu', 'Top CPU processes', '23.4%'],
    ['memory', 'Top memory processes', '42.3 MB'],
  ] as const)('keeps %s attribution in a compact opt-in detail', (type, label, value) => {
    const process = create(ProcessInfoSchema, {
      pid: 17, name: 'worker', cpuPercent: 23.4, memoryMb: 42.3,
    });
    renderCard({
      type,
      quickProcesses: { items: [process], observedAt: timestampFromDate(new Date(Date.now() - 2_000)) },
    });

    fireEvent.click(screen.getByText(label));
    expect(screen.getByText('worker')).toBeInTheDocument();
    expect(screen.getByText(value)).toBeInTheDocument();
    expect(screen.getByText(/Updated .* ago/)).toBeInTheDocument();
  });

  it('hides process figures when their observation time is stale', () => {
    const process = create(ProcessInfoSchema, {
      pid: 17, name: 'worker', cpuPercent: 23.4, memoryMb: 42.3,
    });
    renderCard({
      type: 'cpu',
      quickProcesses: { items: [process], observedAt: timestampFromDate(new Date(Date.now() - 180_000)) },
    });

    fireEvent.click(screen.getByText('Top CPU processes'));
    expect(screen.queryByText('worker')).not.toBeInTheDocument();
    expect(screen.queryByText('23.4%')).not.toBeInTheDocument();
    expect(screen.getByText(/Process sample is .* old; values are hidden/)).toBeInTheDocument();
  });

  it('fails closed when a measured reading exceeds its signal freshness budget', () => {
    renderCard({ type: 'disk', metric: measuredMetric(12, {
      units: 'MB/s', observedAt: timestampFromDate(new Date(Date.now() - 60_000)), freshnessBudgetSeconds: 30,
    }) });
    expect(screen.getByText('—')).toBeInTheDocument();
    expect(screen.getByText('Measurement is stale')).toBeInTheDocument();
  });
  it('explains a settled response with no current observation accessibly', async () => {
    const { container } = renderCard();

    expect(screen.getByText('—')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: No current reading available');
    expect(screen.getByText('No current reading available')).toBeInTheDocument();
    await expectNoA11yViolations(container);
  });

  it('keeps the full unavailable reason visible without relying on a hover tooltip', () => {
    const reason = 'The host collector could not read the required device counters';
    renderCard({ currentUnavailableReason: reason });

    const explanation = screen.getByText(reason);
    expect(explanation).toHaveClass('metric-card__reason');
    expect(explanation).not.toHaveClass('truncate');
  });

  it.each([
    ['cpu', 'percent', 'CPU usage'],
    ['memory', 'percent', 'Memory'],
    ['gpu', 'percent', 'GPU'],
    ['disk', 'MB/s', 'Disk I/O'],
    ['network', 'count', 'Connections'],
  ] as const)('withdraws a numeric %s payload when its collector has failed', (type, units, label) => {
    renderCard({
      type,
      metric: measuredMetric(12, { units }),
      currentUnavailableReason: 'Collector disconnected',
    });

    expect(screen.getByRole('status')).toHaveAttribute('aria-label', `${label}: Collector disconnected`);
    expect(screen.getByText('Collector disconnected')).toBeInTheDocument();
    expect(screen.queryByText('12.0')).not.toBeInTheDocument();
    expect(screen.queryByText('12')).not.toBeInTheDocument();
  });

  it('shows a delayed visual placeholder without shifting the first-read layout', () => {
    vi.useFakeTimers();
    try {
      const { container, rerender } = renderCard({ currentReadingsLoading: true });
      const loading = screen.getByRole('group', { name: 'CPU usage: loading' });
      const placeholders = [...container.querySelectorAll<HTMLElement>('[data-rcl-skeleton]')];
      expect(loading).toHaveAttribute('aria-busy', 'true');
      expect(placeholders).toHaveLength(2);
      expect(placeholders.every(item => item.classList.contains('metric-card__loading-placeholder--quiet'))).toBe(true);

      act(() => { vi.advanceTimersByTime(LOADING_INDICATOR_DELAY_MS); });
      expect(placeholders.every(item => !item.classList.contains('metric-card__loading-placeholder--quiet'))).toBe(true);

      rerender(card({ metric: measuredMetric(24), currentReadingsLoading: false }));
      expect(container.querySelectorAll('[data-rcl-skeleton]')).toHaveLength(0);
      expect(screen.getByText('24.0')).toBeInTheDocument();

      rerender(card({ currentReadingsLoading: true }));
      rerender(card({ metric: measuredMetric(25), currentReadingsLoading: false }));
      act(() => { vi.advanceTimersByTime(LOADING_INDICATOR_DELAY_MS); });
      expect(container.querySelectorAll('[data-rcl-skeleton]')).toHaveLength(0);
      expect(screen.getByText('25.0')).toBeInTheDocument();
    } finally {
      vi.useRealTimers();
    }
  });

  it('renders an explicit unsupported reason without a zero fallback', () => {
    renderCard({
      metric: create(MetricValueSchema, {
        state: { case: 'unsupportedReason', value: 'GPU is not available on this host' },
      }),
    });

    expect(screen.getByText('—')).toBeInTheDocument();
    expect(screen.getByText('GPU is not available on this host')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: GPU is not available on this host');
  });

  it.each([
    ['stale', { case: 'staleReason' as const, value: 'last sample is too old' }],
    ['unsupported', { case: 'unsupportedReason' as const, value: 'backend unavailable' }],
  ])('shows the unavailable state for %s evidence', (_label, state) => {
    const { container } = renderCard({ metric: create(MetricValueSchema, { state }) });

    expect(container.querySelector('.metric-card__figure-value')).toHaveTextContent('—');
    expect(container.querySelector('.metric-card__figure-unit')).toBeNull();
    expect(screen.getByText(state.value)).toBeInTheDocument();
  });

  it.each([
    ['missing source', { observedAt: timestampFromDate(new Date()) }],
    ['missing time', { provenance: 'fixture/native-source' }],
    ['future time', { provenance: 'fixture/native-source', observedAt: timestampFromDate(new Date(Date.now() + 60_000)) }],
  ])('fails closed for measured telemetry with %s', (_case, evidence) => {
    renderCard({ metric: create(MetricValueSchema, { state: { case: 'measured', value: 0 }, units: 'fixture-unit', freshnessSeconds: 0, freshnessBudgetSeconds: 30, ...evidence }) });

    expect(screen.getByText('—')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', expect.stringMatching(/source|time/i));
    expect(screen.queryByText('0.0')).not.toBeInTheDocument();
  });

  it('rejects missing units and malformed freshness on measured telemetry', () => {
    const valid = measuredMetric(0);
    const { rerender } = renderCard({ metric: create(MetricValueSchema, { ...valid, units: '' }) });
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: Measurement unit is unavailable');

    rerender(card({ metric: create(MetricValueSchema, { ...valid, freshnessSeconds: -1 }) }));
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: Measurement freshness is invalid');

    rerender(card({ metric: create(MetricValueSchema, { ...valid, freshnessBudgetSeconds: 0 }) }));
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: Measurement freshness limit is unavailable');
  });

  it.each([
    ['percentage above range', 'cpu' as const, measuredMetric(101), 'CPU usage cannot exceed 100%'],
    ['negative percentage', 'memory' as const, measuredMetric(-1), 'Memory usage cannot be negative'],
    ['wrong signal unit', 'gpu' as const, measuredMetric(40, { units: 'bytes' }), 'Measurement unit does not match expected percent'],
    ['fractional connection count', 'network' as const, measuredMetric(2.5, { units: 'count' }), 'Measured connection count is not a whole number'],
  ])('fails closed for %s', (_name, type, metric, reason) => {
    const { container } = renderCard({ type, metric });
    expect(container.querySelector('.metric-card__figure-value')).toHaveTextContent('—');
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', expect.stringContaining(reason));
  });

  it('keeps routine evidence compact and exposes provenance on demand', async () => {
    const { container } = renderCard({ metric: measuredMetric(1) });

    expect(screen.queryByText('fixture/native-source')).not.toBeInTheDocument();
    const source = screen.getByRole('button', { name: 'Measurement source: fixture/native-source' });
    fireEvent.focus(source);
    expect(await screen.findByRole('tooltip')).toHaveTextContent('Source · fixture/native-source');
    expect(document.querySelector('.metric-card__evidence--compact'))
      .toHaveTextContent(/(?:<1s|\d+[smhd](?:\s+\d+[smhd])?) ago/);
    expect(document.querySelector('.metric-card__evidence--compact > .rcl-visually-hidden'))
      .toHaveTextContent(/(?:less than 1 second|\d+[smhd](?:\s+\d+[smhd])?) ago/);
    expect(document.querySelector('.metric-card__evidence--compact'))
      .toHaveAttribute('aria-label', expect.stringMatching(/updated less than 1 second ago; observed .*; source fixture\/native-source/));
    expect(document.querySelector('.metric-card__evidence-time')).toHaveClass('rcl-visually-hidden');
    expect(document.querySelector('.metric-card__evidence-time')).toHaveAttribute('aria-hidden', 'true');
    expect(document.querySelector('.metric-card__evidence--compact'))
      .toHaveAttribute('title', expect.stringContaining('Observation time:'));
    await expectNoA11yViolations(container);
  });

  it('keeps exact evidence visible when the current value is unavailable', () => {
    const stale = create(MetricValueSchema, {
      state: { case: 'staleReason', value: 'last sample is too old' },
      provenance: 'fixture/native-source',
      observedAt: timestampFromDate(new Date(Date.now() - 60_000)),
    });
    renderCard({ metric: stale });
    expect(screen.getByText('fixture/native-source')).toBeInTheDocument();
    expect(document.querySelector('.metric-card__evidence-time')).toBeInTheDocument();
  });

  it('renders failed evidence as an alert state with its reason', () => {
    renderCard({
      metric: create(MetricValueSchema, {
        state: { case: 'failedError', value: 'permission denied' },
      }),
    });

    expect(screen.getByText('permission denied')).toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveAttribute('aria-label', 'CPU usage: permission denied');
  });

  it('renders one typed reading and isolates its actions', () => {
    const onOpenDetails = vi.fn();
    const onPrepareDetails = vi.fn();
    render(
      <MetricCard
        type="disk"
        metric={measuredMetric(91.25, { units: 'MB/s' })}
        onOpenDetails={onOpenDetails}
        onPrepareDetails={onPrepareDetails}
      />,
    );

    expect(screen.getByText('91.3')).toBeInTheDocument();
    expect(screen.getByRole('button', { name: 'Open Disk I/O details' })).toBeInTheDocument();
    expect(screen.getAllByRole('button').map(button => button.getAttribute('aria-label'))).toEqual([
      'Measurement source: fixture/native-source',
      'Open Disk I/O details',
    ]);
    expect(screen.queryByText('Details')).not.toBeInTheDocument();
    const inspect = screen.getByRole('button', { name: 'Open Disk I/O details' });
    fireEvent.pointerEnter(inspect);
    fireEvent.focus(inspect);
    expect(onPrepareDetails).toHaveBeenNthCalledWith(1, 'disk');
    expect(onPrepareDetails).toHaveBeenNthCalledWith(2, 'disk');
    fireEvent.click(inspect);
    expect(onOpenDetails).toHaveBeenCalledOnce();
  });

  it('presents zero and high measured quantities as readings rather than health verdicts', () => {
    for (const value of [0, 12, 70, 90]) {
      renderCard({ metric: measuredMetric(value) });
      expect(screen.getByText(value.toFixed(1))).toBeInTheDocument();
      cleanup();
    }
  });

  it('omits the unit when there is no reading to qualify', () => {
    const { container } = renderCard();
    expect(container.querySelector('.metric-card__figure-unit')).toBeNull();
  });

  it('formats percentages, connection counts, and disk rates in their display units', () => {
    // The signal contract owns each display unit and count precision.
    const families = [
      ['cpu', 'percent', '10.0', '%'],
      ['memory', 'percent', '10.0', '%'],
      ['network', 'count', '499', 'conn'],
      ['disk', 'MB/s', '10.0', 'MB/s'],
      ['gpu', 'percent', '10.0', '%'],
    ] as const;

    for (const [type, metricUnit, figure, displayUnit] of families) {
      const { container } = renderCard({ type, metric: measuredMetric(type === 'network' ? 499 : 10, { units: metricUnit }) });
      expect(screen.getByText(figure)).toBeInTheDocument();
      expect(container.querySelector('.metric-card__figure-unit')).toHaveTextContent(displayUnit);
      cleanup();
    }
  });


});
