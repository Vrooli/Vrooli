import { useState, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { logActionFailure } from "../lib/errors";
import ErrorBoundaryFallback from "./ErrorBoundaryFallback";

type Props = { region: string; fallback?: ReactNode; children: ReactNode };

export function AppErrorBoundary({ region, fallback, children }: Props) {
  const [error, setError] = useState<Error | null>(null);
  const [resetKey, setResetKey] = useState(0);
  const reset = () => {
    setError(null);
    setResetKey((key) => key + 1);
  };
  const onError = (caught: Error, info: ErrorInfo) => {
    logActionFailure("ui.render.boundary", caught, {
      region,
      component_stack: info.componentStack?.slice(0, 4096) ?? "",
    });
    setError(caught);
  };
  const recovery = fallback ?? (error ? (
    <ErrorBoundaryFallback region={region} message={error.message} onReset={reset} />
  ) : null);

  return (
    <RclErrorBoundary resetKeys={[resetKey]} fallback={recovery} onError={onError}>
      {children}
    </RclErrorBoundary>
  );
}

export { AppErrorBoundary as default };
