import { createContext, useContext, useState, useMemo, useCallback } from 'react';
import type { ReactNode, CSSProperties } from 'react';
import { ArrowLeft, ChevronDown, ChevronLeft, ChevronRight, ZoomIn, ZoomOut } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { Card } from '@vrooli/react-component-library/Card/1';
import { PageHeader } from '@vrooli/react-component-library/PageHeader/2';
import { Slider } from '@vrooli/react-component-library/Slider/1';
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import { datedChartSamples } from '../metricLineChartModel';
import type { MetricChartPoint, MetricHistoryChartStatus } from '../metricLineChartModel';
import { buildMetricLinePath, metricAxisTicks, metricAxisY, metricChartPointPosition, metricChartTimePosition, metricChartTimeTicks, nearestMetricSample, resolveMetricAxisDomain } from '../metricLinePlotModel';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import { deriveChartTimeBounds, panChartTimeWindow, resolveChartTimeWindow, zoomChartTimeWindow, type ChartTimeBounds, type ChartTimeWindow, type ChartTimeWindowState } from '../chartTimeWindowModel';
import { formatTimeLabel, formatChartTime } from '../../../shared/utils/formatters';
import './MetricDetailPhone.css';
import './MetricDetailViews.css';

// ── Interfaces ──────────────────────────────────────────────────────────────

export interface MetricDetailLayoutProps {
  layoutId: string;
  title: string;
  icon: ReactNode;
  headline: string;
  subhead?: string;
  onBack: () => void;
  children: ReactNode;
  /** Route-owned histories drive one shared time window without inspecting chart elements. */
  chartSeries: readonly (readonly MetricChartPoint[])[];
  historyStatus: MetricHistoryChartStatus;
}

export interface DetailSectionProps {
  id: string;
  title: string;
  /** Keep recovery or other time-critical evidence visible on initial entry. */
  initiallyOpen?: boolean;
  children: ReactNode;
}

const PhoneDetailContext = createContext(false);

export function DetailSection({ id, title, initiallyOpen = false, children }: DetailSectionProps) {
  const phone = useContext(PhoneDetailContext);
  return (
    <section
      data-detail-section={id}
      data-testid={`detail-section-${id}`}
      data-detail-title={title}
      className={`detail-layout-section min-w-0${phone ? ' metric-detail-phone-section' : ''}`}
      aria-label={title}
      tabIndex={-1}
    >
      <DetailDisclosure title={title} initiallyOpen={initiallyOpen}>{children}</DetailDisclosure>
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
  return (
    <PageHeader
      testId={`metric-detail-heading-${layoutId}`}
      title={title}
      titleTestId={`system-monitor-${layoutId}`}
      leading={icon}
      eyebrow={(
        <Button type="button" variant="ghost" size="sm" shape="square" icon={<ArrowLeft size={15} />} onClick={onBack}>
          Back to overview
        </Button>
      )}
      description={(
        <>
          <span data-metric-detail-headline="">{headline}</span>
          {subhead ? <span data-metric-detail-context="">{subhead}</span> : null}
        </>
      )}
      level={1}
      density="compact"
    />
  );
}

function DetailDisclosure({
  title,
  children,
  initiallyOpen,
}: {
  title: string;
  children: ReactNode;
  initiallyOpen: boolean;
}) {
  const [hasOpened, setHasOpened] = useState(initiallyOpen);
  return (
    <details open={initiallyOpen} onToggle={event => { if (event.currentTarget.open) setHasOpened(true); }}>
      <summary className="metric-detail-section__summary flex-row-between gap-md text-sm text-bright">
        <span>{title}</span>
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
  const format = (time: number) => new Date(time).toLocaleString([], { dateStyle: 'short', timeStyle: 'medium' });
  return (
    <Card className="metric-chart-window flex-row-between flex-wrap gap-sm" padding="compact" data-testid="metric-chart-window-controls" role="group" aria-label="Shared chart time window">
      <div className="metric-chart-window__range flex flex-wrap gap-xs text-xs text-secondary" role="status" aria-live="polite" aria-label="Visible history window">
        <time dateTime={new Date(window.start).toISOString()}>{format(window.start)}</time><span aria-hidden="true">–</span><time dateTime={new Date(window.end).toISOString()}>{format(window.end)}</time>
      </div>
      <div className="metric-chart-window__actions flex items-center gap-xs">
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ZoomIn size={16} />} aria-label="Zoom all charts in" onClick={() => { onChange(zoomChartTimeWindow(window, bounds, 'in')); }} disabled={window.end - window.start <= 1_000}><span className="rcl-visually-hidden">Zoom all charts in</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ZoomOut size={16} />} aria-label="Zoom all charts out" onClick={() => { onChange(zoomChartTimeWindow(window, bounds, 'out')); }} disabled={full}><span className="rcl-visually-hidden">Zoom all charts out</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ChevronLeft size={16} />} aria-label="Pan all charts earlier" onClick={() => { onChange(panChartTimeWindow(window, bounds, -1)); }} disabled={window.start <= bounds.start}><span className="rcl-visually-hidden">Pan all charts earlier</span></Button>
        <Button type="button" variant="ghost" size="icon" shape="square" icon={<ChevronRight size={16} />} aria-label="Pan all charts later" onClick={() => { onChange(panChartTimeWindow(window, bounds, 1)); }} disabled={window.end >= bounds.end}><span className="rcl-visually-hidden">Pan all charts later</span></Button>
        <Button type="button" variant="ghost" size="sm" density="compact" shape="square" aria-label="Reset all chart windows" onClick={() => { onChange(bounds); }} disabled={full}>Reset</Button>
      </div>
    </Card>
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
        <div className={`metric-detail-layout min-w-0 metric-detail-layout--${phone ? 'phone' : 'desktop'}${phone ? '' : ' flex-col-gap-lg'}`} data-testid={`metric-detail-layout-${phone ? 'phone' : 'desktop'}`}>
          <MetricDetailPageHeader {...{ layoutId, title, icon, headline, subhead, onBack }} />
          <MetricChartWindowControls bounds={bounds} window={visibleWindow} onChange={commitWindow} loading={historyStatus === 'loading'} />
        <div className={`detail-layout-content min-w-0 flex-col-gap-md${phone ? ' metric-detail-phone-sections' : ''}`}>
            {children}
          </div>
        </div>
      </PhoneDetailContext.Provider>
    </ChartTimeWindowContext.Provider>
  );
};

// ── Private Helpers ─────────────────────────────────────────────────────────

const defaultValueFormatter = (unit?: string) => (value: number) => {
  if (!Number.isFinite(value)) {
    return '—';
  }
  const formatted = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 }).format(value);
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
  height = 320,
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
  const loadingIndicatorVisible = usePendingIndicator(status === 'loading', LOADING_INDICATOR_DELAY_MS);
  const { points: chartSamples, invalidCount: invalidObservationCount } = useMemo(
    () => datedChartSamples(data, Date.now()),
    [data]
  );
  const [hiddenSeries, setHiddenSeries] = useState<Set<string>>(new Set());
  const chartWindow = useContext(ChartTimeWindowContext);
  const [selection, setSelection] = useState<MetricSampleSelection>();
  const visibleData = useMemo(() => chartWindow
    ? chartSamples.filter(point => {
        const time = Date.parse(point.timestamp);
        return time >= chartWindow.start && time <= chartWindow.end;
      })
    : chartSamples, [chartSamples, chartWindow]);
  const selectedIndexInWindow = selection === undefined
    ? -1
    : visibleData.findIndex(point => point.timestamp === selection.timestamp);
  const selectedIndex = selectedIndexInWindow >= 0 ? selectedIndexInWindow : visibleData.length - 1;
  const selectedSample = selectedIndex >= 0 ? visibleData[selectedIndex] : undefined;
  const showSampleDetails = (selection?.source === 'slider' && selectedIndexInWindow >= 0) || visibleData.length === 1;
  const selectedHasInvalidValue = Boolean(selectedSample && lines.some(line => {
    const value = selectedSample[line.dataKey];
    if (value === undefined || value === null) return false;
    const domain = valueDomains?.[line.dataKey];
    return typeof value !== 'number' || !Number.isFinite(value)
      || Boolean(domain && (value < domain[0] || value > domain[1]));
  }));

  const selectSample = (index: number) => {
    const timestamp = visibleData[index]?.timestamp;
    if (timestamp) setSelection({ timestamp, source: 'slider' });
  };
  const inspectAtPointer = (event: { clientX: number; currentTarget: HTMLDivElement }) => {
    if (visibleData.length < 2) return;
    const bounds = event.currentTarget.querySelector('.metric-chart-plot__drawing')?.getBoundingClientRect();
    if (!bounds?.width) return;
    const first = chartWindow?.start ?? Date.parse(visibleData[0]?.timestamp ?? '');
    const last = chartWindow?.end ?? Date.parse(visibleData.at(-1)?.timestamp ?? '');
    const fraction = Math.max(0, Math.min(1, (event.clientX - bounds.left) / bounds.width));
    const sample = nearestMetricSample(visibleData, first + (last - first) * fraction);
    if (!sample) return;
    setSelection(current => current?.timestamp === sample.timestamp
      ? current
      : { timestamp: sample.timestamp, source: 'pointer' });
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

  const fmtr = valueFormatter ?? defaultValueFormatter(unit);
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
      const onlyPoint = visibleData.length === 1 ? visibleData[0] : undefined;
      return [{
        line,
        path: buildMetricLinePath(visibleData, line, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], chartWindow ?? undefined),
        marker: onlyPoint
          ? metricChartPointPosition(visibleData, onlyPoint, line.dataKey, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], chartWindow ?? undefined)
          : undefined,
      }];
    });
    return { axisModels, series };
  }, [visibleData, lines, hiddenSeries, yDomain, rightYAxisDomain, yAxisScale, valueDomains, chartWindow]);
  const selectedX = selection && selectedSample?.timestamp === selection.timestamp
    ? metricChartTimePosition(visibleData, selectedSample.timestamp, chartWindow ?? undefined)
    : undefined;
  const selectedMarkers = selectedX === undefined || !selectedSample ? [] : lines.flatMap(line => {
    if (hiddenSeries.has(line.dataKey)) return [];
    const axisModel = plot.axisModels.find(model => model.axis === (line.yAxisId ?? 'left'));
    if (!axisModel) return [];
    const position = metricChartPointPosition(visibleData, selectedSample, line.dataKey, axisModel.domain, axisModel.scale, valueDomains?.[line.dataKey], chartWindow ?? undefined);
    return position ? [{ line, position }] : [];
  });
  const timeTicks = useMemo(
    () => metricChartTimeTicks(visibleData, chartWindow ? 5 : Math.min(5, visibleData.length), chartWindow ?? undefined),
    [visibleData, chartWindow],
  );
  const firstVisibleTime = chartWindow?.start ?? Date.parse(visibleData[0]?.timestamp ?? '');
  const lastVisibleTime = chartWindow?.end ?? Date.parse(visibleData.at(-1)?.timestamp ?? '');
  const formatTimeTick = (timestamp: string) => Number.isFinite(firstVisibleTime) && Number.isFinite(lastVisibleTime) && lastVisibleTime - firstVisibleTime < 60_000
    ? formatTimeLabel(timestamp)
    : formatChartTime(timestamp, chartWindow ? new Date(chartWindow.start).toISOString() : visibleData[0]?.timestamp);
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
    <div className={className} style={{ width: '100%', ...(style ?? {}) }} aria-busy={status === 'loading'}>
      <div
        className="metric-chart-range-caption text-xs text-muted mb-sm numeric-tabular"
        role={hasRangeNote ? 'status' : undefined}
        aria-live={hasRangeNote ? 'polite' : undefined}
        aria-hidden={!hasRangeNote || undefined}
        data-testid="metric-chart-visible-range"
      >
        {rangeNote}
      </div>
      {selectedSample && status !== 'loading' && (
        <div className="metric-chart-sample-navigator flex-col-gap-sm" aria-label={`${seriesLabel ?? 'Metric'} sample inspection`}>
          {showSampleDetails && <div className="metric-chart-sample-navigator__details flex flex-wrap items-center gap-sm" aria-live="polite">
            <div className="metric-chart-sample-navigator__position text-xs text-secondary">Sample {selectedIndex + 1} of {visibleData.length}</div>
            <time className="metric-chart-sample-navigator__time min-w-0 numeric-tabular" dateTime={selectedSample.timestamp}>
              {formatTimeLabel(selectedSample.timestamp)}
            </time>
            <div className="metric-chart-sample-navigator__values flex flex-wrap gap-sm text-xs text-secondary">
              {lines.filter(line => !hiddenSeries.has(line.dataKey)).map(line => {
                const value = selectedSample[line.dataKey];
                const domain = valueDomains?.[line.dataKey];
                const formatLineValue = line.valueFormatter
                  ?? (line.yAxisId === 'right' && rightYAxisUnit ? defaultValueFormatter(rightYAxisUnit) : fmtr);
                return typeof value === 'number' && Number.isFinite(value)
                  && (!domain || (value >= domain[0] && value <= domain[1]))
                  ? <span key={line.dataKey}><strong>{line.name}</strong> {formatLineValue(value)}</span>
                  : null;
              })}
            </div>
            {selectedHasInvalidValue && <div className="metric-chart-sample-navigator__invalid text-warning" role="status">Invalid sample omitted from the chart</div>}
          </div>}
          {chartSamples.length > 1 && (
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
      <p className="rcl-visually-hidden" data-testid="metric-chart-summary" aria-hidden={status === 'loading' || undefined}>{summary}</p>
      {status === 'loading' ? (
        loadingIndicatorVisible
          ? <ChartSkeleton height={height} />
          : <div className="chart-placeholder chart-placeholder--reserved" style={{ height }} aria-hidden="true" />
      ) : visibleData.length > 0 ? (
        <>
          <div className="metric-chart-plot min-w-0" role="img" aria-label={ariaLabel ?? `${seriesLabel ?? 'Metric'} history chart`} aria-description={`${summary} Use the sample slider to inspect exact values.`} onPointerMove={inspectAtPointer} onClick={inspectAtPointer} style={{ height }}>
            <svg className="metric-chart-plot__drawing" viewBox="0 0 1000 300" preserveAspectRatio="none" aria-hidden="true">
            {selectedX !== undefined && <line data-testid="metric-sample-cursor" x1={selectedX} x2={selectedX} y1="12" y2="272" className="metric-chart-cursor" />}
            {plot.axisModels.map(({ axis, domain, scale, ticks }) => (
              <g key={axis} data-testid={`metric-axis-${axis}`} data-scale={scale} data-domain={JSON.stringify(domain)}>
                {ticks.map((tick, index) => {
                  const y = metricAxisY(tick, domain, scale);
                  return <line key={index} x1="0" x2="1000" y1={y} y2={y} className="metric-chart-gridline" />;
                })}
              </g>
            ))}
            {plot.series.map(({ line, path, marker }) => (
              <g key={line.dataKey}>
                <path data-testid={`metric-series-${line.dataKey}`} d={path} fill="none" stroke={line.color} strokeWidth={line.strokeWidth ?? 2} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" />
                {marker && <circle data-testid={`metric-series-marker-${line.dataKey}`} cx={marker.x} cy={marker.y} r="3" fill={line.color} vectorEffect="non-scaling-stroke" />}
              </g>
            ))}
            {selectedMarkers.map(({ line, position }) => (
              <circle key={`selected-${line.dataKey}`} data-testid={`metric-series-selected-${line.dataKey}`} cx={position.x} cy={position.y} r="5" fill={line.color} stroke="var(--color-surface)" strokeWidth="2" vectorEffect="non-scaling-stroke" />
            ))}
            </svg>
            {selection?.source === 'pointer' && selectedSample && (
              <div className="metric-chart-pointer-readout" aria-hidden="true">
                <time dateTime={selectedSample.timestamp}>{formatTimeTick(selectedSample.timestamp)}</time>
                {lines.filter(line => !hiddenSeries.has(line.dataKey)).map(line => {
                  const value = selectedSample[line.dataKey];
                  const domain = valueDomains?.[line.dataKey];
                  const formatLineValue = line.valueFormatter
                    ?? (line.yAxisId === 'right' && rightYAxisUnit ? defaultValueFormatter(rightYAxisUnit) : fmtr);
                  return typeof value === 'number' && Number.isFinite(value)
                    && (!domain || (value >= domain[0] && value <= domain[1]))
                    ? <span key={line.dataKey}><strong>{line.name}</strong> {formatLineValue(value)}</span>
                    : null;
                })}
              </div>
            )}
            {plot.axisModels.map(({ axis, domain, scale, ticks }) => {
              const formatter = axis === 'right' && rightYAxisUnit ? defaultValueFormatter(rightYAxisUnit) : fmtr;
              return ticks.map((tick, index) => {
                const y = metricAxisY(tick, domain, scale);
                return <span key={`${axis}-${String(index)}`} className={`metric-chart-axis-label text-xs text-secondary numeric-tabular ${axis === 'left' ? 'text-right ' : ''}metric-chart-axis-label--${axis}`} style={{ top: `${String((y / 300) * 100)}%` }}>{formatter(tick)}</span>;
              });
            })}
            <div className="metric-chart-time-axis">
              {timeTicks.map(({ x, timestamp }, index) => <span key={String(index)} className="metric-chart-axis-label text-xs text-secondary numeric-tabular metric-chart-axis-label--time" style={{ left: `${String((x / 1000) * 100)}%`, transform: index === 0 ? 'translateY(-100%)' : index === timeTicks.length - 1 ? 'translate(-100%, -100%)' : 'translate(-50%, -100%)' }}>{formatTimeTick(timestamp)}</span>)}
            </div>
          </div>
          <ul className="metric-chart-legend flex flex-wrap justify-center gap-md m-0 p-0">
            {lines.map(line => {
              const isHidden = hiddenSeries.has(line.dataKey);
              return <li key={line.dataKey}><Button type="button" variant="ghost" size="sm" density="compact" shape="pill" icon={<span className="metric-chart-legend__swatch" style={{ background: line.color }} aria-hidden="true" />} aria-pressed={!isHidden} onClick={() => { toggleSeries(line.dataKey); }}><span>{line.name}</span></Button></li>;
            })}
          </ul>
        </>
      ) : status === 'error' ? (
        <ChartErrorState height={height} seriesLabel={seriesLabel} />
      ) : (
        <ChartEmptyState height={height} seriesLabel={seriesLabel} />
      )}
    </div>
  );
};
