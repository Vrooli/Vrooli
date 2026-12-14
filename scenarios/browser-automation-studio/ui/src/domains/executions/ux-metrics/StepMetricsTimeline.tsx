import clsx from 'clsx';
import { CheckCircle, XCircle, AlertTriangle } from 'lucide-react';
import type { CSSProperties } from 'react';
import type { StepMetrics } from '@stores/uxMetricsStore';
import { formatDuration, getFrictionScoreColor } from '@stores/uxMetricsStore';

interface StepMetricsTimelineProps {
  steps: StepMetrics[];
  selectedStepIndex?: number;
  onStepSelect?: (stepIndex: number) => void;
  className?: string;
}

/**
 * Visual timeline showing per-step UX metrics with friction indicators.
 */
export function StepMetricsTimeline({
  steps,
  selectedStepIndex,
  onStepSelect,
  className,
}: StepMetricsTimelineProps) {
  if (steps.length === 0) {
    return (
      <div className={clsx('text-sm text-app-muted-foreground italic', className)}>
        No step metrics available
      </div>
    );
  }

  // Find max duration for scaling bars
  const maxDuration = Math.max(...steps.map((s) => s.totalDurationMs), 1);

  return (
    <div className={clsx('space-y-1', className)}>
      {steps.map((step) => (
        <StepMetricRow
          key={step.stepIndex}
          step={step}
          maxDuration={maxDuration}
          isSelected={selectedStepIndex === step.stepIndex}
          onClick={() => onStepSelect?.(step.stepIndex)}
        />
      ))}
    </div>
  );
}

interface StepMetricRowProps {
  step: StepMetrics;
  maxDuration: number;
  isSelected?: boolean;
  onClick?: () => void;
}

function StepMetricRow({ step, maxDuration, isSelected, onClick }: StepMetricRowProps) {
  const hasHighFriction = step.frictionScore >= 50;
  const hasMediumFriction = step.frictionScore >= 25 && step.frictionScore < 50;
  const durationPercent = (step.totalDurationMs / maxDuration) * 100;
  const durationStyle = { '--step-progress-width': `${durationPercent}%` } as CSSProperties;
  const frictionColor = getFrictionScoreColor(step.frictionScore);

  return (
    <button
      type="button"
      onClick={onClick}
      className={clsx(
        'w-full text-left px-3 py-2 rounded-lg border transition-all',
        'hover:bg-[color:var(--color-neutral-slate-800)]/50',
        isSelected
          ? 'border-flow-accent bg-[color:var(--color-neutral-slate-800)]/30'
          : 'border-transparent hover:border-[color:var(--color-neutral-slate-700)]'
      )}
    >
      <div className="flex items-center gap-3">
        {/* Step indicator */}
        <div className="flex-shrink-0 w-8 h-8 flex items-center justify-center">
          <StepIndicator
            hasHighFriction={hasHighFriction}
            hasMediumFriction={hasMediumFriction}
          />
        </div>

        {/* Step info */}
        <div className="flex-1 min-w-0">
          <div className="flex items-center gap-2">
            <span className="text-sm font-medium text-[color:var(--color-contrast-light)]">
              Step {step.stepIndex + 1}
            </span>
            {step.stepType && (
              <span className="text-xs text-app-muted-foreground capitalize">{step.stepType}</span>
            )}
            {step.retryCount > 0 && (
              <span className="text-xs text-[color:var(--color-warning-yellow-400)]">
                {step.retryCount} {step.retryCount === 1 ? 'retry' : 'retries'}
              </span>
            )}
          </div>

          {/* Duration bar */}
          <div className="mt-1 h-1.5 bg-[color:var(--color-neutral-slate-800)] rounded-full overflow-hidden">
            <div
              className={clsx(
                'h-full w-[var(--step-progress-width)] rounded-full transition-all',
                hasHighFriction
                  ? 'bg-[color:var(--color-danger-red-500)]'
                  : hasMediumFriction
                    ? 'bg-[color:var(--color-warning-yellow-500)]'
                    : 'bg-[color:var(--color-success-green-500)]'
              )}
              style={durationStyle}
            />
          </div>
        </div>

        {/* Metrics */}
        <div className="flex-shrink-0 text-right">
          <div className="text-sm text-[color:var(--color-neutral-slate-300)]">
            {formatDuration(step.totalDurationMs)}
          </div>
          {step.frictionScore > 0 && (
            <div className={clsx('text-xs', frictionColor)}>
              Friction: {step.frictionScore.toFixed(0)}
            </div>
          )}
        </div>

        {/* Friction signal count */}
        {step.frictionSignals.length > 0 && (
          <div className="flex-shrink-0 ml-2">
            <span
              className={clsx(
                'inline-flex items-center justify-center w-5 h-5 text-[10px] font-medium rounded-full',
                hasHighFriction
                  ? 'bg-[color:var(--color-danger-red-500)]/30 text-[color:var(--color-danger-red-300)]'
                  : 'bg-[color:var(--color-warning-yellow-500)]/30 text-[color:var(--color-warning-yellow-300)]'
              )}
            >
              {step.frictionSignals.length}
            </span>
          </div>
        )}
      </div>
    </button>
  );
}

interface StepIndicatorProps {
  hasHighFriction: boolean;
  hasMediumFriction: boolean;
}

function StepIndicator({ hasHighFriction, hasMediumFriction }: StepIndicatorProps) {
  if (hasHighFriction) {
    return <XCircle className="w-5 h-5 text-[color:var(--color-danger-red-400)]" />;
  }
  if (hasMediumFriction) {
    return <AlertTriangle className="w-5 h-5 text-[color:var(--color-warning-yellow-400)]" />;
  }
  return <CheckCircle className="w-5 h-5 text-[color:var(--color-success-green-400)]" />;
}
