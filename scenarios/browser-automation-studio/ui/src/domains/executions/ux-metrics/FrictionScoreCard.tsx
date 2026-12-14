import clsx from 'clsx';
import { TrendingDown, TrendingUp, Minus } from 'lucide-react';
import { getFrictionScoreColor } from '@stores/uxMetricsStore';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import './FrictionScoreCard.css';

interface FrictionScoreCardProps {
  score: number;
  trend?: 'improving' | 'degrading' | 'stable';
  className?: string;
}

/**
 * Displays the overall friction score with visual indicators.
 * Score ranges from 0 (no friction) to 100 (maximum friction).
 */
export function FrictionScoreCard({ score, trend, className }: FrictionScoreCardProps) {
  const scoreColorClass = getFrictionScoreColor(score);

  const getTrendIcon = () => {
    switch (trend) {
      case 'improving':
        return <TrendingDown className="w-4 h-4 text-[color:var(--color-success-green-400)]" />;
      case 'degrading':
        return <TrendingUp className="w-4 h-4 text-[color:var(--color-danger-red-400)]" />;
      case 'stable':
      default:
        return <Minus className="w-4 h-4 text-[color:var(--color-neutral-slate-400)]" />;
    }
  };

  const getScoreLabel = () => {
    if (score >= 70) return 'High Friction';
    if (score >= 40) return 'Moderate Friction';
    if (score > 0) return 'Low Friction';
    return 'No Friction Detected';
  };

  return (
    <div
      className={clsx(
        'bg-[color:var(--color-neutral-slate-900)]/50 rounded-xl p-4 border border-[color:var(--color-contrast-light)]/5',
        className
      )}
    >
      <div className="flex items-center justify-between mb-1">
        <span className="text-xs uppercase tracking-wider text-[color:var(--color-neutral-slate-400)]">
          Friction Score
        </span>
        {trend && getTrendIcon()}
      </div>
      <div className={clsx('text-3xl font-bold', scoreColorClass)}>
        {score.toFixed(0)}
        <span className="text-lg text-app-muted-foreground">/100</span>
      </div>
      <div className="text-xs text-app-muted-foreground mt-1">{getScoreLabel()}</div>
      <Progress
        className="friction-score-progress mt-3"
        label={`Friction score ${score} of 100`}
        value={score}
        max={100}
        showValue={false}
        tone={score >= 70 ? 'danger' : score >= 40 ? 'warning' : 'success'}
        size="md"
      />
    </div>
  );
}
