import { ChevronRight, Info } from 'lucide-react';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1';
import { Tooltip, TooltipContent, TooltipTrigger } from '@vrooli/react-component-library/Tooltip/1';
import type { CardType, DetailedMetrics, ProcessInfo } from '../../../types';
import type { MetricValue } from '@vrooli/proto-types/system-monitor/v1/metrics/metrics_snapshot_pb';
import { resolveMetricCardMeasurement, SIGNAL_MEASUREMENT_CONTRACTS } from '../metricCardModel';
import { formatCompactAge, formatDurationSeconds } from '../../../shared/utils/formatters';
import { LOADING_INDICATOR_DELAY_MS } from '../../../shared/asyncPresentation';
import { usePendingIndicator } from '../../../shared/hooks/usePendingIndicator';
import { PROCESS_SCAN_MAX_AGE_MS } from '../../monitoring/processFreshness';
import './MetricCard.css';

interface MetricCardBaseProps {
  metric?: MetricValue | null;
  currentUnavailableReason?: string;
  currentReadingsLoading?: boolean;
  quickProcesses?: { items: ProcessInfo[]; observedAt?: DetailedMetrics['timestamp'] };
  onOpenDetails?: () => void;
  onPrepareDetails?: (type: CardType) => void;
}

export type MetricCardProps = MetricCardBaseProps & { type: CardType };

export const MetricCard = ({
  type,
  metric,
  currentUnavailableReason,
  currentReadingsLoading = false,
  quickProcesses,
  onOpenDetails,
  onPrepareDetails,
}: MetricCardProps) => {
  const contract = SIGNAL_MEASUREMENT_CONTRACTS[type];
  const { label, displayUnit, compactUnit = displayUnit, integer = false } = contract;
  const { resolvedValue, reason: metricReason, isUnavailable, observedAtISO, freshnessSeconds, evidenceSource } = resolveMetricCardMeasurement({
    type, metric, currentUnavailableReason, loading: currentReadingsLoading
  });
  const hasNumericValue = resolvedValue !== null;
  const showLoadingPlaceholder = usePendingIndicator(
    currentReadingsLoading && !hasNumericValue && !isUnavailable,
    LOADING_INDICATOR_DELAY_MS,
  );
  const observedAt = observedAtISO ? new Date(observedAtISO).toLocaleTimeString() : undefined;
  const showDetailedEvidence = isUnavailable;

  const valuePrecision = integer ? 0 : 1;


  const figureText = resolvedValue !== null ? resolvedValue.toFixed(valuePrecision) : '—';
  const showUnit = Boolean(displayUnit) && resolvedValue !== null && !isUnavailable;
  const spokenValue = resolvedValue !== null
    ? `${resolvedValue.toFixed(valuePrecision)}${integer ? ` ${displayUnit}` : displayUnit}`
    : '';
  const hasFreshness = typeof freshnessSeconds === 'number' && Number.isFinite(freshnessSeconds) && freshnessSeconds >= 0;
  const hasEvidence = Boolean(observedAt || evidenceSource || hasFreshness);
  const spokenAge = (freshnessSeconds ?? 0) < 1 ? 'less than 1 second' : formatDurationSeconds(freshnessSeconds ?? 0);
  const evidenceLabel = [
    'Measurement evidence',
    hasFreshness ? `updated ${spokenAge} ago` : 'age unavailable',
    observedAtISO ? `observed ${observedAtISO}` : undefined,
    evidenceSource ? `source ${evidenceSource}` : undefined,
  ].filter(Boolean).join('; ');
  const isPercentageMeter = hasNumericValue && !isUnavailable && displayUnit === '%';
  const semanticRole = currentReadingsLoading && !hasNumericValue
    ? 'group'
    : isPercentageMeter ? 'meter' : hasNumericValue && !isUnavailable ? 'group' : 'status';
  const quickAgeMs = (() => {
    if (!quickProcesses?.observedAt) return null;
    try {
      const age = Date.now() - timestampDate(quickProcesses.observedAt).getTime();
      return Number.isFinite(age) && age >= 0 ? age : null;
    } catch {
      return null;
    }
  })();
  const quickCurrent = quickAgeMs !== null && quickAgeMs <= PROCESS_SCAN_MAX_AGE_MS;
  const quickLabel = type === 'cpu' ? 'Top CPU processes' : 'Top memory processes';
  const quickValue = (process: ProcessInfo) => {
    const value = type === 'cpu' ? process.cpuPercent : process.memoryMb;
    return Number.isFinite(value) && value >= 0 ? `${value.toFixed(1)}${type === 'cpu' ? '%' : ' MB'}` : null;
  };
  const quickItems = (quickProcesses?.items ?? [])
    .filter(process => Number.isSafeInteger(process.pid) && process.pid >= 0 && process.name.trim() && quickValue(process) !== null)
    .slice(0, 3);

  return (
    <article
      className="metric-card min-w-0"
      data-testid={`metric-${type}-card`}
      data-signal={type}
      aria-labelledby={`signal-${type}-label`}
    >
      <div className="metric-card__identity gap-xs min-w-0">
        <div className="metric-card__identity-heading flex-row-between gap-sm">
          <h3 id={`signal-${type}-label`} className="metric-card__label text-dim-sm">{label}</h3>
          {!showDetailedEvidence && evidenceSource && (
            <Tooltip placement="top">
              <TooltipTrigger asChild>
                <IconButton
                  type="button"
                  className="metric-card__source"
                  size="sm"
                  shape="rounded"
                  surface="ghost"
                  aria-label={`Measurement source: ${evidenceSource}`}
                  title={`Measurement source: ${evidenceSource}`}
                >
                  <Info size={14} aria-hidden="true" />
                </IconButton>
              </TooltipTrigger>
              <TooltipContent>Source · {evidenceSource}</TooltipContent>
            </Tooltip>
          )}
        </div>
        {hasEvidence ? (
          <div
            className={`metric-card__evidence min-w-0 text-xs text-muted${showDetailedEvidence ? ' metric-card__evidence--detailed' : ' metric-card__evidence--compact'}`}
            role="group"
            aria-label={evidenceLabel}
            title={observedAtISO ? `Observation time: ${observedAtISO}${evidenceSource ? ` · Source: ${evidenceSource}` : ''}` : evidenceSource}
          >
            {hasFreshness
              ? <span className={showDetailedEvidence ? undefined : 'rcl-visually-hidden'} aria-label={`Updated ${spokenAge} ago`} title={`Updated ${spokenAge} ago`}>
                {showDetailedEvidence ? `Updated ${spokenAge} ago` : `${formatCompactAge(freshnessSeconds)} ago`}
              </span>
              : showDetailedEvidence && <span>Age unavailable</span>}
            {observedAtISO && <time className={`metric-card__evidence-time numeric-tabular${showDetailedEvidence ? '' : ' rcl-visually-hidden'}`} dateTime={observedAtISO} aria-hidden={!showDetailedEvidence || undefined}>{observedAt}</time>}
            {showDetailedEvidence && evidenceSource && <span className="metric-card__evidence-source text-secondary min-w-0 truncate">{evidenceSource}</span>}
          </div>
        ) : <div className="metric-card__evidence metric-card__evidence--reserved min-w-0" aria-hidden="true" />}
      </div>

      <div className="metric-card__measure gap-xs min-w-0">
        <div className={`metric-card__figure flex items-baseline gap-xs ${isUnavailable || resolvedValue === null ? 'text-muted' : 'text-heading'}`}>
          {currentReadingsLoading && !hasNumericValue && !isUnavailable
            ? <>
              <Skeleton className={showLoadingPlaceholder ? undefined : 'metric-card__loading-placeholder--quiet'} aria-hidden="true" style={{ inlineSize: `${String(integer ? 8 : 5)}ch`, minInlineSize: 0, minBlockSize: '1em' }} />
              <Skeleton className={showLoadingPlaceholder ? undefined : 'metric-card__loading-placeholder--quiet'} aria-hidden="true" style={{ inlineSize: `${String(compactUnit.length / 2)}em`, minInlineSize: 0, minBlockSize: '1em', fontSize: 'var(--text-xs)' }} />
            </>
            : <>
              <span className="metric-card__figure-value numeric-tabular">{figureText}</span>
              {showUnit && <span className="metric-card__figure-unit text-secondary text-xs">{compactUnit}</span>}
            </>}
        </div>
        <div
          className="rcl-visually-hidden"
          role={semanticRole}
          aria-label={currentReadingsLoading && !hasNumericValue ? `${label}: loading` : isUnavailable || !hasNumericValue ? `${label}: ${metricReason ?? 'not measured'}` : `${label}: ${spokenValue}`}
          aria-busy={currentReadingsLoading && !hasNumericValue || undefined}
          aria-valuemin={isPercentageMeter ? 0 : undefined}
          aria-valuemax={isPercentageMeter ? 100 : undefined}
          aria-valuenow={isPercentageMeter ? resolvedValue : undefined}
        />
        {isUnavailable
          ? <span className="metric-card__reason text-xs text-warning min-w-0">{metricReason ?? 'Not measured'}</span>
          : <span className="metric-card__reason metric-card__reason--reserved min-w-0" aria-hidden="true" />}
      </div>

      {quickProcesses && (type === 'cpu' || type === 'memory') && (
        <details className="metric-card__quick">
          <summary>{quickLabel}</summary>
          {!quickCurrent ? (
            <p className="metric-card__quick-state" role="status">
              {quickAgeMs === null ? 'Process sample time is unavailable; values are hidden.' : `Process sample is ${formatDurationSeconds(quickAgeMs / 1000)} old; values are hidden.`}
            </p>
          ) : quickItems.length > 0 ? (
            <ul className="metric-card__quick-list" aria-label={quickLabel}>
              {quickItems.map(process => (
                <li key={process.pid}>
                  <span>{process.name}</span>
                  <span className="numeric-tabular">{quickValue(process)}</span>
                </li>
              ))}
            </ul>
          ) : (
            <p className="metric-card__quick-state" role="status">No valid process attribution was returned for this sample.</p>
          )}
          {quickCurrent && <span className="metric-card__quick-age">Updated {formatDurationSeconds((quickAgeMs ?? 0) / 1000)} ago</span>}
        </details>
      )}

      {onOpenDetails && <div className="metric-card__action text-right">
        <IconButton
          type="button" data-testid={`metric-${type}-detail`} surface="ghost" size="sm" shape="rounded"
          aria-label={`Open ${label} details`} title={`Open ${label} details`}
          onPointerEnter={() => { onPrepareDetails?.(type); }} onFocus={() => { onPrepareDetails?.(type); }}
          onClick={event => { event.stopPropagation(); onOpenDetails(); }}
        ><ChevronRight size={16} aria-hidden="true" /></IconButton>
      </div>}
    </article>
  );
};
