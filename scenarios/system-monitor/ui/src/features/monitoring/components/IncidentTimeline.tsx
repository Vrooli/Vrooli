import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { ChartDataPoint, Investigation, MetricHistory } from '../../../types';
import { InvestigationStatus } from '../../../types';
import { statusEnumToString } from '../../../shared/api/proto-converters';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import './IncidentTimeline.css';
import { ActionButton } from '../../../shared/components/ActionButton';
import { StatusBadge } from '@vrooli/react-component-library/StatusBadge/1';
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1';
import { MetricSourceFailureNotice } from '../../metrics/components/MetricSourceFailureNotice';
import { formatCompactAge } from '../../../shared/utils/formatters';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';

const ReportBody = lazy(() => import('../../../shared/report/ReportBody').then(module => ({ default: module.ReportBody })));


const SEVERITY_LABEL: Record<TimelineEntry['severity'], string> = {
  critical: 'Critical',
  warning: 'Warning',
  info: 'Info',
};

/** Turn the proto enum into prose: `in_progress` -> `in progress`. */
function investigationStatusLabel(status: InvestigationStatus): string {
  return statusEnumToString(status).replace(/_/g, ' ');
}

export interface TimelineEntry {
  id: string;
  at: string | null;
  severity: 'critical' | 'warning' | 'info';
  source: 'metrics' | 'investigation';
  title: string;
  detail: string;
  value?: number;
}

interface TimeWindow { startMs: number; endMs: number }

function inspectedWindow(history: MetricHistory | null, requestedSeconds: number): TimeWindow {
  const now = Date.now();
  const start = history?.windowStart ? Date.parse(history.windowStart) : Number.NaN;
  const end = history?.windowEnd ? Date.parse(history.windowEnd) : Number.NaN;
  if (Number.isFinite(start) && Number.isFinite(end) && start <= end && end <= now) {
    return { startMs: start, endMs: end };
  }
  const windowSeconds = history?.windowSeconds;
  const duration = typeof windowSeconds === 'number' && Number.isFinite(windowSeconds) && windowSeconds > 0
    ? windowSeconds
    : requestedSeconds;
  return { startMs: now - Math.max(1, duration) * 1000, endMs: now };
}

function investigationTime(investigation: Investigation): string | null {
  if (!investigation.startTime) return null;
  try {
    const date = timestampDate(investigation.startTime);
    return Number.isFinite(date.getTime()) && date.getTime() <= Date.now() ? date.toISOString() : null;
  } catch {
    return null;
  }
}

interface IncidentTimelineProps {
  initialCount?: number;
  history: MetricHistory | null;
  historyLoading?: boolean;
  historyError?: string;
  onRetryHistory?: () => void | Promise<void>;
  investigations: Investigation[];
  onOpenSource: (source: 'logs' | 'forensics', entry: TimelineEntry) => void;
  onInvestigate: (entry: TimelineEntry) => void;
}

/** Compare only the latest contiguous segment; never bridge a missing sample. */
interface ChangeSeries {
  label: string;
  points: ChartDataPoint[];
  unit: 'percent' | 'Mbps' | 'MB/s' | 'connections';
}

const CHANGE_THRESHOLD = 5;

function formatMeasurement(value: number, unit: ChangeSeries['unit'], isDelta = false): string {
  if (unit === 'percent') return `${value.toFixed(1)}${isDelta ? ' percentage points' : '%'}`;
  if (unit === 'connections') return `${String(Math.round(value))} connections`;
  return `${value.toFixed(1)} ${unit}`;
}

function latestSegmentChange(
  { label, points, unit }: ChangeSeries,
  window: TimeWindow,
): TimelineEntry | undefined {
  const valid: Array<{ point: ChartDataPoint; time: number }> = [];
  let ordered = true;
  let previousTime = Number.NEGATIVE_INFINITY;
  for (const point of points) {
    const time = Date.parse(point.timestamp);
    if (!Number.isFinite(time) || time < window.startMs || time > window.endMs
      || !Number.isFinite(point.value) || point.value < 0
      || (unit === 'percent' && point.value > 100)
      || (unit === 'connections' && !Number.isInteger(point.value))) continue;
    if (time < previousTime) ordered = false;
    valid.push({ point, time });
    previousTime = time;
  }
  if (!ordered) valid.sort((a, b) => a.time - b.time);
  if (valid.length < 2) return undefined;
  let start = valid.length - 1;
  while (start > 0 && !valid[start]?.point.gapBefore) start--;
  const segment = valid.slice(start);
  if (segment.length < 2) return undefined;
  const first = segment[0]?.point;
  const latest = segment[segment.length - 1]?.point;
  if (!first || !latest) return undefined;
  const delta = latest.value - first.value;
  if (Math.abs(delta) < CHANGE_THRESHOLD) return undefined;
  const direction = delta > 0 ? 'rose' : 'fell';
  const amount = unit === 'connections' ? String(Math.round(Math.abs(delta))) : Math.abs(delta).toFixed(1);
  const compactDelta = unit === 'percent' ? `${amount} pts` : `${amount} ${unit}`;
  return {
    id: `change-${label}-${latest.timestamp}`,
    at: latest.timestamp,
    severity: 'info',
    source: 'metrics',
    title: `${label} ${direction} ${compactDelta}`,
    detail: `${formatMeasurement(first.value, unit)} at ${new Date(first.timestamp).toLocaleString()} → ${formatMeasurement(latest.value, unit)} at ${new Date(latest.timestamp).toLocaleString()} (${delta > 0 ? '+' : '−'}${formatMeasurement(Math.abs(delta), unit, true)}). Gaps excluded.`,
    value: latest.value,
  };
}

function metricEntries(history: MetricHistory | null, window: TimeWindow): TimelineEntry[] {
  if (!history) return [];
  const series: ChangeSeries[] = [
    { label: 'CPU', points: history.cpu, unit: 'percent' },
    { label: 'Memory', points: history.memory, unit: 'percent' },
    { label: 'Disk utilization', points: history.diskUsage ?? [], unit: 'percent' },
    { label: 'Disk I/O throughput', points: combinedDiskRates(history.diskRead ?? [], history.diskWrite ?? []), unit: 'MB/s' },
    { label: 'Network connections', points: history.network, unit: 'connections' },
    { label: 'GPU utilization', points: history.gpu ?? [], unit: 'percent' },
    { label: 'Network ingress', points: history.networkBandwidthIn ?? [], unit: 'Mbps' },
    { label: 'Network egress', points: history.networkBandwidthOut ?? [], unit: 'Mbps' },
  ];
  return series.flatMap(seriesItem => {
    const change = latestSegmentChange(seriesItem, window);
    return change ? [change] : [];
  });
}

function combinedDiskRates(read: ChartDataPoint[], write: ChartDataPoint[]): ChartDataPoint[] {
  const writes = new Map(write.filter(point => point.timestamp && Number.isFinite(point.value)).map(point => [point.timestamp, point]));
  return read.flatMap(point => {
    const paired = writes.get(point.timestamp);
    if (!point.timestamp || !paired || !Number.isFinite(point.value) || !Number.isFinite(paired.value)) return [];
    return [{ timestamp: point.timestamp, value: point.value + paired.value, ...(point.gapBefore || paired.gapBefore ? { gapBefore: true } : {}) }];
  });
}

export function IncidentTimeline({
  initialCount = 1,
  history,
  historyLoading = false,
  historyError,
  onRetryHistory,
  investigations,
  onOpenSource,
  onInvestigate,
}: IncidentTimelineProps) {
  const [selectedEntryId, setSelectedEntryId] = useState<string | null>(null);
  const [historyExpanded, setHistoryExpanded] = useState(false);
  const selectedEntryTrigger = useRef<HTMLButtonElement | null>(null);
  const { range } = useTimeRange();
  // A range change starts an async history read. Until the matching window
  // arrives, old bounds must not label previous-range events as current.
  const rangeHistory = history?.windowSeconds === range.seconds ? history : null;
  const historyPending = historyLoading
    || Boolean(history && history.windowSeconds !== range.seconds && !historyError);
  const window = useMemo(() => inspectedWindow(rangeHistory, range.seconds), [rangeHistory, range.seconds]);
  const { entries, untimedInvestigations } = useMemo(() => {
    const timedInvestigations: TimelineEntry[] = [];
    let untimedInvestigations = 0;
    for (const investigation of investigations) {
      const at = investigationTime(investigation);
      if (!at) {
        untimedInvestigations++;
        continue;
      }
      const milliseconds = Date.parse(at);
      if (milliseconds < window.startMs || milliseconds > window.endMs) continue;
      timedInvestigations.push({
        id: `investigation-${investigation.id}`,
        at,
        severity: investigation.status === InvestigationStatus.FAILED ? 'critical' as const : 'info' as const,
        source: 'investigation' as const,
        // `investigation.status` is a numeric proto enum. Interpolating it
        // directly rendered the ordinal; use the shared enum converter.
        title: `Investigation ${investigationStatusLabel(investigation.status)}`,
        detail: investigation.findings || (investigation.details ? 'Investigation details attached' : 'Investigation activity recorded'),
      });
    }
    return {
      entries: [...metricEntries(rangeHistory, window), ...timedInvestigations]
        .sort((a, b) => (b.at ? Date.parse(b.at) : 0) - (a.at ? Date.parse(a.at) : 0)),
      untimedInvestigations,
    };
  }, [rangeHistory, investigations, window]);
  const selectedEntry = selectedEntryId
    ? entries.find(entry => entry.id === selectedEntryId) ?? null
    : null;
  useEffect(() => {
    if (selectedEntryId && !selectedEntry) setSelectedEntryId(null);
  }, [selectedEntry, selectedEntryId]);

  if (!rangeHistory && entries.length === 0 && untimedInvestigations === 0) {
    if (!historyPending) {
      if (!historyError || !onRetryHistory) return null;
      return (
        <SurfaceCard className="incident-timeline incident-timeline--error" role="region" aria-labelledby="incident-timeline-heading">
          <div className="flex-row-center incident-timeline__header">
            <h2 id="incident-timeline-heading" className="incident-timeline__title">Recent changes</h2>
          </div>
          <MetricSourceFailureNotice
            failures={[{ source: 'Metric history', message: historyError, hasPreviousData: false }]}
            onRetry={onRetryHistory}
          />
        </SurfaceCard>
      );
    }
    return (
      <SurfaceCard className="incident-timeline incident-timeline--loading" role="status" aria-label="Loading recent changes" aria-busy="true">
        <div className="flex-row-center incident-timeline__header">
          <h2 className="incident-timeline__title">Recent changes</h2>
        </div>
        <div className="incident-timeline__loading-row" aria-hidden="true">
          <Skeleton className="incident-timeline__loading-time" />
          <Skeleton className="incident-timeline__loading-title" />
        </div>
      </SurfaceCard>
    );
  }

  const visibleEntries = historyExpanded
    ? entries
    : entries.filter((entry, index) => index < initialCount || entry.id === selectedEntryId);
  const hiddenEntryCount = entries.length - visibleEntries.length;

  return (
    <SurfaceCard className="incident-timeline" role="region" aria-labelledby="incident-timeline-heading" aria-describedby="incident-timeline-method">
      <div className="flex-row-center incident-timeline__header">
        <h2 id="incident-timeline-heading" className="incident-timeline__title">Recent changes</h2>
      </div>
      <p id="incident-timeline-method" className="rcl-visually-hidden">
        Metric changes need at least five percentage points, five MB per second, five Mbps, or five connections. Comparisons exclude gaps.
      </p>
      {historyError && onRetryHistory && (
        <MetricSourceFailureNotice
          failures={[{ source: 'Metric history', message: historyError, hasPreviousData: Boolean(rangeHistory?.windowStart) }]}
          onRetry={onRetryHistory}
        />
      )}
      {rangeHistory && entries.length === 0 && untimedInvestigations === 0 && (
        <p className="incident-timeline__empty">No qualifying changes found in this window.</p>
      )}
      <ol className="incident-timeline-list">
        {visibleEntries.map((entry) => (
          <li key={entry.id} className="incident-timeline-entry">
            <button
              type="button"
              className="incident-timeline-entry-button"
              data-severity={entry.severity}
              aria-expanded={selectedEntryId === entry.id}
              onClick={event => { selectedEntryTrigger.current = event.currentTarget; setSelectedEntryId(entry.id); }}
            >
              {entry.severity !== 'info' && (
                <StatusBadge tone={entry.severity === 'critical' ? 'danger' : 'warning'}>
                  {SEVERITY_LABEL[entry.severity]}
                </StatusBadge>
              )}
              <span className="incident-entry-body">
                {entry.at ? (
                  <time className="incident-entry-time" dateTime={entry.at} title={new Date(entry.at).toLocaleString()}>
                    {formatCompactAge((Date.now() - Date.parse(entry.at)) / 1000)} ago
                  </time>
                ) : <span className="incident-entry-time">Time not reported</span>}
                <span className="incident-entry-title">{entry.title}</span>
              </span>
            </button>
          </li>
        ))}
      </ol>
      {entries.length > 1 && (
        <ActionButton
          id="incident-timeline-more"
          type="button"
          className="incident-timeline__more"
          aria-expanded={historyExpanded}
          onClick={() => { setHistoryExpanded(expanded => !expanded); }}
        >
          {historyExpanded ? 'Show fewer entries' : `Show ${String(hiddenEntryCount)} more ${hiddenEntryCount === 1 ? 'entry' : 'entries'}`}
        </ActionButton>
      )}

      {untimedInvestigations > 0 && (
        <p className="incident-timeline__coverage" role="status">
          {untimedInvestigations} investigation {untimedInvestigations === 1 ? 'event has' : 'events have'} no valid start time and could not be placed in this window.
        </p>
      )}

      {selectedEntry && (
        <section id="selected-event-context" className="incident-event-context" role="region" aria-labelledby="selected-event-context-heading">
          <div className="flex-row-center incident-event-context__header">
            <h3 id="selected-event-context-heading">Selected event context</h3>
            <ActionButton type="button" onClick={() => {
              const selectedIndex = entries.findIndex(entry => entry.id === selectedEntry.id);
              setSelectedEntryId(null);
              if (historyExpanded || selectedIndex === 0) selectedEntryTrigger.current?.focus();
              else document.getElementById('incident-timeline-more')?.focus();
            }} variant="secondary">Close</ActionButton>
          </div>
          <p className="text-sm">{selectedEntry.source === 'metrics'
            ? `Selected window · ${range.label}`
            : `${range.label} · ${selectedEntry.at ? `event at ${new Date(selectedEntry.at).toLocaleString()}` : 'event time unavailable'}`}</p>
          <div className="incident-event-context__evidence">
            <Suspense fallback={<div className="incident-event-context__evidence-loading"><LoadingSkeleton variant="simple" /></div>}>
              <ReportBody text={selectedEntry.detail} className="report-body-scroll" />
            </Suspense>
          </div>
          <div className="flex-row-center incident-event-context__actions">
            <ActionButton type="button" onClick={() => { onOpenSource('logs', selectedEntry); }} variant="secondary">Open logs</ActionButton>
            <ActionButton type="button" onClick={() => { onOpenSource('forensics', selectedEntry); }} variant="secondary">Open forensics</ActionButton>
            <ActionButton type="button" onClick={() => { onInvestigate(selectedEntry); }} variant="primary">Investigate this window</ActionButton>
          </div>
        </section>
      )}
    </SurfaceCard>
  );
}
