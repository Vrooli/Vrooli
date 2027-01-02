import { TimeRangeSelect } from '../../../shared/time/TimeRangeSelect';
import { SignalArea } from '../../../shared/components/SignalArea';
import { useId, createContext, startTransition, useContext, useOptimistic, useState, useMemo, useCallback } from 'react';
import type { ReactNode, CSSProperties } from 'react';
import { Activity, ArrowLeft, ChartNoAxesCombined, Layers, ListTree, ChevronDown, ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { Slider } from '@vrooli/react-component-library/Slider/1';
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { datedChartSamples, sampleBoundary } from '../metricLineChartModel';
import type { MetricChartPoint, MetricHistoryChartStatus } from '../metricLineChartModel';
import { buildMetricLinePath, metricAxisTicks, metricAxisY, metricChartPointPosition, metricChartTimePosition, metricChartTimeTicks, nearestMetricSample, resolveMetricAxisDomain } from '../metricLinePlotModel';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import { deriveChartTimeBounds, panChartTimeWindow, resolveChartTimeWindow, zoomChartTimeWindow, type ChartTimeBounds, type ChartTimeWindow, type ChartTimeWindowState } from '../chartTimeWindowModel';
import { formatChartTime } from '../../../shared/utils/formatters';
import './MetricDetailViews.css';
import './MetricLineChart.css';

// ── Interfaces ──────────────────────────────────────────────────────────────

export interface MetricDetailLayoutProps {
  layoutId: string;
  title: string;
  icon: ReactNode;
  headline: ReactNode;
  subhead?: string;
  onBack: () => void;
  children: ReactNode;
  /** Route-owned histories drive one shared time window without inspecting chart elements. */
  chartSeries: readonly (readonly MetricChartPoint[])[];
  historyStatus: MetricHistoryChartStatus;
}

export interface DetailSectionProps {
  placement?: 'trend' | 'summary';
  id: string;
  title: string;
  /** Keep recovery or other time-critical evidence visible on initial entry. */
  initiallyOpen?: boolean;
  onOpenChange?: (open: boolean) => void;
  children: ReactNode;
}

const PhoneDetailContext = createContext(false);

export function DetailSection({ id, title, placement, initiallyOpen = false, onOpenChange, children }: DetailSectionProps) {
  const phone = useContext(PhoneDetailContext);
  const Icon = id.includes('history') ? ChartNoAxesCombined
    : ['memory-consumers', 'paging-consumers', 'cpu-attribution', 'ownership', 'process-monitor'].includes(id) ? ListTree
    : ['mounted-volumes', 'interfaces', 'gpu-devices', 'connection-pools'].includes(id) ? Layers : Activity;
  return (
    <section
      data-detail-section={id}
      data-placement={placement}
      data-testid={`detail-section-${id}`}
      data-detail-title={title}
      className={`detail-layout-section min-w-0${phone ? ' metric-detail-phone-section' : ''}`}
      aria-label={title}
      tabIndex={-1}
    >
      <DetailDisclosure icon={<Icon size={17} aria-hidden="true" />} title={title} initiallyOpen={initiallyOpen} onOpenChange={onOpenChange}>{children}</DetailDisclosure>
    </section>
  );
}

type MetricDetailPageHeaderProps = Pick<MetricDetailLayoutProps, 'layoutId' | 'title' | 'icon' | 'headline' | 'subhead' | 'onBack'>;

function MetricDetailPageHeader({
  layoutId,
  title,
  icon,
  headline,
  subhead,
  onBack,
}: MetricDetailPageHeaderProps) {
  const phone = useContext(PhoneDetailContext);
  return (
    <header className="resource-heading" data-testid={`metric-detail-heading-${layoutId}`}>
      <div className="resource-heading__title">
        <button type="button" onClick={onBack} aria-label="Back to overview" title="Back to overview"><ArrowLeft size={20} aria-hidden="true" /></button>
        <span aria-hidden="true">{icon}</span>
        <h1 data-testid={`system-monitor-${layoutId}`}>{title}</h1>
        {phone && <TimeRangeSelect short />}
      </div>
      <div data-metric-detail-headline="">{headline}</div>
      {subhead && <small data-metric-detail-context="">{subhead}</small>}
    </header>
  );
}

function DetailDisclosure({
  icon,
  title,
  children,
  initiallyOpen,
  onOpenChange,
}: {
  icon: ReactNode;
  title: string;
  children: ReactNode;
  initiallyOpen: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [hasOpened, setHasOpened] = useState(initiallyOpen);
  // What the person last asked for, until the page has drawn it. The page can be
  // slower than the next press, and that press must be compared with this one.
  const [open, setAsked] = useOptimistic(initiallyOpen);
  return (
    <details open={open} onToggle={event => {
      const next = event.currentTarget.open;
      if (next) setHasOpened(true);
      if (!onOpenChange || next === open) return;
      startTransition(() => {
        setAsked(next);
        onOpenChange(next);
      });
    }}>
      <summary className="metric-detail-section__summary flex-row-between gap-md text-sm text-bright">
        <span>{icon}{title}</span>
        <ChevronDown size={18} aria-hidden="true" />
      </summary>
      {hasOpened ? <div className="metric-detail-section__content flex-col-gap-sm">{children}</div> : null}
    </details>
  );
}

interface MetricLineChartLineConfig {
  dataKey: string;
  name: string;
  color: string;
  strokeWidth?: number;
  yAxisId?: 'left' | 'right';
  /** Override the chart's shared unit for this signal in the sample inspector. */
  valueFormatter?: (value: number) => string;
}

/**
 * Why a chart has three empty states, not one.
 *
 * `loading` (history not fetched yet), `empty` (fetched, nothing in the
 * window) and `error` (the series could not be loaded) look identical to a
 * user if they render the same sentence — which is how a hard backend failure
 * can sit unnoticed behind what reads as a slow spinner. They are kept
 * distinct here deliberately.
 */
export type MetricChartStatus = 'loading' | 'ready' | 'error';

export interface MetricLineChartProps {
  data: MetricChartPoint[];
  lines: MetricLineChartLineConfig[];
  unit?: string;
  height?: number;
  yDomain?: [number | 'auto', number | 'auto'];
  /** Semantic value bounds; out-of-domain observations become gaps instead of being clipped to an axis rail. */
  valueDomains?: Partial<Record<string, [number, number]>>;
  rightYAxisUnit?: string;
  rightYAxisDomain?: [number | 'auto', number | 'auto'];
  yAxisScale?: 'linear' | 'log';
  valueFormatter?: (value: number) => string;
  className?: string;
  style?: CSSProperties;
  /** Defaults to 'ready' so existing call sites keep their behaviour. */
  status?: MetricChartStatus;
  /** Label used in the empty state, e.g. "memory". */
  seriesLabel?: string;
  /** Distinguishes this plot from other charts with the same metric family. */
  ariaLabel?: string;
}

type MetricSampleSelection = { timestamp: string; source: 'pointer' | 'slider' };

const ChartTimeWindowContext = createContext<ChartTimeWindow | null>(null);

const windowClock = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' });

function MetricChartWindowControls({
  bounds,
  window,
  onChange,
  loading,
}: {
  bounds: ChartTimeBounds | null;
  window: ChartTimeWindow | null;
  onChange: (window: ChartTimeWindow) => void;
  loading: boolean;
}) {
  if (!bounds || !window) {
    return (
      <div
        className={`metric-chart-window metric-chart-window--${loading ? 'loading' : 'reserved'}`}
        aria-hidden="true"
        data-testid={loading ? 'metric-chart-window-loading' : 'metric-chart-window-reserved'}
      />
    );
  }
  const full = window.start <= bounds.start && window.end >= bounds.end;
  return (
    <div className="metric-chart-window" data-testid="metric-chart-window-controls" role="group" aria-label="Shared chart time window">
      <div className="metric-chart-window__range flex flex-wrap gap-xs text-xs text-secondary" role="status" aria-live="polite" aria-label="Visible history window">
        <time dateTime={new Date(window.start).toISOString()}>{windowClock.format(window.start)}</time><span aria-hidden="true">–</span><time dateTime={new Date(window.end).toISOString()}>{windowClock.format(window.end)}</time>
      </div>
      <div className="metric-chart-window__actions flex items-center gap-xs">
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ZoomIn size={16} />} aria-label="Zoom all charts in" onClick={() => { onChange(zoomChartTimeWindow(window, bounds, 'in')); }} disabled={window.end - window.start <= 1_000}><span className="rcl-visually-hidden">Zoom all charts in</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ZoomOut size={16} />} aria-label="Zoom all charts out" onClick={() => { onChange(zoomChartTimeWindow(window, bounds, 'out')); }} disabled={full}><span className="rcl-visually-hidden">Zoom all charts out</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ChevronLeft size={16} />} aria-label="Pan all charts earlier" onClick={() => { onChange(panChartTimeWindow(window, bounds, -1)); }} disabled={window.start <= bounds.start}><span className="rcl-visually-hidden">Pan all charts earlier</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ChevronRight size={16} />} aria-label="Pan all charts later" onClick={() => { onChange(panChartTimeWindow(window, bounds, 1)); }} disabled={window.end >= bounds.end}><span className="rcl-visually-hidden">Pan all charts later</span></Button>
        <Button type="button" variant="ghost" size="sm" density="compact" shape="square" aria-label="Reset all chart windows" onClick={() => { onChange(bounds); }} disabled={full}>Reset</Button>
      </div>
    </div>
  );
}

// ── Shared Components ───────────────────────────────────────────────────────

export const MetricDetailLayout = ({ layoutId, title, icon, headline, subhead, onBack, children, chartSeries, historyStatus }: MetricDetailLayoutProps) => {
  const phone = useMediaQuery('(max-width: 48rem)');
  const { range } = useTimeRange();
  const bounds = useMemo(
    () => historyStatus === 'loading' ? null : deriveChartTimeBounds(chartSeries, Date.now()),
    [chartSeries, historyStatus],
  );
  const [windowState, setWindowState] = useState<ChartTimeWindowState | null>(null);
  const visibleWindow = useMemo(
    () => resolveChartTimeWindow(windowState, bounds, range.key),
    [windowState, bounds, range.key],
  );
  const commitWindow = useCallback((window: ChartTimeWindow) => {
    if (bounds) setWindowState({ rangeKey: range.key, extent: bounds, window });
  }, [bounds, range.key]);
  return (
    <ChartTimeWindowContext.Provider value={visibleWindow}>
      <PhoneDetailContext.Provider value={phone}>
        <div data-resource={layoutId} data-elevated="false" className={`metric-detail-layout min-w-0 metric-detail-layout--${phone ? 'phone' : 'desktop'}`} data-testid={`metric-detail-layout-${phone ? 'phone' : 'desktop'}`}>
          <div className="resource-masthead">
            <MetricDetailPageHeader {...{ layoutId, title, icon, headline, subhead, onBack }} />
            <MetricChartWindowControls bounds={bounds} window={visibleWindow} onChange={commitWindow} loading={historyStatus === 'loading'} />
          </div>
          <div className={`detail-layout-content min-w-0${phone ? ' metric-detail-phone-sections' : ''}`}>
            {children}
          </div>
        </div>
      </PhoneDetailContext.Provider>
    </ChartTimeWindowContext.Provider>
  );
};

// ── Private Helpers ─────────────────────────────────────────────────────────

const chartNumber = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 });
const compactTick = new Intl.NumberFormat(undefined, { notation: 'compact', maximumSignificantDigits: 3 });
// Keep exact units in the inspector. Counts are already named by the series.
function formatTick(value: number, unit: string | undefined, formatSample: (n: number) => string) {
  if (unit === 'bytes' || unit === undefined) return formatSample(value);
  const suffix = unit.trim();
  const number = compactTick.format(value);
  if (!suffix || suffix === 'processes' || suffix === 'order') return number;
  if (suffix === '%') return number + suffix;
  return number + ' ' + (suffix === 'packets/s' ? 'pkt/s' : suffix);
}

const chartClock = new Intl.DateTimeFormat(undefined, { hour: '2-digit', minute: '2-digit', second: '2-digit' });
const formatTimeLabel = (timestamp: string) => chartClock.format(Date.parse(timestamp));

const defaultValueFormatter = (unit?: string) => (value: number) => {
  if (!Number.isFinite(value)) {
    return '—';
  }
  const formatted = chartNumber.format(value);
  return unit ? `${formatted}${unit}` : formatted;
};

const AUTO_AXIS_DOMAIN: [number | 'auto', number | 'auto'] = ['auto', 'auto'];

// ── Chart Placeholders ──────────────────────────────────────────────────────

const ChartSkeleton = ({ height }: { height: number }) => (
  <div
    className="chart-placeholder chart-placeholder--loading flex-col"
    style={{ height }}
    aria-hidden="true"
  >
    <div className="chart-skeleton__plot flex-1" />
  </div>
);

const ChartEmptyState = ({ height, seriesLabel }: { height: number; seriesLabel?: string }) => (
  <div className="chart-placeholder chart-placeholder--empty flex-col items-center justify-center gap-sm p-lg text-center" style={{ height }} role="status">
    <div className="chart-placeholder__title">No data in this window</div>
    <div className="chart-placeholder__caption">
      {seriesLabel
        ? `No ${seriesLabel} samples were recorded for the selected time range.`
        : 'No samples were recorded for the selected time range.'}
    </div>
  </div>
);

const ChartErrorState = ({ height, seriesLabel }: { height: number; seriesLabel?: string }) => (
  <div
    className="chart-placeholder chart-placeholder--error flex-col items-center justify-center gap-sm p-lg text-center"
    style={{ height }}
    role="status"
    aria-label={`${seriesLabel ?? 'Metric'} history unavailable`}
  >
    <div className="chart-placeholder__title text-error">Unavailable</div>
  </div>
);

// ── MetricLineChart ─────────────────────────────────────────────────────────

export const MetricLineChart = ({
  data,
  lines,
  unit,
  height: requestedHeight,
  yDomain = AUTO_AXIS_DOMAIN,
  valueDomains,
  rightYAxisUnit,
  rightYAxisDomain = AUTO_AXIS_DOMAIN,
  yAxisScale = 'linear',
  valueFormatter,
  className,
  style,
  status = 'ready',
  seriesLabel,
  ariaLabel,
}: MetricLineChartProps) => {
  const phone = useContext(PhoneDetailContext);
  const height = requestedHeight ?? (phone ? 190 : 260);
  const loadingIndicatorVisible = usePendingIndicator(status === 'loading', LOADING_INDICATOR_DELAY_MS);
  const chartId = useId();
  const { points: chartSamples, times, invalidCount: invalidObservationCount } = useMemo(
    () => datedChartSamples(data, Date.now()),
    [data]
  );
  const [hiddenSeries, setHiddenSeries] = useState<Set<string>>(new Set());
  const chartWindow = useContext(ChartTimeWindowContext);
  const [selection, setSelection] = useState<MetricSampleSelection & { index: number }>();
  const { visibleData, visibleTimes, timeDomain } = useMemo(() => {
    const start = chartWindow ? sampleBoundary(times, chartWindow.start) : 0;
    const end = chartWindow ? sampleBoundary(times, chartWindow.end, true) : times.length;
    const full = start === 0 && end === times.length;
    return {
      visibleData: full ? chartSamples : chartSamples.slice(start, end),
      visibleTimes: full ? times : times.slice(start, end),
      timeDomain: chartWindow ?? { start: times[0] ?? 0, end: times.at(-1) ?? 0 },
    };
  }, [chartSamples, times, chartWindow]);
  // When live history rolls forward, retain the inspected observation if it still exists.
  const candidate = selection && visibleData[selection.index]?.timestamp !== selection.timestamp
    ? sampleBoundary(visibleTimes, Date.parse(selection.timestamp))
    : selection?.index;
  const selectedIndexInWindow = candidate !== undefined && visibleData[candidate]?.timestamp === selection?.timestamp
    ? candidate : -1;
  const selectedIndex = selectedIndexInWindow >= 0 ? selectedIndexInWindow : visibleData.length - 1;
  const selectedSample = selectedIndex >= 0 ? visibleData[selectedIndex] : undefined;
  const showSampleDetails = (selection?.source === 'slider' && selectedIndexInWindow >= 0) || visibleData.length === 1;
  const selectedHasInvalidValue = Boolean(selectedSample && lines.some(line => {
    if (hiddenSeries.has(line.dataKey)) return false;
    const value = selectedSample[line.dataKey];
    if (value === undefined || value === null) return false;
    const domain = valueDomains?.[line.dataKey];
    return typeof value !== 'number' || !Number.isFinite(value)
      || Boolean(domain && (value < domain[0] || value > domain[1]));
  }));

  const selectSample = (index: number) => {
    const timestamp = visibleData[index]?.timestamp;
    if (timestamp) setSelection({ timestamp, index, source: 'slider' });
  };
  const inspectAtPointer = (event: { clientX: number; currentTarget: HTMLDivElement }) => {
    if (visibleData.length < 2) return;
    const bounds = event.currentTarget.querySelector('.metric-chart-plot__drawing')?.getBoundingClientRect();
    if (!bounds?.width) return;
    const fraction = Math.max(0, Math.min(1, (event.clientX - bounds.left) / bounds.width));
    const index = nearestMetricSample(visibleTimes, timeDomain.start + (timeDomain.end - timeDomain.start) * fraction);
    const timestamp = visibleData[index]?.timestamp;
    if (timestamp && (selection?.index !== index || selection.timestamp !== timestamp || selection.source !== 'pointer')) {
      setSelection({ index, timestamp, source: 'pointer' });
    }
  };

  const toggleSeries = useCallback((key: string) => {
    if (!key) return;
    setHiddenSeries(prev => {
      const next = new Set(prev);
      if (next.has(key)) {
        next.delete(key);
      } else {
        if (next.size < lines.length - 1) {
          next.add(key);
        }
      }
      return next;
    });
  }, [lines.length]);

  const fmtr = useMemo(() => valueFormatter ?? defaultValueFormatter(unit), [unit, valueFormatter]);
  const plot = useMemo(() => {
    const axes = ['left', ...(lines.some(line => line.yAxisId === 'right') ? ['right' as const] : [])] as const;
    const axisModels = axes.flatMap(axis => {
      const axisLines = lines.filter(line => (line.yAxisId ?? 'left') === axis && !hiddenSeries.has(line.dataKey));
      if (!axisLines.length) return [];
      const scale = axis === 'left' ? yAxisScale : 'linear';
      const domain = resolveMetricAxisDomain(
        visibleData,
        axisLines,
        axis,
        axis === 'left' ? yDomain : rightYAxisDomain,
        scale,
        valueDomains,
      );
      return [{ axis, axisLines, domain, scale, ticks: metricAxisTicks(domain, scale) }];
    });
    const series = lines.flatMap(line => {
      if (hiddenSeries.has(line.dataKey)) return [];
      const axis = line.yAxisId ?? 'left';
      const axisModel = axisModels.find(model => model.axis === axis);
      if (!axisModel) return [];
      const lastPoint = visibleData.at(-1);
      return [{
        line,
        ...buildMetricLinePath(visibleData, line, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], timeDomain, visibleTimes),
        marker: lastPoint
          ? metricChartPointPosition(visibleData, lastPoint, line.dataKey, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], timeDomain)
          : undefined,
      }];
    });
    return { axisModels, series };
  }, [visibleData, lines, hiddenSeries, yDomain, rightYAxisDomain, yAxisScale, valueDomains, timeDomain, visibleTimes]);
  const selectedX = selection && selectedSample?.timestamp === selection.timestamp
    ? metricChartTimePosition(visibleData, selectedSample.timestamp, timeDomain)
    : undefined;
  const selectedMarkers = selectedX === undefined || !selectedSample ? [] : lines.flatMap(line => {
    if (hiddenSeries.has(line.dataKey)) return [];
    const axisModel = plot.axisModels.find(model => model.axis === (line.yAxisId ?? 'left'));
    if (!axisModel) return [];
    const position = metricChartPointPosition(visibleData, selectedSample, line.dataKey, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], timeDomain);
    return position ? [{ line, position }] : [];
  });
  // Keep both SVG geometry and expensive locale-aware labels out of the pointer loop.
  const traces = useMemo(() => (
    <>
      {plot.axisModels.map(({ axis, domain, scale, ticks }) => (
        <g key={axis} data-testid={`metric-axis-${axis}`} data-scale={scale} data-domain={JSON.stringify(domain)}>
          {axis === plot.axisModels[0]?.axis && ticks.map((tick, index) => {
            const y = metricAxisY(tick, domain, scale);
            return <line key={index} x1="0" x2="1000" y1={y} y2={y} className="metric-chart-gridline" />;
          })}
        </g>
      ))}
      {plot.series.map(({ line, path, area, dots, marker }, index) => {
        const id = `${chartId}-${String(index)}`;
        const solo = lines.length === 1;
        const stroke = solo ? `url(#${id}-spectrum)` : line.color;
        return (
          <g key={line.dataKey}>
            {solo ? <SignalArea id={id} width={1000} color={line.color} area={area} /> : <>
              <defs>
                <linearGradient id={`${id}-wash`} x1="0" y1="0" x2="0" y2="1">
                  <stop stopColor={line.color} stopOpacity=".12" />
                  <stop offset="1" stopColor={line.color} stopOpacity="0" />
                </linearGradient>
              </defs>
              {area && <path d={area} fill={`url(#${id}-wash)`} />}
            </>}
            <path id={id} data-testid={`metric-series-${line.dataKey}`} d={path} fill="none" stroke={stroke} strokeWidth={line.strokeWidth ?? 2} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
            {dots && visibleData.length > 1 && <path d={dots} fill="none" stroke={line.color} strokeWidth="5" strokeLinecap="round" vectorEffect="non-scaling-stroke" />}
            {marker && (
              <g transform={`translate(${String(marker.x)} ${String(marker.y)})`} fill={line.color}>
                <path d="M0 0h0" stroke={line.color} strokeOpacity=".2" strokeWidth="16" strokeLinecap="round" vectorEffect="non-scaling-stroke" />
                <circle data-testid={`metric-series-marker-${line.dataKey}`} r="3" stroke={line.color} strokeWidth="3" vectorEffect="non-scaling-stroke" />
              </g>
            )}
          </g>
        );
      })}
    </>
  ), [plot, chartId, lines.length, visibleData.length]);
  const labels = useMemo(() => {
    const timeTicks = metricChartTimeTicks(visibleData, chartWindow ? 5 : Math.min(5, visibleData.length), timeDomain);
    const reference = new Date(timeDomain.start).toISOString();
    const formatTimeTick = (timestamp: string) => timeDomain.end - timeDomain.start < 60_000
      ? formatTimeLabel(timestamp) : formatChartTime(timestamp, reference);
    return <>
      {plot.axisModels.map(({ axis, domain, scale, ticks }) => {
        const tickUnit = axis === 'right' ? rightYAxisUnit ?? unit : unit;
        return ticks.map((tick, index) => {
          const y = metricAxisY(tick, domain, scale);
          return <span key={`${axis}-${String(index)}`} className={`metric-chart-axis-label text-xs text-secondary numeric-tabular ${axis === 'left' ? 'text-right ' : ''}metric-chart-axis-label--${axis}`} style={{ top: `${String((y / 300) * 100)}%` }}>{formatTick(tick, tickUnit, fmtr)}</span>;
        });
      })}
      <div className="metric-chart-time-axis">
        {timeTicks.map(({ x, timestamp }, index) => <span key={String(index)} className="metric-chart-axis-label text-xs text-secondary numeric-tabular metric-chart-axis-label--time" style={{ left: `${String((x / 1000) * 100)}%`, transform: index === 0 ? 'none' : index === timeTicks.length - 1 ? 'translateX(-100%)' : 'translateX(-50%)' }}>{formatTimeTick(timestamp)}</span>)}
      </div>
    </>;
  }, [visibleData, timeDomain, chartWindow, plot, fmtr, rightYAxisUnit, unit]);
  const legend = useMemo(() => lines.length > 1 && (
    <ul className="metric-chart-legend flex flex-wrap gap-sm m-0 p-0">
      {lines.map(line => {
        const isHidden = hiddenSeries.has(line.dataKey);
        return (
          <li key={line.dataKey}>
            <Button
              type="button" variant="ghost" size="sm" density="compact" shape="pill"
              icon={<span className="metric-chart-legend__swatch" style={{ background: line.color }} aria-hidden="true" />}
              aria-pressed={!isHidden}
              onClick={() => { toggleSeries(line.dataKey); }}
            >{line.name}</Button>
          </li>
        );
      })}
    </ul>
  ), [lines, hiddenSeries, toggleSeries]);
  const sampleValues = selectedSample && (showSampleDetails || selectedIndexInWindow >= 0)
    ? plot.series.map(({ line }) => {
        const value = selectedSample[line.dataKey];
        const domain = valueDomains?.[line.dataKey];
        if (typeof value !== 'number' || !Number.isFinite(value)
            || (domain && (value < domain[0] || value > domain[1]))) return null;
        const format = line.valueFormatter
          ?? (line.yAxisId === 'right' && rightYAxisUnit ? defaultValueFormatter(rightYAxisUnit) : fmtr);
        return <span key={line.dataKey}><strong>{line.name}</strong> {format(value)}</span>;
      })
    : null;
  const summary = chartSamples.length === 0
    ? `No ${seriesLabel ?? 'metric'} samples are available in the selected time range${invalidObservationCount ? `; ${String(invalidObservationCount)} invalid or future observations omitted` : ''}.`
    : `${seriesLabel ?? 'Metric'} chart showing ${String(visibleData.length)} of ${String(chartSamples.length)} dated samples${invalidObservationCount ? `; ${String(invalidObservationCount)} invalid or future observations omitted` : ''}.`;
  const hasRangeNote = status !== 'loading'
    && (visibleData.length !== chartSamples.length || invalidObservationCount > 0);
  const rangeNote = [
    visibleData.length !== chartSamples.length ? `${String(visibleData.length)} of ${String(chartSamples.length)} samples` : undefined,
    invalidObservationCount > 0 ? `${String(invalidObservationCount)} invalid/future omitted` : undefined,
  ].filter(Boolean).join(' · ');

  return (
    <div className={`metric-chart ${className ?? ''}`} style={{ width: '100%', ...(style ?? {}) }} aria-busy={status === 'loading'}>
      <div
        className="metric-chart-range-caption text-xs text-muted mb-sm numeric-tabular"
        role={hasRangeNote ? 'status' : undefined}
        aria-live={hasRangeNote ? 'polite' : undefined}
        aria-hidden={!hasRangeNote || undefined}
        data-testid="metric-chart-visible-range"
      >
        {rangeNote}
      </div>
      <p className="rcl-visually-hidden" data-testid="metric-chart-summary" aria-hidden={status === 'loading' || undefined}>{summary}</p>
      {status === 'loading' ? (
        loadingIndicatorVisible
          ? <ChartSkeleton height={height} />
          : <div className="chart-placeholder chart-placeholder--reserved" style={{ height }} aria-hidden="true" />
      ) : visibleData.length > 0 ? (
        <>
          <div
            className="metric-chart-plot min-w-0"
            data-right-axis={plot.axisModels.some(model => model.axis === 'right')}
            role="img"
            aria-label={ariaLabel ?? `${seriesLabel ?? 'Metric'} history chart`}
            aria-description={visibleData.length > 1 ? `${summary} Use the sample slider to inspect exact values.` : summary}
            onPointerMove={inspectAtPointer}
            onClick={inspectAtPointer}
            onPointerLeave={event => {
              if (event.pointerType === 'mouse' && selection?.source === 'pointer') setSelection(undefined);
            }}
            style={{ height }}
          >
            <svg className="metric-chart-plot__drawing" viewBox="0 0 1000 300" preserveAspectRatio="none" aria-hidden="true">
            {selectedX !== undefined && <line data-testid="metric-sample-cursor" x1={selectedX} x2={selectedX} y1="12" y2="272" className="metric-chart-cursor" />}
            {traces}
            {selectedMarkers.map(({ line, position }) => (
              <circle key={`selected-${line.dataKey}`} data-testid={`metric-series-selected-${line.dataKey}`} cx={position.x} cy={position.y} r="5" fill={line.color} stroke="var(--color-surface)" strokeWidth="2" vectorEffect="non-scaling-stroke" />
            ))}
            </svg>
            {selection?.source === 'pointer' && selectedIndexInWindow >= 0 && selectedSample && (
              <div className="metric-chart-pointer-readout" data-side={(selectedX ?? 0) > 500 ? 'left' : 'right'} aria-hidden="true">
                <time dateTime={selectedSample.timestamp}>{formatTimeLabel(selectedSample.timestamp)}</time>
                {sampleValues}
              </div>
            )}
            {labels}
          </div>
          {legend}
        </>
      ) : status === 'error' ? (
        <ChartErrorState height={height} seriesLabel={seriesLabel} />
      ) : (
        <ChartEmptyState height={height} seriesLabel={seriesLabel} />
      )}
      {selectedSample && status !== 'loading' && (
        <div className="metric-chart-sample-navigator flex-col-gap-sm" aria-label={`${seriesLabel ?? 'Metric'} sample inspection`}>
          {showSampleDetails && <div className="metric-chart-sample-navigator__details flex flex-wrap items-center gap-sm" aria-live="polite">
            <div className="metric-chart-sample-navigator__position text-xs text-secondary">Sample {selectedIndex + 1} of {visibleData.length}</div>
            <time className="metric-chart-sample-navigator__time min-w-0 numeric-tabular" dateTime={selectedSample.timestamp}>
              {formatTimeLabel(selectedSample.timestamp)}
            </time>
            <div className="metric-chart-sample-navigator__values flex flex-wrap gap-sm text-xs text-secondary">
              {sampleValues}
            </div>
            {selectedHasInvalidValue && <div className="metric-chart-sample-navigator__invalid text-warning" role="status">Invalid sample omitted from the chart</div>}
          </div>}
          {visibleData.length > 1 && (
            <Slider
              className="metric-chart-sample-navigator__slider min-w-0"
              value={selectedIndex}
              min={0}
              max={visibleData.length - 1}
              step={1}
              showValue="inline"
              formatValue={index => formatTimeLabel(visibleData[Math.round(index)]?.timestamp ?? selectedSample.timestamp)}
              aria-label={`Select ${seriesLabel ?? 'metric'} sample`}
              testId="metric-chart-sample-slider"
              onChange={selectSample}
            />
          )}
        </div>
      )}
    </div>
  );
};
