import { useMemo } from 'react';

export interface UsageMeterProps {
  used: number;
  limit: number; // -1 for unlimited
  label?: string;
  showText?: boolean;
  size?: 'sm' | 'md' | 'lg';
  variant?: 'bar' | 'circular';
  className?: string;
}

// Get color based on usage percentage
const getColorForPercentage = (percentage: number): string => {
  if (percentage >= 90) return 'bg-[color:var(--color-danger-red-500)]';
  if (percentage >= 75) return 'bg-[color:var(--color-warning-amber-500)]';
  if (percentage >= 50) return 'bg-[color:var(--color-warning-yellow-500)]';
  return 'bg-[color:var(--color-success-green-500)]';
};

const getProgressAccent = (percentage: number): string => {
  if (percentage >= 90) return 'accent-[color:var(--color-danger-red-500)]';
  if (percentage >= 75) return 'accent-[color:var(--color-warning-amber-500)]';
  if (percentage >= 50) return 'accent-[color:var(--color-warning-yellow-500)]';
  return 'accent-[color:var(--color-success-green-500)]';
};

const getTextColorForPercentage = (percentage: number): string => {
  if (percentage >= 90) return 'text-[color:var(--color-danger-red-400)]';
  if (percentage >= 75) return 'text-[color:var(--color-warning-amber-400)]';
  if (percentage >= 50) return 'text-[color:var(--color-warning-yellow-400)]';
  return 'text-[color:var(--color-success-green-400)]';
};

export function UsageMeter({
  used,
  limit,
  label,
  showText = true,
  size = 'md',
  variant = 'bar',
  className = '',
}: UsageMeterProps) {
  const isUnlimited = limit === -1;
  const percentage = useMemo(() => {
    if (isUnlimited) return 0;
    if (limit === 0) return 100;
    return Math.min(100, Math.round((used / limit) * 100));
  }, [used, limit, isUnlimited]);

  const sizeClasses = {
    sm: { bar: 'h-1.5', text: 'text-xs', circular: 'w-8 h-8' },
    md: { bar: 'h-2', text: 'text-sm', circular: 'w-12 h-12' },
    lg: { bar: 'h-3', text: 'text-base', circular: 'w-16 h-16' },
  };

  const barColor = getColorForPercentage(percentage);
  const textColor = getTextColorForPercentage(percentage);

  if (variant === 'circular') {
    const strokeWidth = size === 'sm' ? 3 : size === 'lg' ? 5 : 4;
    const radius = size === 'sm' ? 12 : size === 'lg' ? 26 : 18;
    const circumference = 2 * Math.PI * radius;
    const strokeDashoffset = isUnlimited ? circumference : circumference - (percentage / 100) * circumference;

    return (
      <div className={`flex flex-col items-center gap-1 ${className}`}>
        <div className={`relative ${sizeClasses[size].circular}`}>
          <svg className="w-full h-full transform -rotate-90" viewBox="0 0 64 64">
            {/* Background circle */}
            <circle
              cx="32"
              cy="32"
              r={radius}
              fill="none"
              stroke="currentColor"
              strokeWidth={strokeWidth}
              className="text-[color:var(--color-neutral-gray-700)]"
            />
            {/* Progress circle */}
            {!isUnlimited && (
              <circle
                cx="32"
                cy="32"
                r={radius}
                fill="none"
                stroke="currentColor"
                strokeWidth={strokeWidth}
                strokeLinecap="round"
                strokeDasharray={circumference}
                strokeDashoffset={strokeDashoffset}
                className={`${barColor.replace('bg-', 'text-')} transition-[stroke-dashoffset] duration-300 ease-in-out`}
              />
            )}
          </svg>
          {/* Center text */}
          <div className="absolute inset-0 flex items-center justify-center">
            <span className={`${sizeClasses[size].text} font-medium ${isUnlimited ? 'text-[color:var(--color-neutral-gray-400)]' : textColor}`}>
              {isUnlimited ? '∞' : `${percentage}%`}
            </span>
          </div>
        </div>
        {showText && (
          <span className={`${sizeClasses[size].text} text-[color:var(--color-neutral-gray-400)]`}>
            {isUnlimited ? 'Unlimited' : `${used}/${limit}`}
          </span>
        )}
        {label && <span className={`${sizeClasses[size].text} text-[color:var(--color-neutral-gray-500)]`}>{label}</span>}
      </div>
    );
  }

  // Bar variant
  return (
    <div className={`w-full ${className}`}>
      {(label || showText) && (
        <div className="flex items-center justify-between mb-1">
          {label && <span className={`${sizeClasses[size].text} text-[color:var(--color-neutral-gray-400)]`}>{label}</span>}
          {showText && (
            <span className={`${sizeClasses[size].text} ${isUnlimited ? 'text-[color:var(--color-neutral-gray-400)]' : textColor}`}>
              {isUnlimited ? 'Unlimited' : `${used} / ${limit}`}
            </span>
          )}
        </div>
      )}
      <div className={`w-full bg-[color:var(--color-neutral-gray-700)] rounded-full overflow-hidden ${sizeClasses[size].bar}`}>
        {isUnlimited ? (
          <div
            className="h-full w-full bg-gradient-to-r from-[color:var(--color-success-green-500)] via-[color:var(--color-primary-blue-500)] to-[color:var(--color-accent-purple-500)] animate-pulse"
          />
        ) : (
          <progress
            className={`w-full ${getProgressAccent(percentage)}`}
            value={percentage}
            max={100}
            aria-label={label || 'Usage'}
            aria-valuenow={isUnlimited ? undefined : used}
            aria-valuemin={0}
            aria-valuemax={isUnlimited ? undefined : limit}
          />
        )}
      </div>
    </div>
  );
}

export default UsageMeter;
