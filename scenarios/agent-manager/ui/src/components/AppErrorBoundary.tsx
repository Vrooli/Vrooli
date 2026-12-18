import { useState, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { Button } from "@vrooli/react-component-library/Button/2";

type Props = { children: ReactNode; section?: string; fallback?: ReactNode };

export function AppErrorBoundary({ children, section, fallback }: Props) {
  const [error, setError] = useState<Error | null>(null);
  const [resetKey, setResetKey] = useState(0);
  const reset = () => {
    setError(null);
    setResetKey((key) => key + 1);
  };
  const onError = (caught: Error, info: ErrorInfo) => {
    console.error(
      `[ErrorBoundary${section ? `: ${section}` : ""}]`,
      caught,
      info.componentStack,
    );
    setError(caught);
  };
  const recovery = fallback ?? (error ? (
    <div role="alert" className="flex flex-col items-center justify-center gap-4 p-8 text-center">
      <h2 className="text-sm font-semibold">{section ?? "This section"} encountered an error</h2>
      <p className="max-w-md text-xs text-muted-foreground">{error.message}</p>
      <div className="flex gap-2">
        <Button size="sm" onClick={reset}>Retry</Button>
        <Button variant="ghost" size="sm" onClick={() => window.location.reload()}>
          Reload Page
        </Button>
      </div>
    </div>
  ) : null);

  return (
    <RclErrorBoundary resetKeys={[resetKey]} fallback={recovery} onError={onError}>
      {children}
    </RclErrorBoundary>
  );
}

export { AppErrorBoundary as ErrorBoundary };
