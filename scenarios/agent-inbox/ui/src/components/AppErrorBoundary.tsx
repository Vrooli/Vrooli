import { useState, type ComponentType, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { Button } from "@vrooli/react-component-library/Button/2";

type Props = {
  children: ReactNode;
  fallback?: ReactNode;
  onError?: (error: Error, errorInfo: ErrorInfo) => void;
  name?: string;
  critical?: boolean;
};

export function AppErrorBoundary({
  children,
  fallback,
  onError: reportError,
  name,
  critical = false,
}: Props) {
  const [error, setError] = useState<Error | null>(null);
  const [resetKey, setResetKey] = useState(0);
  const reset = () => {
    setError(null);
    setResetKey((key) => key + 1);
  };
  const onError = (caught: Error, info: ErrorInfo) => {
    console.error(
      `[ErrorBoundary${name ? `:${name}` : ""}] Caught error:`,
      caught,
      info,
    );
    setError(caught);
    reportError?.(caught, info);
  };
  const criticalFallback = error ? (
    <div role="alert" data-testid="error-boundary-critical" className="mx-auto max-w-md p-6 text-center">
      <h1 className="text-xl font-semibold">Something went wrong</h1>
      <p className="mt-2 text-sm text-muted-foreground">
        The application encountered an unexpected error. You can try refreshing the page or returning to the home screen.
      </p>
      {import.meta.env.DEV && (
        <p className="mt-3 break-all font-mono text-xs text-destructive">{error.message}</p>
      )}
      <div className="mt-5 flex justify-center gap-3">
        <Button onClick={() => window.location.reload()}>Refresh Page</Button>
        <Button variant="secondary" onClick={() => {
          reset();
          window.history.pushState({}, "", "/");
          window.dispatchEvent(new PopStateEvent("popstate"));
        }}>Go Home</Button>
      </div>
    </div>
  ) : null;

  return (
    <RclErrorBoundary
      resetKeys={[resetKey]}
      fallback={fallback ?? (critical ? criticalFallback : undefined)}
      onError={onError}
      contextLabel={name}
      showDiagnostics={import.meta.env.DEV}
      title="This section encountered an error"
      message="This section encountered an error. Try again to restore it."
      onRetry={() => setError(null)}
    >
      {children}
    </RclErrorBoundary>
  );
}

export function withErrorBoundary<P extends object>(
  WrappedComponent: ComponentType<P>,
  boundaryProps?: Omit<Props, "children">,
): ComponentType<P> {
  const displayName = WrappedComponent.displayName || WrappedComponent.name || "Component";
  const WithErrorBoundary = (props: P) => (
    <AppErrorBoundary name={displayName} {...boundaryProps}>
      <WrappedComponent {...props} />
    </AppErrorBoundary>
  );
  WithErrorBoundary.displayName = `WithErrorBoundary(${displayName})`;
  return WithErrorBoundary;
}

export { AppErrorBoundary as ErrorBoundary };
