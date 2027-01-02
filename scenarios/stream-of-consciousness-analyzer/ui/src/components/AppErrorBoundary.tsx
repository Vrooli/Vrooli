import { useState, type ReactNode, type ErrorInfo } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { ErrorFallback } from "./ErrorFallback";

export function AppErrorBoundary({ children }: { children: ReactNode }) {
  const [resetKey, setResetKey] = useState(0);
  const retry = () => setResetKey((key) => key + 1);
  const onError = (error: Error, info: ErrorInfo) => {
    console.error("[ErrorBoundary] Uncaught render error:", error, info.componentStack);
  };
  const fallback = (
    <div data-testid="error-boundary-fallback" className="h-full flex items-center justify-center bg-slate-950 text-slate-50">
      <div className="max-w-md px-6">
        <ErrorFallback
          message="Something went wrong"
          detail="The app encountered an unexpected error. Your data is safe — try refreshing."
          onRetry={retry}
          retryLabel="Try again"
          iconSize="h-12 w-12"
          secondaryAction={{ label: "Reload page", onClick: () => window.location.reload() }}
        />
      </div>
    </div>
  );

  return (
    <RclErrorBoundary resetKeys={[resetKey]} fallback={fallback} onError={onError}>
      {children}
    </RclErrorBoundary>
  );
}

export { AppErrorBoundary as ErrorBoundary };
