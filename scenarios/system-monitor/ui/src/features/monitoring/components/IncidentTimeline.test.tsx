import { fireEvent, screen } from '@testing-library/react';
import type { ComponentProps } from 'react';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it, vi } from 'vitest';
import { IncidentTimeline } from './IncidentTimeline';
import type { Investigation, MetricHistory } from '../../../types';
import { InvestigationSchema } from '@vrooli/proto-types/system-monitor/v1/investigations/investigations_pb';
import { InvestigationStatus } from '@vrooli/proto-types/system-monitor/v1/investigations/investigation_enums_pb';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';

const renderTimeline = (props: ComponentProps<typeof IncidentTimeline>) => render(<IncidentTimeline {...props} />);

function metricHistory(overrides: Partial<MetricHistory> = {}): MetricHistory {
  return {
    windowSeconds: 3600,
    sampleIntervalSeconds: 60,
    cpu: [],
    memory: [],
    swap: [],
    network: [],
    ...overrides,
  };
}

function point(minutesAgo: number, value: number) {
  return { timestamp: new Date(Date.now() - minutesAgo * 60_000).toISOString(), value };
}

function investigation(id: string, status: InvestigationStatus, details?: Investigation['details']): Investigation {
  return create(InvestigationSchema, {
    id,
    status,
    details,
    findings: '',
  });
}

function ChangeRange() {
  const { setRange } = useTimeRange();
  return <button onClick={() => { setRange('15m'); }}>Use 15-minute range</button>;
}

describe('IncidentTimeline', () => {
  it('hides previous-range metric changes until the selected history window arrives', () => {
    const previousWindow = metricHistory({ cpu: [point(30, 20), point(10, 45)] });
    const { rerender } = render(<>
      <ChangeRange />
      <IncidentTimeline history={previousWindow} historyLoading investigations={[]} onOpenSource={vi.fn()} onInvestigate={vi.fn()} />
    </>);
    expect(screen.getByText('CPU rose 25.0 pts')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Use 15-minute range' }));
    expect(screen.queryByText('CPU rose 25.0 pts')).not.toBeInTheDocument();
    expect(screen.getByRole('status', { name: 'Loading recent changes' })).toBeInTheDocument();

    rerender(<>
      <ChangeRange />
      <IncidentTimeline
        history={metricHistory({ windowSeconds: 900, cpu: [point(10, 20), point(2, 45)] })}
        historyLoading={false}
        investigations={[]}
        onOpenSource={vi.fn()}
        onInvestigate={vi.fn()}
      />
    </>);
    expect(screen.getByText('CPU rose 25.0 pts')).toBeInTheDocument();
  });

  it('keeps the latest change visible and reveals the remaining history on demand', () => {
    const history = metricHistory({
      cpu: [point(30, 20), point(10, 45)],
      memory: [point(30, 30), point(20, 42)],
      diskUsage: [point(30, 40), point(15, 55)],
    });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    expect(screen.getByText('CPU rose 25.0 pts')).toBeInTheDocument();
    const list = screen.getByRole('list');
    expect(list.querySelectorAll('li')).toHaveLength(1);
    expect(screen.queryByText('Memory rose 12.0 pts')).not.toBeInTheDocument();
    expect(screen.queryByText('Disk utilization rose 15.0 pts')).not.toBeInTheDocument();
    const expand = screen.getByRole('button', { name: 'Show 2 more entries' });
    expect(expand).toHaveAttribute('aria-expanded', 'false');
    fireEvent.click(expand);
    expect(list.querySelectorAll('li')).toHaveLength(3);
    expect(screen.getByText('Memory rose 12.0 pts')).toBeInTheDocument();
    expect(screen.getByText('Disk utilization rose 15.0 pts')).toBeInTheDocument();
    const laterEntry = screen.getByRole('button', { name: /Disk utilization rose 15\.0 pts/ });
    laterEntry.focus();
    expect(laterEntry).toHaveFocus();
    fireEvent.click(laterEntry);
    const collapse = screen.getByRole('button', { name: 'Show fewer entries' });
    expect(collapse).toHaveAttribute('aria-expanded', 'true');
    fireEvent.click(collapse);
    expect(list.querySelectorAll('li')).toHaveLength(2);
    expect(screen.getByRole('button', { name: /Disk utilization rose 15\.0 pts/ })).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(list.querySelectorAll('li')).toHaveLength(1);
    expect(screen.getByRole('button', { name: 'Show 2 more entries' })).toHaveFocus();
  });

  it('shows measured signal changes and investigations with source actions', () => {
    const onSource = vi.fn();
    const onInvestigate = vi.fn();
    const cpuFirst = point(30, 31);
    const cpuLatest = point(10, 46);
    const history = metricHistory({ cpu: [cpuFirst, cpuLatest] });
    const activeInvestigation = create(InvestigationSchema, {
      ...investigation('inv-1', InvestigationStatus.QUEUED),
      startTime: timestampFromDate(new Date(Date.now() - 29 * 60_000)),
      findings: 'root cause found',
    });
    renderTimeline({ history, investigations: [activeInvestigation], onOpenSource: onSource, onInvestigate });
    expect(screen.getByText('CPU rose 15.0 pts')).toBeInTheDocument();
    const trigger = screen.getByRole('button', { name: /CPU rose 15.0 pts/ });
    const eventTime = trigger.querySelector('time');
    expect(eventTime?.textContent).toBe('10m ago');
    expect(eventTime).toHaveAttribute('datetime', cpuLatest.timestamp);
    expect(eventTime).toHaveAttribute('title', new Date(cpuLatest.timestamp).toLocaleString());
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute('aria-expanded', 'true');
    const context = screen.getByRole('region', { name: 'Selected event context' });
    expect(context).toBeInTheDocument();
    expect(context).not.toHaveAttribute('data-rcl-card');
    expect(context.querySelector('[data-rcl-card]')).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: 'Open logs' }));
    fireEvent.click(screen.getByRole('button', { name: 'Open forensics' }));
    fireEvent.click(screen.getByRole('button', { name: 'Investigate this window' }));
    expect(onSource).toHaveBeenNthCalledWith(1, 'logs', expect.objectContaining({ id: `change-CPU-${cpuLatest.timestamp}`, at: cpuLatest.timestamp }));
    expect(onSource).toHaveBeenNthCalledWith(2, 'forensics', expect.objectContaining({ id: `change-CPU-${cpuLatest.timestamp}` }));
    expect(onInvestigate).toHaveBeenCalledOnce();
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    expect(screen.queryByRole('region', { name: 'Selected event context' })).not.toBeInTheDocument();
    expect(trigger).toHaveAttribute('aria-expanded', 'false');
    expect(trigger).toHaveFocus();
  });

  it('drops selected evidence when a refresh removes it from the inspected window', () => {
    const cpu = [point(30, 31), point(10, 46)];
    const props = {
      history: metricHistory({ cpu }),
      investigations: [],
      onOpenSource: vi.fn(),
      onInvestigate: vi.fn(),
    };
    const { rerender } = renderTimeline(props);
    fireEvent.click(screen.getByRole('button', { name: /CPU rose 15\.0 pts/ }));
    expect(screen.getByRole('region', { name: 'Selected event context' })).toBeInTheDocument();

    rerender(<IncidentTimeline {...props} history={metricHistory()} />);

    expect(screen.queryByRole('region', { name: 'Selected event context' })).not.toBeInTheDocument();
    rerender(<IncidentTimeline {...props} />);
    expect(screen.queryByRole('region', { name: 'Selected event context' })).not.toBeInTheDocument();
  });

  it('uses the shared status badge to keep critical investigation severity explicit', () => {
    const failed = create(InvestigationSchema, {
      ...investigation('failed', InvestigationStatus.FAILED),
      startTime: timestampFromDate(new Date(Date.now() - 2 * 60_000)),
    });
    renderTimeline({ history: null, investigations: [failed], onOpenSource: vi.fn(), onInvestigate: vi.fn() });

    const badge = screen.getByText('Critical').closest<HTMLElement>('[data-rcl-status-badge]');
    expect(badge).toHaveAttribute('data-tone', 'danger');
    expect(screen.getByRole('button', { name: /Investigation failed/ })).toContainElement(badge);
  });

  it('names the investigation status in words, never as the raw enum ordinal', () => {
    // `status` is a numeric proto enum. Interpolating it produced literal
    // titles like "Investigation 3" in the shipped UI.
    const completedInvestigation = create(InvestigationSchema, {
      ...investigation('inv-1', InvestigationStatus.COMPLETED),
      startTime: timestampFromDate(new Date(Date.now() - 30 * 60_000)),
      findings: 'done',
    });
    const history = metricHistory();
    renderTimeline({ history, investigations: [completedInvestigation], onOpenSource: vi.fn(), onInvestigate: vi.fn() });

    expect(screen.getByText(/Investigation completed/i)).toBeInTheDocument();
    expect(screen.queryByText(/Investigation 3\b/)).not.toBeInTheDocument();
  });

  it('does not turn connection counts into percentage or bandwidth changes', () => {
    const history = metricHistory({
      network: [point(1, 558)],
    });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });

    expect(screen.queryByText(/Network ingress/)).not.toBeInTheDocument();
    expect(screen.queryByText(/558\.0%/)).not.toBeInTheDocument();
    expect(screen.getByText('No qualifying changes found in this window.')).toBeInTheDocument();
  });

  it('reserves the quiet-window slot through first history load without mistaking pending for empty', () => {
    const props = { history: null, historyLoading: true, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() };
    const { rerender } = renderTimeline(props);
    expect(screen.getByRole('status', { name: 'Loading recent changes' })).toBeInTheDocument();
    expect(screen.queryByText('No qualifying changes found in this window.')).not.toBeInTheDocument();

    rerender(<IncidentTimeline {...props} history={metricHistory()} historyLoading={false} />);
    expect(screen.queryByRole('status', { name: 'Loading recent changes' })).not.toBeInTheDocument();
    expect(screen.getByText('No qualifying changes found in this window.')).toBeInTheDocument();
  });

  it('keeps the chronology slot and retry action when history fails after loading', () => {
    const retry = vi.fn();
    const props = { history: null, historyLoading: true, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn(), onRetryHistory: retry };
    const { rerender } = renderTimeline(props);
    rerender(<IncidentTimeline {...props} historyLoading={false} historyError="timeline unavailable" />);

    expect(screen.queryByRole('status', { name: 'Loading recent changes' })).not.toBeInTheDocument();
    expect(screen.getByRole('region', { name: 'Recent changes' })).toBeInTheDocument();
    expect(screen.getByText(/Could not refresh metric history/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: 'Retry' }));
    expect(retry).toHaveBeenCalledOnce();
  });

  it('retains every qualifying event and reports the full count on demand', () => {
    const investigations = Array.from({ length: 6 }, (_, index) => create(InvestigationSchema, {
      ...investigation(`event-${index}`, InvestigationStatus.QUEUED),
      startTime: timestampFromDate(new Date(Date.now() - (index + 1) * 60_000)),
    }));
    renderTimeline({ history: metricHistory(), investigations, onOpenSource: vi.fn(), onInvestigate: vi.fn() });

    const list = screen.getByRole('list');
    expect(list.querySelectorAll('li')).toHaveLength(1);
    const expand = screen.getByRole('button', { name: 'Show 5 more entries' });
    fireEvent.click(expand);
    expect(list.querySelectorAll('li')).toHaveLength(6);
    expect(screen.getByRole('button', { name: 'Show fewer entries' })).toHaveAttribute('aria-expanded', 'true');
  });

  it('keeps change rows concise and reveals full comparable evidence on selection', async () => {
    const history = metricHistory({
      cpu: [point(10, 36), point(1, 44)],
    });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    expect(screen.getByText('CPU rose 8.0 pts')).toBeInTheDocument();
    expect(screen.queryByText(/CPU rose from 36\.0% at/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /CPU rose 8\.0 pts/ }));
    await screen.findByText(/36\.0% at/);
    expect(screen.getByRole('region', { name: 'Selected event context' }))
      .toHaveTextContent(/36\.0% at .* → 44\.0% at .*\(\+8\.0 percentage points\)\. Gaps excluded\./);
  });

  it('does not compare across missing history gaps or insignificant shifts', () => {
    const history = metricHistory({ cpu: [
      point(4, 20), point(3, 42), { ...point(2, 43), gapBefore: true }, point(1, 44),
    ] });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    expect(screen.queryByText(/CPU rose/)).not.toBeInTheDocument();
    expect(screen.getByText('No qualifying changes found in this window.')).toBeInTheDocument();
  });

  it('keeps bandwidth ingress and egress separate and in Mbps', () => {
    const history = metricHistory({
      networkBandwidthIn: [point(2, 8), point(1, 15)],
      networkBandwidthOut: [point(2, 40), point(1, 32)],
    });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more entry' }));
    expect(screen.getByText('Network ingress rose 7.0 Mbps')).toBeInTheDocument();
    expect(screen.getByText('Network egress fell 8.0 Mbps')).toBeInTheDocument();
  });

  it('includes disk throughput and connection-count changes with their own units', async () => {
    const diskRead = [point(2, 2), point(1, 10)];
    const history = metricHistory({
      diskRead,
      diskWrite: diskRead.map((sample, index) => ({ ...sample, value: index === 0 ? 1 : 4 })),
      network: [point(2, 12), point(1, 20)],
    });
    renderTimeline({ history, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    fireEvent.click(screen.getByRole('button', { name: 'Show 1 more entry' }));
    fireEvent.click(screen.getByRole('button', { name: /Disk I\/O throughput rose 11\.0 MB\/s/ }));
    await screen.findByText(/3\.0 MB\/s at/);
    expect(screen.getByRole('region', { name: 'Selected event context' })).toHaveTextContent(
      /3\.0 MB\/s at .* → 14\.0 MB\/s at .*\(\+11\.0 MB\/s\)\. Gaps excluded\./,
    );
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    fireEvent.click(screen.getByRole('button', { name: /Network connections rose 8 connections/ }));
    await screen.findByText(/12 connections at/);
    expect(screen.getByRole('region', { name: 'Selected event context' })).toHaveTextContent(
      /12 connections at .* → 20 connections at .*\(\+8 connections\)\. Gaps excluded\./,
    );
  });

  it('uses one inclusive five-unit threshold across every signal type', () => {
    const cases: Array<[string, () => MetricHistory]> = [
      ['CPU rose 5.0 pts', () => metricHistory({ cpu: [point(2, 20), point(1, 25)] })],
      ['Memory rose 5.0 pts', () => metricHistory({ memory: [point(2, 30), point(1, 35)] })],
      ['Disk utilization rose 5.0 pts', () => metricHistory({ diskUsage: [point(2, 40), point(1, 45)] })],
      ['Disk I/O throughput rose 5.0 MB/s', () => metricHistory({ diskRead: [point(2, 1), point(1, 4)], diskWrite: [point(2, 1), point(1, 3)] })],
      ['Network connections rose 5 connections', () => metricHistory({ network: [point(2, 100), point(1, 105)] })],
      ['Network ingress rose 5.0 Mbps', () => metricHistory({ networkBandwidthIn: [point(2, 2), point(1, 7)] })],
      ['Network egress fell 5.0 Mbps', () => metricHistory({ networkBandwidthOut: [point(2, 12), point(1, 7)] })],
      ['GPU utilization rose 5.0 pts', () => metricHistory({ gpu: [point(2, 10), point(1, 15)] })],
    ];

    for (const [label, makeHistory] of cases) {
      const view = renderTimeline({ history: makeHistory(), investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
      expect(screen.getByText(label)).toBeInTheDocument();
      expect(screen.getByRole('region', { name: 'Recent changes' })).toHaveAccessibleDescription(/five percentage points.*five connections/);
      view.unmount();
    }
  });

  it('omits the chronology panel when no history was returned', () => {
    renderTimeline({ history: null, investigations: [], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    expect(screen.queryByRole('region', { name: 'Recent changes' })).not.toBeInTheDocument();
  });

  it('keeps investigations inside the inspected window and discloses events without valid time', async () => {
    const now = Date.now();
    const history = metricHistory({
      windowSeconds: 600,
      windowStart: new Date(now - 10 * 60_000).toISOString(),
      windowEnd: new Date(now).toISOString(),
      cpu: [point(40, 30), point(30, 60)],
    });
    const current = create(InvestigationSchema, {
      ...investigation('current', InvestigationStatus.COMPLETED),
      startTime: timestampFromDate(new Date(Date.now() - 5 * 60_000)),
      findings: 'inside selected window',
    });
    const old = create(InvestigationSchema, {
      ...investigation('old', InvestigationStatus.COMPLETED),
      startTime: timestampFromDate(new Date(Date.now() - 2 * 60 * 60_000)),
      findings: 'outside selected window',
    });
    const untimed = investigation('untimed', InvestigationStatus.QUEUED);
    renderTimeline({ history, investigations: [old, untimed, current], onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    expect(screen.queryByText(/inside selected window/)).not.toBeInTheDocument();
    expect(screen.queryByText(/outside selected window/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Investigation completed/ }));
    await screen.findByText('inside selected window');
    expect(screen.getByRole('region', { name: 'Selected event context' })).toHaveTextContent('inside selected window');
    expect(screen.queryByRole('region', { name: 'Selected event context' })).not.toHaveTextContent('outside selected window');
    expect(screen.queryByText(/CPU rose/)).not.toBeInTheDocument();
    expect(screen.getByRole('status')).toHaveTextContent('1 investigation event has no valid start time');
  });

  it('shows metric changes and investigation fallback details without alert severity claims', async () => {
    const history = metricHistory({
      memory: [point(10, 70), point(1, 78)],
      network: [point(1, 79)],
      diskUsage: [point(10, 65), point(1, 74)],
    });
    const investigations = [
      create(InvestigationSchema, {
        ...investigation('failed', InvestigationStatus.COMPLETED),
        startTime: timestampFromDate(new Date(Date.now() - 3 * 60_000)),
      }),
      create(InvestigationSchema, {
        ...investigation('details', InvestigationStatus.QUEUED, { attached: true }),
        startTime: timestampFromDate(new Date(Date.now() - 2 * 60_000)),
      }),
    ];
    const { container } = renderTimeline({ history, investigations, onOpenSource: vi.fn(), onInvestigate: vi.fn() });
    fireEvent.click(screen.getByRole('button', { name: 'Show 3 more entries' }));
    expect(screen.getByText('Memory rose 8.0 pts')).toBeInTheDocument();
    expect(screen.getByText('Disk utilization rose 9.0 pts')).toBeInTheDocument();
    expect(container.querySelectorAll('[data-rcl-status-badge]')).toHaveLength(0);
    expect(screen.queryByText(/Investigation details attached/)).not.toBeInTheDocument();
    expect(screen.queryByText(/Investigation activity recorded/)).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: /Investigation queued/ }));
    await screen.findByText('Investigation details attached');
    expect(screen.getByRole('region', { name: 'Selected event context' })).toHaveTextContent('Investigation details attached');
    fireEvent.click(screen.getByRole('button', { name: 'Close' }));
    fireEvent.click(screen.getByRole('button', { name: /Investigation completed/ }));
    await screen.findByText('Investigation activity recorded');
    expect(screen.getByRole('region', { name: 'Selected event context' })).toHaveTextContent('Investigation activity recorded');
  });
});
