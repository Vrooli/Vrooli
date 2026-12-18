import { useState, type ReactNode, type ErrorInfo } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { Button } from "@vrooli/react-component-library/Button/2";

type Props = { children: ReactNode; fallbackMessage?: string };

export function AppErrorBoundary({ children, fallbackMessage }: Props) {
  const [resetKey, setResetKey] = useState(0);
  const retry = () => setResetKey((key) => key + 1);
  const onError = (error: Error, info: ErrorInfo) => {
    console.error("[ErrorBoundary] Uncaught render error:", error, info.componentStack);
  };
  const fallback = (
    <ErrorState
      title={fallbackMessage ?? "Something went wrong"}
      message="An unexpected error occurred while rendering this section."
      actions={<Button onClick={retry}>Try Again</Button>}
    />
  );
  return (
    <RclErrorBoundary
      resetKeys={[resetKey]}
      fallback={fallback}
      onError={onError}
      title={fallbackMessage ?? "Something went wrong"}
      message="An unexpected error occurred while rendering this section."
    >
      {children}
    </RclErrorBoundary>
  );
}

export { AppErrorBoundary as ErrorBoundary };
