import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import assert from 'node:assert/strict';
import { startTransition, Suspense, use, useState, type ReactNode } from 'react';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DetailSection, MetricDetailLayout, MetricLineChart, type MetricDetailLayoutProps } from './MetricDetailViews';
import * as metricLinePlotModel from '../metricLinePlotModel';

const media = vi.hoisted(() => ({ phone: false }));
vi.mock('@vrooli/react-component-library/useMediaQuery/1', () => ({ useMediaQuery: () => media.phone, useBreakpoint: () => true }));

const line = [{ dataKey: 'value', name: 'CPU', color: 'var(--color-primary)' }];
const at = (second: number) => `2026-01-01T00:00:${String(second).padStart(2, '0')}Z`;
const detailLayout = (children: ReactNode, props: Partial<Omit<MetricDetailLayoutProps, 'children'>> = {}) => (
  <MetricDetailLayout layoutId="cpu" title="CPU" icon={<span>icon</span>} headline="42%" onBack={vi.fn()} chartSeries={[]} historyStatus="ready" {...props}>
    {children}
  </MetricDetailLayout>
);

describe('MetricDetailViews', () => {
  beforeEach(() => { localStorage.clear(); media.phone = false; });
  afterEach(() => { vi.useRealTimers(); });

  it('renders the shared detail heading and back action', () => {
    const onBack = vi.fn();
    render(detailLayout(<DetailSection id="history" title="History" initiallyOpen>dated samples</DetailSection>, { onBack }));
    expect(screen.getByTestId('system-monitor-cpu')).toHaveTextContent('CPU');
    expect(screen.getByText('dated samples')).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: /Back to overview/ }));
    expect(onBack).toHaveBeenCalledOnce();
  });

  it('keeps the measurement headline separate from source and freshness context', () => {
    const { container } = render(detailLayout(null, {
      layoutId: 'disk', title: 'Storage', headline: '20.0% utilized on /data', subhead: '/dev/data · 2s ago',
    }));

    expect(container.querySelector('[data-metric-detail-headline]')?.textContent).toBe('20.0% utilized on /data');
    expect(container.querySelector('[data-metric-detail-context]')?.textContent).toBe('/dev/data · 2s ago');
  });

  it('aligns sparse chart samples and time ticks to the shared detail window', () => {
    const sharedBounds = [
      { timestamp: at(0), value: 0 },
      { timestamp: at(10), value: 0 },
    ];
    const sparseSignal = [
      { timestamp: at(2), value: 20 },
      { timestamp: at(8), value: 40 },
    ];
    const { container } = render(detailLayout(
      <MetricLineChart data={sparseSignal} lines={line} unit="%" />,
      { chartSeries: [sharedBounds] },
    ));

    expect(screen.getByTestId('metric-series-value').getAttribute('d'))
      .toMatch(/^M200\.00,[\d.]+ L800\.00,[\d.]+$/);
    expect(container.querySelectorAll('.metric-chart-axis-label--time')).toHaveLength(5);
  });

  it('stays closed when it is closed before the page has drawn that it opened', async () => {
    let drawn!: () => void;
    const drawing = new Promise<void>(resolve => { drawn = resolve; });
    const SlowPart = ({ open }: { open: boolean }) => { if (open) use(drawing); return null; };
    const kept: boolean[] = [];
    const Page = () => {
      const [open, setOpen] = useState(false);
      return <Suspense>
        <DetailSection id="history" title="History" initiallyOpen={open}
          onOpenChange={next => { kept.push(next); startTransition(() => { setOpen(next); }); }}>dated samples</DetailSection>
        <SlowPart open={open} />
      </Suspense>;
    };
    render(<Page />);
    const details = () => screen.getByText('History').closest('details');

    fireEvent.click(screen.getByText('History'));
    await waitFor(() => { expect(kept).toEqual([true]); });
    expect(details()).toHaveAttribute('open');
    fireEvent.click(screen.getByText('History'));
    await waitFor(() => { expect(kept).toEqual([true, false]); });
    await act(async () => { drawn(); await drawing; });
    expect(details()).not.toHaveAttribute('open');

    fireEvent.click(screen.getByText('History'));
    await waitFor(() => { expect(kept).toEqual([true, false, true]); });
    expect(details()).toHaveAttribute('open');
  });

  it('keeps desktop detail routes focused and reveals secondary evidence on demand', async () => {
    render(detailLayout(<>
      <DetailSection id="summary" title="Current readings" initiallyOpen>current evidence</DetailSection>
      <DetailSection id="history" title="History">dated samples</DetailSection>
    </>));

    expect(screen.getByText('current evidence')).toBeVisible();
    expect(screen.queryByText('dated samples')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('History'));
    await waitFor(() => {
      expect(screen.getByText('History').closest('details')).toHaveAttribute('open');
      expect(screen.getByText('dated samples')).toBeVisible();
    });
    fireEvent.click(screen.getByText('History'));
    expect(screen.getByText('History').closest('details')).not.toHaveAttribute('open');
    expect(screen.getByText('dated samples')).not.toBeVisible();
    expect(screen.getByText('dated samples')).toBeInTheDocument();
  });

  it('changes the shared history window directly on phones', () => {
    media.phone = true;
    render(detailLayout(null));
    const range = screen.getByRole('combobox', { name: 'History time range' });
    expect(range).toHaveValue('1h');
    fireEvent.change(range, { target: { value: '15m' } });
    expect(range).toHaveValue('15m');
  });

  it('keeps phone detail sections ordered and lets the initially open section collapse', async () => {
    media.phone = true;
    const page = detailLayout(<>
      <DetailSection id="pressure" title="Pressure" initiallyOpen>pressure evidence</DetailSection>
      <DetailSection id="history" title="History">memory history</DetailSection>
    </>, { layoutId: 'memory', title: 'Memory', headline: '48%' });
    const { rerender } = render(page);
    expect(screen.getByText('pressure evidence')).toBeVisible();
    expect(screen.getByText('Pressure').closest('details')).toHaveAttribute('open');
    fireEvent.click(screen.getByText('Pressure'));
    await waitFor(() => {
      expect(screen.getByText('Pressure').closest('details')).not.toHaveAttribute('open');
      expect(screen.getByText('pressure evidence')).not.toBeVisible();
    });
    rerender(page);
    expect(screen.getByText('Pressure').closest('details')).not.toHaveAttribute('open');
    fireEvent.click(screen.getByText('Pressure'));
    await waitFor(() => expect(screen.getByText('pressure evidence')).toBeVisible());
    expect(screen.queryByText('memory history')).not.toBeInTheDocument();
    fireEvent.click(screen.getByText('History'));
    await waitFor(() => expect(screen.getByText('memory history')).toBeVisible());
  });

  it('keeps disclosure state on its section when an async sibling is inserted', async () => {
    media.phone = true;
    const page = (showRefreshError: boolean) => detailLayout(<>
      <DetailSection key="volumes" id="volumes" title="Volumes" initiallyOpen>mounted volumes</DetailSection>
      {showRefreshError && <DetailSection key="refresh-error" id="refresh-error" title="History refresh failed">refresh error</DetailSection>}
      <DetailSection key="analysis" id="analysis" title="Analysis">directory evidence</DetailSection>
    </>, { layoutId: 'disk', title: 'Disk', headline: '80%' });
    const { rerender } = render(page(false));

    fireEvent.click(screen.getByText('Analysis'));
    await waitFor(() => expect(screen.getByText('directory evidence')).toBeVisible());
    rerender(page(true));

    expect(screen.getByText('Analysis').closest('details')).toHaveAttribute('open');
    expect(screen.getByText('directory evidence')).toBeVisible();
    expect(screen.getByText('History refresh failed').closest('details')).not.toHaveAttribute('open');
    expect(screen.queryByText('refresh error')).not.toBeInTheDocument();
  });

  it('keeps shared time-toolbar geometry stable through loading, failure, and recovery', () => {
    const data = [{ timestamp: at(0), value: 1 }, { timestamp: at(1), value: 2 }];
    const page = (status: 'loading' | 'error' | 'ready', points: typeof data = []) => detailLayout(
      <DetailSection id="history" title="History"><MetricLineChart data={points} lines={line} status={status} /></DetailSection>,
      { historyStatus: status, chartSeries: points.length ? [points] : [] },
    );
    const { rerender } = render(page('loading'));
    expect(screen.getByTestId('metric-chart-window-loading')).toBeInTheDocument();
    const loadingPlaceholder = screen.getByTestId('metric-chart-window-loading');
    expect(loadingPlaceholder).toHaveClass('metric-chart-window--loading');

    rerender(page('error'));
    const failedPlaceholder = screen.getByTestId('metric-chart-window-reserved');
    expect(failedPlaceholder).toHaveClass('metric-chart-window--reserved');
    expect(failedPlaceholder).toHaveAttribute('aria-hidden', 'true');

    rerender(page('ready'));
    expect(screen.getByTestId('metric-chart-window-reserved')).toBeInTheDocument();

    rerender(page('loading'));
    expect(screen.getByTestId('metric-chart-window-loading')).toBeInTheDocument();

    rerender(page('ready', data));
    expect(screen.queryByTestId('metric-chart-window-loading')).not.toBeInTheDocument();
    expect(screen.queryByTestId('metric-chart-window-reserved')).not.toBeInTheDocument();
    expect(screen.getByTestId('metric-chart-window-controls')).toBeInTheDocument();
  });

  it('preserves chart inspection state when the viewport changes', () => {
    media.phone = true;
    const data = Array.from({ length: 3 }, (_, index) => ({ timestamp: `2026-01-01T00:00:0${String(index)}Z`, value: index + 1 }));
    const page = () => detailLayout(
      <DetailSection id="history" title="History" initiallyOpen><MetricLineChart data={data} lines={line} unit="%" /></DetailSection>,
      { chartSeries: [data] },
    );
    const { rerender } = render(page());
    fireEvent.change(screen.getByRole('slider', { name: 'Select metric sample' }), { target: { value: '1' } });
    expect(screen.getByText('Sample 2 of 3')).toBeInTheDocument();
    media.phone = false;
    rerender(page());
    expect(screen.getByTestId('metric-detail-layout-desktop')).toBeInTheDocument();
    expect(screen.getByText('Sample 2 of 3')).toBeInTheDocument();
  });

  it('keeps section behavior local when route composition adds wrappers', () => {
    render(detailLayout(<div><DetailSection id="wrapped" title="History" initiallyOpen>content</DetailSection></div>, {
      layoutId: 'wrapped', icon: <span />,
    }));
    expect(screen.getByTestId('detail-section-wrapped')).toBeInTheDocument();
    expect(screen.getByText('content')).toBeVisible();
  });

  it('distinguishes loading, empty, and failed history without plotting a previous range as current', () => {
    vi.useFakeTimers();
    const base = { data: [], lines: line, unit: '%', seriesLabel: 'CPU' };
    const { rerender, container } = render(<MetricLineChart {...base} />);
    expect(screen.getByText('No data in this window')).toBeInTheDocument();
    const lastRange = [{ timestamp: at(0), value: 20 }, { timestamp: at(1), value: 30 }];
    rerender(<MetricLineChart {...base} data={lastRange} status="loading" />);
    expect(container.firstChild).toHaveAttribute('aria-busy', 'true');
    expect(container.querySelector('[data-testid="metric-chart-visible-range"]')).toBeEmptyDOMElement();
    expect(container.querySelector('[data-testid="metric-chart-visible-range"]')).toHaveAttribute('aria-hidden', 'true');
    expect(container.querySelector('[data-testid="metric-chart-summary"]')).toHaveAttribute('aria-hidden', 'true');
    expect(container.querySelector('.chart-placeholder--reserved')).toBeInTheDocument();
    expect(container.querySelector('.chart-placeholder--loading')).toBeNull();
    expect(container.querySelector('[data-testid^="metric-series-"]')).toBeNull();
    act(() => { vi.advanceTimersByTime(299); });
    expect(container.querySelector('.chart-placeholder--loading')).toBeNull();
    act(() => { vi.advanceTimersByTime(1); });
    expect(container.querySelector('.chart-placeholder--loading')).toHaveAttribute('aria-hidden', 'true');
    expect(container.querySelector('.chart-placeholder--loading')?.childElementCount).toBe(1);
    rerender(<MetricLineChart {...base} status="error" />);
    expect(screen.getByRole('status', { name: 'CPU history unavailable' })).toHaveTextContent('Unavailable');
    rerender(<MetricLineChart {...base} data={lastRange} status="error" />);
    expect(container.querySelector('[data-testid^="metric-series-"]')).not.toBeNull();
  });

  it('uses a specific chart name and keeps one editable series visible', () => {
    const { container } = render(<MetricLineChart data={[{ timestamp: at(0), value: 20 }, { timestamp: at(1), value: 40 }, { timestamp: at(2), peer: 60, value: 50 }]} lines={[...line, { dataKey: 'peer', name: 'Memory', color: 'var(--color-warning)' }]} unit="%" seriesLabel="CPU" ariaLabel="CPU usage history" />);
    expect(screen.getByRole('img', { name: 'CPU usage history' })).toHaveAccessibleDescription(/CPU chart showing 3 of 3 dated samples/i);
    expect(screen.getByTestId('metric-series-value')).toHaveAttribute('d', expect.stringContaining('L'));
    expect(container.querySelectorAll('.metric-chart-axis-label').length).toBeGreaterThan(0);
    expect(container.querySelector('.metric-chart-plot__drawing text')).not.toBeInTheDocument();
    expect(screen.getAllByRole('button', { name: 'CPU' })).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: 'CPU' }));
    expect(screen.queryByTestId('metric-series-value')).not.toBeInTheDocument();
    expect(screen.getByTestId('metric-series-peer')).toBeInTheDocument();
  });

  it('keeps axis text outside the scalable drawing and pointer inspection uses plot coordinates', () => {
    const { container } = render(<MetricLineChart data={[{ timestamp: at(0), value: 20 }, { timestamp: at(1), value: 40 }, { timestamp: at(2), value: 60 }]} lines={line} unit="%" />);
    const plot = screen.getByRole('img');
    expect(screen.queryByText('Sample 3 of 3')).not.toBeInTheDocument();
    expect(screen.getByRole('slider', { name: 'Select metric sample' })).toBeInTheDocument();
    const description = plot.getAttribute('aria-description') ?? '';
    assert.ok(description.includes('sample slider'));
    assert.equal(description.includes('buttons are available'), false);
    const drawing = plot.querySelector('.metric-chart-plot__drawing');
    expect(drawing).not.toBeNull();
    Object.defineProperty(drawing, 'getBoundingClientRect', { value: () => ({ left: 60, width: 200, right: 260, top: 0, bottom: 300, height: 300, x: 60, y: 0, toJSON: () => ({}) }) });
    fireEvent.pointerMove(plot, { clientX: 70 });
    expect(screen.queryByText('Sample 1 of 3')).not.toBeInTheDocument();
    expect(screen.getByRole('slider', { name: 'Select metric sample' })).toHaveValue('0');
    expect(container.querySelector('[data-testid="metric-sample-cursor"]')).toHaveAttribute('x1', '0');
    expect(container.querySelector('[data-testid="metric-series-selected-value"]')).toBeInTheDocument();
    expect(container.querySelector('.metric-chart-pointer-readout')).toHaveTextContent('CPU 20%');
    fireEvent.change(screen.getByRole('slider', { name: 'Select metric sample' }), { target: { value: '1' } });
    expect(container.querySelector('.metric-chart-pointer-readout')).not.toBeInTheDocument();
    expect(screen.getByText('Sample 2 of 3')).toBeInTheDocument();
    expect(plot.querySelector('.metric-chart-axis-label--left')).toBeInTheDocument();
    expect(plot.querySelector('.metric-chart-axis-label--time')).toBeInTheDocument();
  });

  it('inspects duplicate timestamps separately and keeps the same sample as the history rolls forward', () => {
    const samples = [{ timestamp: at(0), value: 10 }, { timestamp: at(0), value: 30 }, { timestamp: at(1), value: 40 }];
    const { container, rerender } = render(<MetricLineChart data={samples} lines={line} unit="%" />);
    const slider = screen.getByRole('slider', { name: 'Select metric sample' });
    fireEvent.change(slider, { target: { value: '1' } });
    expect(container.querySelector('.metric-chart-sample-navigator__values')).toHaveTextContent('CPU 30%');
    fireEvent.change(slider, { target: { value: '2' } });
    rerender(<MetricLineChart data={[...samples.slice(1), { timestamp: at(2), value: 70 }]} lines={line} unit="%" />);
    expect(slider).toHaveValue('1');
    expect(container.querySelector('.metric-chart-sample-navigator__values')).toHaveTextContent('CPU 40%');
  });

  it('does not rescan history on pointer movement outside a shared detail window', () => {
    const points = Array.from({ length: 2048 }, (_, i) => ({ timestamp: new Date(i * 1000).toISOString(), value: i }));
    render(<MetricLineChart data={points} lines={line} unit="%" />);
    const plot = screen.getByRole('img');
    Object.defineProperty(plot.querySelector('svg'), 'getBoundingClientRect', { value: () => ({ left: 0, width: 100 }) });
    const parse = vi.spyOn(Date, 'parse');
    try {
      fireEvent.pointerMove(plot, { clientX: 95 });
      expect(screen.getByTestId('metric-series-selected-value')).toBeInTheDocument();
      expect(parse.mock.calls.length).toBeLessThan(20);
    } finally {
      parse.mockRestore();
    }
  });

  it('reuses derived plot geometry during pointer inspection', () => {
    const resolveAxis = vi.spyOn(metricLinePlotModel, 'resolveMetricAxisDomain');
    const buildPath = vi.spyOn(metricLinePlotModel, 'buildMetricLinePath');
    render(<MetricLineChart data={[{ timestamp: at(0), value: 20 }, { timestamp: at(1), value: 40 }, { timestamp: at(2), value: 60 }]} lines={line} unit="%" />);
    const axisCallsBeforeInspection = resolveAxis.mock.calls.length;
    const pathCallsBeforeInspection = buildPath.mock.calls.length;
    expect(axisCallsBeforeInspection).toBeGreaterThan(0);
    expect(axisCallsBeforeInspection).toBeLessThanOrEqual(2);
    expect(pathCallsBeforeInspection).toBeGreaterThan(0);
    const plot = screen.getByRole('img');
    const drawing = plot.querySelector('.metric-chart-plot__drawing');
    expect(drawing).not.toBeNull();
    Object.defineProperty(drawing, 'getBoundingClientRect', { value: () => ({ left: 0, width: 300, right: 300, top: 0, bottom: 300, height: 300, x: 0, y: 0, toJSON: () => ({}) }) });
    fireEvent.pointerMove(plot, { clientX: 150 });
    expect(screen.queryByText('Sample 2 of 3')).not.toBeInTheDocument();
    expect(screen.getByRole('slider', { name: 'Select metric sample' })).toHaveValue('1');
    expect(resolveAxis).toHaveBeenCalledTimes(axisCallsBeforeInspection);
    expect(buildPath).toHaveBeenCalledTimes(pathCallsBeforeInspection);
    fireEvent.change(screen.getByRole('slider', { name: 'Select metric sample' }), { target: { value: '2' } });
    expect(screen.getByText('Sample 3 of 3')).toBeInTheDocument();
  });

  it('uses independent axes and a logarithmic scale when requested', () => {
    render(<MetricLineChart data={[{ timestamp: at(0), level: 45, traffic: 2 }, { timestamp: at(1), level: 50, traffic: 200 }]} lines={[{ dataKey: 'level', name: 'Level', color: 'blue' }, { dataKey: 'traffic', name: 'Traffic', color: 'orange', yAxisId: 'right' }]} unit="%" rightYAxisUnit="/sec" yAxisScale="log" yDomain={[1, 'auto']} />);
    expect(screen.getByTestId('metric-axis-left')).toHaveAttribute('data-scale', 'log');
    expect(screen.getByTestId('metric-axis-right')).toHaveAttribute('data-scale', 'linear');
    expect(screen.getByTestId('metric-series-traffic')).toHaveAttribute('d', expect.stringContaining('L'));
  });

  it('formats mixed-axis sample values with each signal’s own unit', () => {
    const { container } = render(<MetricLineChart
      data={[
        { timestamp: at(0), level: 45, traffic: 2 },
        { timestamp: at(1), level: 50, traffic: 52000 },
      ]}
      lines={[
        { dataKey: 'level', name: 'Swap level', color: 'blue' },
        { dataKey: 'traffic', name: 'Swap traffic', color: 'orange', yAxisId: 'right', valueFormatter: value => `${value.toFixed(1)} pages/s` },
      ]}
      unit="%"
      rightYAxisUnit=" pages/s"
      valueFormatter={value => `${value.toFixed(1)}%`}
    />);

    expect(container.querySelector(".metric-chart-axis-label--right")?.parentElement).toHaveTextContent(/52K pages\/s/);
    fireEvent.change(screen.getByRole('slider', { name: 'Select metric sample' }), { target: { value: '0' } });
    const values = container.querySelectorAll('.metric-chart-sample-navigator__values > span');
    expect(values[0]).toHaveTextContent('Swap level 45.0%');
    expect(values[1]).toHaveTextContent('Swap traffic 2.0 pages/s');
    expect(values[1]).not.toHaveTextContent('2.0%');
  });

  it('keeps a single recorded observation visible as a point', () => {
    render(<MetricLineChart data={[{ timestamp: at(0), value: 17 }]} lines={line} unit="%" />);
    expect(screen.getByTestId('metric-series-marker-value')).toHaveAttribute('r', '3');
    expect(screen.getByText('Sample 1 of 1')).toBeInTheDocument();
  });

  it('breaks only the affected series on missing, invalid, or out-of-domain evidence', () => {
    render(<MetricLineChart data={[
      { timestamp: at(0), value: 10, peer: 1 },
      { timestamp: at(1), value: Number.NaN, peer: 2 },
      { timestamp: at(2), value: 200, peer: 3 },
      { timestamp: at(3), value: 40, peer: 4 },
    ]} lines={[...line, { dataKey: 'peer', name: 'Memory', color: 'orange' }]} unit="%" valueDomains={{ value: [0, 100] }} />);
    const primaryPath = screen.getByTestId('metric-series-value').getAttribute('d') ?? '';
    const peerPath = screen.getByTestId('metric-series-peer').getAttribute('d') ?? '';
    expect((primaryPath.match(/M/g) ?? []).length).toBe(2);
    expect((peerPath.match(/M/g) ?? []).length).toBe(1);
    expect(peerPath).toContain('L');
  });

  it('breaks both signals at a collector gap and omits invalid and future timestamps', () => {
    render(<MetricLineChart data={[
      { timestamp: at(0), value: 1, peer: 2 },
      { timestamp: 'not-a-time', value: 2, peer: 3 },
      { timestamp: at(1), value: 3, peer: 4, gapBefore: true },
      { timestamp: '2099-01-01T00:00:00Z', value: 4, peer: 5 },
    ]} lines={[...line, { dataKey: 'peer', name: 'Memory', color: 'orange' }]} unit="%" />);
    expect(screen.getByTestId('metric-series-value').getAttribute('d')?.match(/M/g)).toHaveLength(2);
    expect(screen.getByTestId('metric-series-peer').getAttribute('d')?.match(/M/g)).toHaveLength(2);
    expect(screen.getByTestId('metric-chart-visible-range')).toHaveTextContent('2 invalid/future omitted');
  });

  it('shares one absolute time window across charts while keeping per-signal sample inspection', async () => {
    const cpu = Array.from({ length: 8 }, (_, index) => ({ timestamp: new Date(Date.parse('2026-01-01T00:00:00Z') + index * 60_000).toISOString(), value: index + 1 }));
    const memory = cpu.map(point => ({ ...point, value: point.value * 10 }));
    render(detailLayout(<>
      <DetailSection id="cpu-history" title="CPU history" initiallyOpen><MetricLineChart data={cpu} lines={line} unit="%" seriesLabel="CPU" /></DetailSection>
      <DetailSection id="memory-history" title="Memory history"><MetricLineChart data={memory} lines={[{ dataKey: 'value', name: 'Memory', color: 'orange' }]} unit="%" seriesLabel="Memory" /></DetailSection>
    </>, { chartSeries: [cpu, memory] }));
    fireEvent.click(screen.getByText('Memory history'));
    await waitFor(() => { expect(screen.getAllByTestId('metric-chart-visible-range')).toHaveLength(2); });
    expect(screen.getAllByTestId('metric-chart-visible-range')).toHaveLength(2);
    expect(screen.getAllByTestId('metric-chart-visible-range').every(node => node.textContent === '')).toBe(true);
    expect(screen.getAllByRole('button', { name: 'Zoom all charts in' })).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: 'Zoom all charts in' }));
    expect(screen.getAllByTestId('metric-chart-visible-range').map(node => node.textContent)).toEqual(['6 of 8 samples', '6 of 8 samples']);
    const scrubber = screen.getByRole('slider', { name: 'Select CPU sample' });
    fireEvent.change(scrubber, { target: { value: '4' } });
    expect(screen.getByText('Sample 5 of 6')).toBeInTheDocument();
    expect(scrubber.getAttribute('aria-valuetext')).toMatch(/\d/);
    fireEvent.click(screen.getByRole('button', { name: 'Reset all chart windows' }));
    expect(screen.getAllByTestId('metric-chart-visible-range').every(node => node.textContent === '')).toBe(true);
    expect(screen.getByText('Sample 6 of 8')).toBeInTheDocument();
  });
});
