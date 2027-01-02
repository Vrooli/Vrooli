import './LoadingSkeleton.css';
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1';
import { LOADING_INDICATOR_DELAY_MS } from '../asyncPresentation';
import { usePendingIndicator } from '../hooks/usePendingIndicator';
import { SurfaceCard } from './SurfaceCard';

type LoadingVariant = 'list' | 'card' | 'simple';

interface LoadingSkeletonProps {
  variant?: LoadingVariant;
  count?: number;
  className?: string;
  label?: string;
}

function Placeholder({ variant }: { variant: Exclude<LoadingVariant, 'simple'> }) {
  return (
    <SurfaceCard className="loading-skeleton__item" data-loading-variant={variant} aria-hidden="true">
      <Skeleton />
      <Skeleton />
      <Skeleton />
    </SurfaceCard>
  );
}

/** A restrained placeholder that reserves space without imitating live values. */
export function LoadingSkeleton({ variant = 'list', count = 3, className, label = 'Loading' }: LoadingSkeletonProps) {
  const showPlaceholder = usePendingIndicator(true, LOADING_INDICATOR_DELAY_MS);
  return (
    <div
      className={['loading-skeleton', className].filter(Boolean).join(' ')}
      data-loading-delayed={!showPlaceholder || undefined}
      role={showPlaceholder ? 'status' : undefined}
      aria-busy="true"
      aria-label={showPlaceholder ? label : undefined}
    >
      {variant === 'simple' ? (
        <span className="loading-skeleton__simple" aria-hidden="true">Loading…</span>
      ) : Array.from({ length: Math.max(0, count) }, (_, index) => (
        <Placeholder key={index} variant={variant} />
      ))}
    </div>
  );
}
