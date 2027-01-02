import {
  ErrorBoundary,
  type ErrorBoundaryProps,
} from "@vrooli/react-component-library/ErrorBoundary/1";
import { isStaleChunkError } from "@vrooli/api-base";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Props = Pick<ErrorBoundaryProps, "children" | "fallback" | "onError" | "resetKeys">;

export function AppErrorBoundary({ children, fallback, onError, resetKeys = [] }: Props) {
  const { t } = useTranslation();
  return (
    <ErrorBoundary
      resetKeys={resetKeys}
      fallback={fallback}
      onError={onError}
      onRetry={(error) => {
        // React.lazy retains a rejected import. A normal component retry
        // cannot fetch the new build's file names.
        if (isStaleChunkError(error) || error?.message.includes("Unable to preload CSS")) {
          window.location.reload();
        }
      }}
      title={t(strings.errorBoundary.title)}
      message={t(strings.errorBoundary.message)}
    >
      {children}
    </ErrorBoundary>
  );
}

export { AppErrorBoundary as ErrorBoundary };
