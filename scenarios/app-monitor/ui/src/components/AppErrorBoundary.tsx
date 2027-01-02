import { useState, type ComponentType, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { logger } from "@/services/logger";
import "./ErrorBoundary.css";

export interface ErrorFallbackProps {
  error: Error;
  resetError: () => void;
}

export interface ErrorBoundaryProps {
  children: ReactNode;
  fallback?: ComponentType<ErrorFallbackProps>;
}

function DefaultErrorFallback({ error, resetError }: ErrorFallbackProps) {
  return (
    <div className="error-fallback">
      <div className="error-fallback__panel" role="alert" aria-live="assertive">
        <header className="error-fallback__header">
          <h2>Something went wrong</h2>
          <p>App Monitor hit an unexpected issue. Try recovering or reload to start fresh.</p>
        </header>
        <div className="error-fallback__meta" data-testid="error-details">
          <div><span className="error-fallback__label">Error</span><span className="error-fallback__value">{error.name}</span></div>
          <div><span className="error-fallback__label">Message</span><span className="error-fallback__value">{error.message}</span></div>
        </div>
        {error.stack && <details className="error-fallback__stack"><summary>Show stack trace</summary><pre>{error.stack}</pre></details>}
        <div className="error-fallback__actions">
          <Button type="button" onClick={resetError} className="error-fallback__btn error-fallback__btn--primary">Return to App</Button>
          <Button variant="secondary" type="button" onClick={() => window.location.reload()} className="error-fallback__btn error-fallback__btn--secondary">Reload</Button>
        </div>
        <p className="error-fallback__hint">If the issue continues, capture a screenshot and console logs and share them with the platform team.</p>
      </div>
    </div>
  );
}

export function SectionErrorFallback({ error, resetError }: ErrorFallbackProps) {
  return (
    <div className="error-fallback error-fallback--section" role="alert" aria-live="assertive">
      <p className="error-fallback__section-message">This section failed to load.</p>
      <p className="error-fallback__section-detail">{error.message}</p>
      <Button type="button" onClick={resetError} className="error-fallback__btn error-fallback__btn--primary">Retry</Button>
    </div>
  );
}

export default function AppErrorBoundary({ children, fallback }: ErrorBoundaryProps) {
  const [error, setError] = useState<Error | null>(null);
  const [resetKey, setResetKey] = useState(0);
  const resetError = () => {
    setError(null);
    setResetKey((key) => key + 1);
  };
  const onError = (caught: Error, errorInfo: ErrorInfo) => {
    logger.error("Error boundary captured an exception", { error: caught, errorInfo });
    setError(caught);
  };
  const Fallback = fallback ?? DefaultErrorFallback;
  const recovery = error ? <Fallback error={error} resetError={resetError} /> : null;

  return (
    <RclErrorBoundary resetKeys={[resetKey]} fallback={recovery} onError={onError}>
      {children}
    </RclErrorBoundary>
  );
}
