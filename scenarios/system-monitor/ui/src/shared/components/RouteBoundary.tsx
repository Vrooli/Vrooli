import { Suspense, type ReactNode } from 'react';
import { RefreshCw } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { SystemMonitorErrorBoundary } from './SystemMonitorErrorBoundary';
import { AsyncProgress } from './AsyncProgress';
import { SurfaceCard } from './SurfaceCard';

export function RouteFailure({ message, onRetry, reload = () => { window.location.reload(); } }: { message: string; onRetry?: () => void; reload?: () => void }) {
  const recover = onRetry ?? reload;
  return (
    <SurfaceCard className="route-failure" role="alert">
      <p>{message}{onRetry ? ' Try again.' : ' Reload the page to try again; unsaved changes may be lost.'}</p>
      <Button type="button" variant="secondary" size="sm" shape="square" icon={<RefreshCw size={14} />} onClick={recover}>
        {onRetry ? 'Retry' : 'Reload page'}
      </Button>
    </SurfaceCard>
  );
}

export function RouteBoundary({ message, children }: { message: string; children: ReactNode }) {
  return <SystemMonitorErrorBoundary fallback={<RouteFailure message={message} />}>{children}</SystemMonitorErrorBoundary>;
}

/** Contain lazy route failures inside the page slot while keeping the shell live. */
export function RouteContentBoundary({
  routeKey, children,
}: { routeKey: string; children: ReactNode }) {
  return (
    <div className="async-content-region">
      <SystemMonitorErrorBoundary key={routeKey} fallback={<RouteFailure message="This view could not be loaded." />}>
        <Suspense fallback={<AsyncProgress />}>
          {children}
        </Suspense>
      </SystemMonitorErrorBoundary>
    </div>
  );
}
