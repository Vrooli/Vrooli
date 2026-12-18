import { useState, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { Button } from "@vrooli/react-component-library/Button/2";

interface Props {
  children: ReactNode;
  fallback?: ReactNode;
  sectionName?: string;
  onError?: (error: Error, errorInfo: ErrorInfo) => void;
  showHomeButton?: boolean;
}

export function AppErrorBoundary({
  children,
  fallback,
  sectionName,
  onError: reportError,
  showHomeButton = false,
}: Props) {
  const [error, setError] = useState<Error | null>(null);
  const [resetKey, setResetKey] = useState(0);
  const retry = () => {
    setError(null);
    setResetKey((key) => key + 1);
  };
  const handleError = (caught: Error, info: ErrorInfo) => {
    console.error(
      `[ErrorBoundary${sectionName ? `: ${sectionName}` : ""}]`,
      caught.message,
      { componentStack: info.componentStack, error: caught },
    );
    setError(caught);
    reportError?.(caught, info);
  };
  const goHome = () => {
    const url = new URL(window.location.href);
    url.searchParams.set("view", "inventory");
    url.searchParams.delete("scenario");
    url.searchParams.delete("doc");
    window.location.href = url.toString();
  };
  const label = sectionName ? `in ${sectionName}` : "";
  const recovery = fallback ?? (error ? (
    <ErrorState
      title={`Something went wrong ${label}`}
      message="An unexpected error occurred. You can try again, or return to the scenario inventory if the problem persists."
      detail={import.meta.env.DEV ? error.message : undefined}
      detailLabel="Error details (dev only)"
      actions={
        <>
          <Button type="button" variant="outline" onClick={retry}>Try Again</Button>
          {showHomeButton && <Button type="button" variant="ghost" onClick={goHome}>Go to Inventory</Button>}
        </>
      }
    />
  ) : null);

  return (
    <RclErrorBoundary resetKeys={[resetKey]} fallback={recovery} onError={handleError}>
      {children}
    </RclErrorBoundary>
  );
}

export function SectionErrorBoundary({
  children,
  name,
  onError,
}: {
  children: ReactNode;
  name: string;
  onError?: (error: Error, errorInfo: ErrorInfo) => void;
}) {
  return (
    <AppErrorBoundary sectionName={name} showHomeButton onError={onError}>
      {children}
    </AppErrorBoundary>
  );
}

export { AppErrorBoundary as ErrorBoundary };
