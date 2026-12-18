import { useRef, useState, type PointerEvent as ReactPointerEvent, type KeyboardEvent as ReactKeyboardEvent, type ReactNode } from 'react';
import { ChevronRight, Plus } from 'lucide-react';
import { ActionButton } from '../../../shared/components/ActionButton';
import {
  formatClock,
  formatRunTime,
  formatWhen,
  parseInstant,
  type HostClock,
} from '../capacityFormat';
import type { PoolUsage } from '../types';
import {
  HOUR_MS,
  TIMELINE_PAST_HOURS,
  TIMELINE_TOTAL_SLOTS,
  jobDisplayName,
  type EvaluatedJob,
} from '../scheduleModel';
import { CapacityTimeline } from './CapacityTimeline';
import './SchedulePlanner.css';

export interface ScheduleBoardProps {
  pools: PoolUsage[];
  observedAt?: string;
  clock?: HostClock;
  items: EvaluatedJob[];
  activeItemId?: string | null;
  onSelectJob?: (id: string) => void;
  onMoveJob?: (id: string, startMs: number) => void;
  onAdd?: () => void;
  activeSlot?: ReactNode;
  summary?: string;
  compact?: boolean;
}

const SNAP_MS = 15 * 60 * 1000;

function resourceSummary(job: EvaluatedJob['job']): string {
  const cpu = Number(job.cpuCores);
  const ram = Number(job.ramGib);
  const minutes = Number(job.durationMinutes);
  const parts: string[] = [];
  if (Number.isFinite(cpu) && cpu > 0) parts.push(`${String(cpu)} core${cpu === 1 ? '' : 's'}`);
  if (Number.isFinite(ram) && ram > 0) parts.push(`${String(ram)} GiB RAM`);
  if (job.gpuIndex !== undefined) {
    const vram = Number(job.vramGib);
    parts.push(`GPU ${String(job.gpuIndex)}${Number.isFinite(vram) && vram > 0 ? ` · ${String(vram)} GiB` : ''}`);
  }
  if (Number.isFinite(minutes) && minutes > 0) parts.push(formatRunTime(minutes * 60));
  return parts.join(' · ');
}

const repeatText: Record<string, string> = { daily: 'Daily', weekdays: 'Weekdays', weekly: 'Weekly' };

function rowStatus(item: EvaluatedJob, clock?: HostClock): { text: string; tone: 'good' | 'warn' | 'muted' } {
  if (item.issues.length > 0) return { text: item.issues[0]?.message ?? 'Check the job settings.', tone: 'warn' };
  if (item.forecastStatus === 'conflict' && item.conflict) {
    return { text: `Overlaps ${item.conflict.others.join(' and ')} at ${formatClock(item.conflict.at, clock)}`, tone: 'warn' };
  }
  if (item.forecastStatus === 'no-opening') return { text: 'No opening in 24h', tone: 'warn' };
  if (item.forecastStatus === 'unknown') return { text: 'Forecast unknown', tone: 'muted' };
  if (item.start !== undefined) {
    const when = formatWhen(new Date(item.start).toISOString(), clock);
    if (item.pinned) {
      if (item.forecastStatus === 'tight') return { text: `Requested ${when} · tight forecast`, tone: 'warn' };
      return { text: `Starts after ${when}`, tone: 'good' };
    }
    if (item.forecastStatus === 'tight') return { text: `Tight at ${when}`, tone: 'warn' };
    return { text: `Next opening ${when}`, tone: 'good' };
  }
  return { text: 'Waiting for an opening', tone: 'muted' };
}

function clamp(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, value));
}

interface RowProps {
  item: EvaluatedJob;
  index: number;
  active: boolean;
  interactive: boolean;
  compact: boolean;
  clock?: HostClock;
  observedMs: number;
  horizonStart: number;
  horizonSpan: number;
  onSelect?: (id: string) => void;
  onMove?: (id: string, startMs: number) => void;
}

function BoardRow({
  item, index, active, interactive, compact, clock, observedMs, horizonStart, horizonSpan, onSelect, onMove,
}: RowProps) {
  const name = jobDisplayName(item.job);
  const cadence = repeatText[item.job.repeat] ?? '';
  const meta = [resourceSummary(item.job), cadence].filter(Boolean).join(' · ');
  const status = rowStatus(item, clock);
  const baseStart = item.start ?? item.occurrences[0]?.start;
  const durationMs = (Number(item.job.durationMinutes) || 0) * 60_000;
  const trackRef = useRef<HTMLDivElement>(null);
  const drag = useRef<{ pointerId: number; origin: number; grabOffset: number; latest: number } | null>(null);
  const [draggingStart, setDraggingStart] = useState<number | undefined>(undefined);
  const nowHour = Math.floor(observedMs / HOUR_MS) * HOUR_MS;
  const latest = useRef<number | undefined>(undefined);
  latest.current = draggingStart;
  const minStart = Math.max(horizonStart, nowHour);
  const maxStart = Math.max(minStart, horizonStart + horizonSpan - Math.max(durationMs, HOUR_MS));
  const canMove = interactive && !compact && Boolean(onMove) && baseStart !== undefined;
  const dragging = draggingStart !== undefined && baseStart !== undefined;
  const shift = dragging && baseStart !== undefined ? draggingStart - baseStart : 0;

  function pointerTime(clientX: number): number {
    const element = trackRef.current;
    if (!element) return baseStart ?? minStart;
    const rect = element.getBoundingClientRect();
    if (rect.width <= 0) return baseStart ?? minStart;
    const fraction = clamp((clientX - rect.left) / rect.width, 0, 1);
    return horizonStart + fraction * horizonSpan;
  }

  function snapped(value: number): number {
    return clamp(Math.round(value / SNAP_MS) * SNAP_MS, minStart, maxStart);
  }

  function onPointerDown(event: ReactPointerEvent<HTMLDivElement>) {
    if (!canMove || baseStart === undefined || !onMove) return;
    if (event.button !== undefined && event.button !== 0) return;
    const pointer = pointerTime(event.clientX);
    const withinBlock = pointer >= baseStart && pointer <= baseStart + Math.max(durationMs, HOUR_MS);
    const grabOffset = withinBlock ? pointer - baseStart : 0;
    const start = snapped(pointer - grabOffset);
    drag.current = { pointerId: event.pointerId, origin: baseStart, grabOffset, latest: start };
    setDraggingStart(start);
    try {
      if (typeof event.currentTarget.setPointerCapture === 'function') {
        event.currentTarget.setPointerCapture(event.pointerId);
      }
    } catch {
      // Pointer capture is unavailable in some test environments.
    }
  }

  function onPointerMove(event: ReactPointerEvent<HTMLDivElement>) {
    const current = drag.current;
    if (!current || current.pointerId !== event.pointerId) return;
    const next = snapped(pointerTime(event.clientX) - current.grabOffset);
    current.latest = next;
    setDraggingStart(next);
  }

  function finishDrag(event: ReactPointerEvent<HTMLDivElement>, commit: boolean) {
    const current = drag.current;
    if (!current || current.pointerId !== event.pointerId) return;
    drag.current = null;
    setDraggingStart(undefined);
    try {
      if (typeof event.currentTarget.releasePointerCapture === 'function' && event.currentTarget.hasPointerCapture?.(event.pointerId)) {
        event.currentTarget.releasePointerCapture(event.pointerId);
      }
    } catch {
      // Ignore pointer capture cleanup failures.
    }
    if (commit && current.latest !== current.origin && onMove && baseStart !== undefined) {
      onMove(item.job.id, current.latest);
    }
  }

  function onKeyDown(event: ReactKeyboardEvent<HTMLDivElement>) {
    if (!canMove || baseStart === undefined || !onMove) return;
    if (event.key !== 'ArrowLeft' && event.key !== 'ArrowRight') return;
    event.preventDefault();
    const delta = event.key === 'ArrowLeft' ? -SNAP_MS : SNAP_MS;
    const next = snapped((latest.current ?? baseStart) + delta);
    if (next !== baseStart) onMove(item.job.id, next);
  }

  const tone = status.tone;
  const valueNow = baseStart !== undefined ? Math.round((baseStart - horizonStart) / SNAP_MS) : 0;
  const valueText = baseStart !== undefined ? `${formatWhen(new Date(baseStart).toISOString(), clock)}. Drag or use arrow keys to change start time.` : 'Not placed yet';

  const info = <>
    <span className="schedule-board__swatch" aria-hidden="true" />
    <span className="schedule-board__text">
      <strong>{name}</strong>
      <span className="schedule-board__meta">{meta}</span>
      <span className="schedule-board__status" data-tone={tone}>
        {dragging && draggingStart !== undefined ? `Move to ${formatWhen(new Date(draggingStart).toISOString(), clock)}` : status.text}
      </span>
    </span>
  </>;

  return <li className={`schedule-board__row${active ? ' schedule-board__row--active' : ''}${dragging ? ' schedule-board__row--dragging' : ''}`}
    data-job-color={index % 4} data-status={item.forecastStatus}>
    <div className="schedule-board__row-info">
      {interactive && onSelect ? <button type="button" className="schedule-board__edit" aria-pressed={active}
        aria-label={`Edit ${name}. ${status.text}. ${meta}`} onClick={() => { onSelect(item.job.id); }}>
        {info}
        <ChevronRight size={16} aria-hidden="true" className="schedule-board__chevron" />
      </button> : <span className="schedule-board__edit schedule-board__edit--static">{info}</span>}
    </div>
    {!compact && <div className="schedule-board__track-shell">
      {canMove ? <div ref={trackRef} className="schedule-board__track" role="slider" tabIndex={0}
        aria-label={`Move ${name} time`} aria-orientation="horizontal"
        aria-valuemin={0} aria-valuemax={Math.round(horizonSpan / SNAP_MS)} aria-valuenow={valueNow}
        aria-valuetext={valueText} title="Drag or use arrow keys to change start time"
        onPointerDown={onPointerDown} onPointerMove={onPointerMove}
        onPointerUp={event => { finishDrag(event, true); }} onPointerCancel={event => { finishDrag(event, false); }}
        onKeyDown={onKeyDown}>
        {item.occurrences.map(occurrence => {
          const start = occurrence.start + shift;
          const end = occurrence.end + shift;
          const left = Math.max(0, Math.min(100, ((start - horizonStart) / horizonSpan) * 100));
          const width = Math.max(0.7, Math.min(100 - left, ((end - start) / horizonSpan) * 100));
          if (end <= horizonStart || start >= horizonStart + horizonSpan) return null;
          return <span key={`job-${String(occurrence.start)}`} className="schedule-board__block" data-status={item.forecastStatus}
            style={{ left: `${String(left)}%`, width: `${String(width)}%` }} />;
        })}
      </div> : <div className="schedule-board__track schedule-board__track--static">
        {item.occurrences.map(occurrence => {
          const left = Math.max(0, Math.min(100, ((occurrence.start - horizonStart) / horizonSpan) * 100));
          const width = Math.max(0.7, Math.min(100 - left, ((occurrence.end - occurrence.start) / horizonSpan) * 100));
          return <span key={`job-${String(occurrence.start)}`} className="schedule-board__block" data-status={item.forecastStatus}
            style={{ left: `${String(left)}%`, width: `${String(width)}%` }} />;
        })}
        {item.occurrences.length === 0 && <span className="schedule-board__track-note">
          {item.forecastStatus === 'no-opening' ? 'No opening in 24h' : item.forecastStatus === 'unknown' ? 'Forecast unknown' : !item.demand ? 'Check the job settings' : 'Not placed yet'}
        </span>}
      </div>}
    </div>}
  </li>;
}

/**
 * The scheduling canvas: the restored multi-series capacity timeline (with
 * scheduled job load stacked onto the forecast) above one editable row per
 * job. Each row's time track can be dragged or driven with arrow keys to move
 * the block; the parent shows confirm/undo actions.
 */
export function ScheduleBoard({
  pools, observedAt, clock, items, activeItemId, onSelectJob, onMoveJob, onAdd, activeSlot, summary, compact = false,
}: ScheduleBoardProps) {
  const activeItem = items.find(item => item.job.id === activeItemId) ?? items[0];
  const observed = parseInstant(observedAt ?? '') ?? new Date();
  const observedMs = observed.getTime();
  const currentHour = Math.floor(observedMs / HOUR_MS) * HOUR_MS;
  const horizonStart = currentHour - TIMELINE_PAST_HOURS * HOUR_MS;
  const horizonSpan = TIMELINE_TOTAL_SLOTS * HOUR_MS;
  const rows = items.map((item, index) => <BoardRow key={item.job.id} item={item} index={index}
    active={item.job.id === activeItem?.job.id} interactive={Boolean(onSelectJob)} compact={compact}
    clock={clock} observedMs={observedMs} horizonStart={horizonStart} horizonSpan={horizonSpan}
    {...(onSelectJob ? { onSelect: onSelectJob } : {})}
    {...(onMoveJob ? { onMove: onMoveJob } : {})} />);

  return <section className={`schedule-board${compact ? ' schedule-board--compact' : ''}`} data-testid="schedule-board" aria-label="Schedule preview">
    <CapacityTimeline embedded compact={compact} minimal={!compact} pools={pools} observedAt={observedAt} clock={clock}
      jobs={items} selectedJobId={activeItem?.job.id ?? null} showLane={false}
      {...(!compact && onSelectJob ? { onSelectJob } : {})} />

    {compact ? (
      items.length > 0 ? <ul className="schedule-board__rows">{rows}</ul> : null
    ) : (
      <div className="schedule-board__work">
        {activeSlot && <div className="schedule-board__scheduled">{activeSlot}</div>}
        <div className="schedule-board__planned">
          <div className="schedule-board__planned-head">
            <h3>Planned runs</h3>
            {items.length > 0 && summary && <span className="schedule-board__summary">{summary}</span>}
            {items.length > 0 && onAdd && (
              <button type="button" className="schedule-board__add" onClick={onAdd}>
                <Plus size={14} aria-hidden="true" /> Add another job
              </button>
            )}
          </div>
          {items.length > 0 ? <ul className="schedule-board__rows">{rows}</ul> : onAdd ? (
            <div className="schedule-board__empty">
              <span>No planned runs.</span>
              <ActionButton type="button" variant="secondary" icon={<Plus size={15} />} onClick={onAdd}>Plan a job</ActionButton>
            </div>
          ) : null}
        </div>
      </div>
    )}
  </section>;
}
