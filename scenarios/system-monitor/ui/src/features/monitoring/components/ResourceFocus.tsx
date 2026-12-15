import { nearestMetricSample } from '../../metrics/metricLinePlotModel';
import { memo, useMemo, useState, type PointerEvent } from 'react';
import { ChevronRight, Cpu, Gpu, HardDrive, MemoryStick, Network, TriangleAlert } from 'lucide-react';
import { useTheme } from '../../../shared/theme/ThemeProvider';
import { SignalDial } from './SignalDial';
import { getAlertInspectTarget, isAlertRevalidated, rankActiveAlerts } from '../../../shared/utils/alertRouting';
import type { Alert, CardType, MetricHistory, MetricsResponse } from '../../../types';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { resolveMetricCardMeasurement } from '../../metrics/metricCardModel';
import { measuredUnitEvidenceIssue, measuredValueInUnit } from '../../metrics/metricEvidence';
import { warningBoundary, type AlertFeed } from '../serverAlerts';
import { TrendLine, Sparkline } from './TrendLine';
import { trendSegments, type Segments } from './trendSegments';
import './ResourceFocus.css';

const resources = [
  { type: 'cpu', label: 'CPU', Icon: Cpu },
  { type: 'memory', label: 'Memory', Icon: MemoryStick },
  { type: 'gpu', label: 'GPU', Icon: Gpu },
  { type: 'disk', label: 'Disk', Icon: HardDrive },
  { type: 'network', label: 'Network', Icon: Network },
] as const;

function measurement(type: CardType, metrics: MetricsResponse | null, now: number) {
  if (type !== 'disk' && type !== 'network') {
    return resolveMetricCardMeasurement({ type, metric: metrics?.[type], nowMs: now });
  }
  // The detail cards track I/O and connection counts. This strip tracks capacity and ingress.
  const metric = type === 'disk' ? metrics?.disk : metrics?.networkBandwidthIn;
  const units = type === 'disk' ? 'percent' : 'Mbps';
  const value = measuredValueInUnit(metric, units, now);
  if (value !== undefined && value >= 0 && (type !== 'disk' || value <= 100)) return { resolvedValue: value };
  const state = metric?.state;
  return { resolvedValue: null, reason: measuredUnitEvidenceIssue(metric, units, now)
    ?? (state?.case && state.case !== 'measured' ? state.value : 'No valid reading available') };
}

const format = (value: number) => value > 0 && value < .1 ? '<0.1' : String(Number(value.toFixed(1)));
const clock = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });

// A moving cursor should not rebuild the SVG paths for a day of samples.
const ContourPlot = memo(TrendLine);
const Preview = memo(Sparkline);
const sampleClock = new Intl.DateTimeFormat([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hourCycle: 'h23' });

function UsageTrend({ segments, start, end, max, units, loading, threshold }: {
  segments: Segments; start: number; end: number; max: number; units: string; loading: boolean; threshold?: number;
}) {
  const { samples, positions, summary, times } = useMemo(() => {
    // Preserve line breaks in the plot. Only the inspector needs chronological order.
    const samples = segments.flat().sort((a, b) => a.x - b.x);
    const positions = samples.map(point => point.x);
    let low = Infinity;
    let high = -Infinity;
    for (const point of samples) {
      const value = (100 - point.y) * max / 100;
      low = Math.min(low, value);
      high = Math.max(high, value);
    }
    const times = samples.length ? [0, .25, .5, .75, 1].map(f => clock.format(start + f * (end - start))) : [];
    const summary = `${String(samples.length)} samples from ${times[0] ?? ''} to ${times[4] ?? ''}, low ${format(low)}${units}, high ${format(high)}${units}`;
    return { samples, positions, summary, times };
  }, [segments, start, end, max, units]);
  // Keep a keyboard or touch selection anchored to the reading as the window rolls.
  const [selectedAt, selectAt] = useState<number>();
  const target = selectedAt === undefined ? -1 : nearestMetricSample(positions, 600 * (selectedAt - start) / (end - start));
  const timestamp = (x: number) => Math.round(start + x / 600 * (end - start));
  const candidate = samples[target];
  const active = candidate && timestamp(candidate.x) === selectedAt ? candidate : undefined;
  const cursor = active ? target : undefined;
  const setCursor = (index?: number) => {
    const point = index === undefined ? undefined : samples[index];
    selectAt(point ? timestamp(point.x) : undefined);
  };
  const latest = samples.at(-1);
  if (!latest) {
    return <p className="focus-empty">{loading ? 'Loading history…' : 'No verified history for this window'}</p>;
  }
  const reading = active ?? latest;
  const description = sampleClock.format(timestamp(reading.x)) + ' · ' + format((100 - reading.y) * max / 100) + units;
  const inspect = (event: PointerEvent<HTMLDivElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    if (!rect.width) return;
    const x = (event.clientX - rect.left) * 600 / rect.width;
    const index = nearestMetricSample(positions, x);
    if (index >= 0) setCursor(index);
  };
  return <div className="focus-chart">
    <div className="focus-axis"><span>{format(max)}</span><span>{format(max / 2)}</span><span>0</span></div>
    <div className="focus-plot" role="slider" tabIndex={0} aria-label="Inspect history samples" aria-description={summary}
      aria-valuemin={0} aria-valuemax={samples.length - 1} aria-valuenow={active ? cursor : samples.length - 1}
      aria-valuetext={description}
      onBlur={() => { setCursor(undefined); }} onPointerLeave={event => { if (event.pointerType !== 'touch') setCursor(undefined); }}
      onKeyDown={event => {
        const current = cursor ?? samples.length - 1;
        if (event.key === 'Home') setCursor(0);
        else if (event.key === 'End') setCursor(samples.length - 1);
        else if (event.key === 'ArrowLeft' || event.key === 'ArrowDown') setCursor(Math.max(0, current - 1));
        else if (event.key === 'ArrowRight' || event.key === 'ArrowUp') setCursor(Math.min(samples.length - 1, current + 1));
        else if (event.key === 'Escape') setCursor(undefined);
        else return;
        event.preventDefault();
      }}
      onPointerDown={inspect} onPointerMove={inspect}>
      <ContourPlot segments={segments} summary={summary} threshold={threshold} contours />
      {active && <div className="focus-cursor" style={{ left: String(active.x / 6) + '%' }}>
        <i aria-hidden="true" style={{ top: String(active.y) + '%' }} />
        <span aria-hidden="true" data-side={active.x > 300 ? 'left' : 'right'} data-edge={active.y < 50 ? 'bottom' : 'top'}>{description}</span>
      </div>}
    </div>
    <div className="focus-time">{times.map((time, index) => <span key={index}>{time}</span>)}</div>
  </div>;
}

export function ResourceFocus({ alerts = [], feed, metrics, history, frozen, loading, failed, onOpenDetail }: {
  alerts?: readonly Alert[]; feed: AlertFeed; metrics: MetricsResponse | null; history: MetricHistory | null; frozen: boolean; loading: boolean; failed: boolean;
  onOpenDetail?: (type: CardType) => void;
}) {
  const { motionEnabled } = useTheme();
  const { range } = useTimeRange();
  const [pinned, select] = useState<CardType>();
  const series = !failed && history?.windowSeconds === range.seconds ? history : null;
  const start = Date.parse(series?.windowStart ?? '');
  const end = Date.parse(series?.windowEnd ?? '');
  const now = Date.now();
  // Live cards update independently of retained history. Changing the current
  // rate must not rescale or rebuild yesterday's inbound traffic.
  const trends = useMemo(() => resources.map(resource => {
    const { type } = resource;
    const points = series?.[type === 'disk' ? 'diskUsage' : type === 'network' ? 'networkBandwidthIn' : type] ?? [];
    const max = type === 'network' ? Math.ceil(points.reduce((peak, p) => {
      const at = Date.parse(p.timestamp);
      return Number.isFinite(p.value) && at >= start && at <= end ? Math.max(peak, p.value) : peak;
    }, 1)) : 100;
    const segments = trendSegments(points, start, end, series?.sampleIntervalSeconds ?? 0, max);
    return { ...resource, segments, max, units: type === 'network' ? 'Mbps' : '%' };
  }), [series, start, end]);
  const readings = trends.map(resource => {
    const { type } = resource;
    const { resolvedValue: value, reason } = measurement(type, metrics, now);
    const threshold = frozen || type === 'disk' || type === 'network' ? undefined : warningBoundary(feed, type, now);
    const elevated = threshold !== undefined && value !== null && value >= threshold;
    return { ...resource, value, reason, threshold, elevated };
  });
  const priority = frozen ? undefined : rankActiveAlerts(alerts)
    .filter(alert => isAlertRevalidated(feed, alert.category, now))
    .map(alert => getAlertInspectTarget(alert.category))
    .find(target => readings.some(item => item.type === target && item.value !== null));
  const selected = readings.find(item => item.type === pinned)
    ?? readings.find(item => item.type === priority) ?? readings.find(item => item.elevated)
    ?? readings.find(item => item.value !== null) ?? readings[0];
  if (!selected) return null;
  const { type, label, value, units, threshold, elevated, max, segments } = selected;
  const percent = value === null || type === 'network' ? undefined : value;
  const caption = type === 'network' ? 'Inbound traffic' : label + ' history';
  return <section data-elevated={elevated} aria-label="Resource usage" className="resource-focus" data-resource={type}>
    <div role="group" aria-label="Choose resource" className="focus-picker">
      {readings.map(item => <button key={item.type} type="button" data-resource={item.type} data-elevated={item.elevated}
        aria-pressed={type === item.type} onClick={() => { select(item.type); }}>
        <span className="focus-name"><item.Icon aria-hidden="true" size={17} />{item.label}
          <small>{item.value === null ? 'Unavailable' : frozen ? 'Last reading' : item.elevated ? 'High'
            : item.threshold !== undefined ? 'Below warning' : item.type === 'network' ? 'Inbound' : ''}</small>
        </span>
        <span className="focus-value"><b>{item.value === null ? '—' : format(item.value)}{item.value !== null && <em>{item.units}</em>}</b>
          <Preview segments={item.segments} />
        </span>
        {item.type !== 'network' && <span className="focus-rail" aria-hidden="true">
          {item.value !== null && <i style={{ width: String(item.value) + '%' }} />}
          {item.threshold !== undefined && <i className="focus-limit" style={{ left: String(item.threshold) + '%' }} />}
        </span>}
      </button>)}
    </div>
    {onOpenDetail && <button type="button" className="focus-details" onClick={() => { onOpenDetail(type); }}>
      {elevated && <TriangleAlert size={15} aria-hidden="true" />}
      {elevated && value !== null ? label + ' high · ' + format(value) + units : label + ' details'}
      <ChevronRight size={14} aria-hidden="true" />
    </button>}
    <div className="focus-instrument">
      <SignalDial percent={percent} threshold={threshold} elevated={elevated} animated={motionEnabled && !frozen}>
        <span>{label}{elevated && ' · High'}</span>
          <strong>{value === null ? '—' : format(value)}{percent !== undefined && <em>%</em>}</strong>
          <small>{value === null ? 'Unavailable' : frozen ? 'Last reading' : elevated ? 'At warning level' :
            type === 'network' ? 'Inbound' : 'Usage'}{type === 'network' && ' · Mbps'}</small>
      </SignalDial>
      <div className="focus-history">
        <div className="focus-heading"><h3>{caption}{type === 'network' && ' (Mbps)'}</h3>
          {threshold !== undefined && <span>Warning at {threshold}%</span>}</div>
        {value === null && selected.reason && <small>{selected.reason}</small>}
        <UsageTrend key={type + range.key} threshold={threshold} segments={segments} start={start} end={end} max={max} units={units} loading={loading} />
      </div>
    </div>
  </section>;
}
