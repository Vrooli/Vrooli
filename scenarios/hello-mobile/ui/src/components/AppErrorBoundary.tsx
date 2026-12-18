import { useState, type ReactNode } from "react";
import type { ErrorInfo } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { ErrorState } from "@vrooli/react-component-library/ErrorState/1";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Props = {
  children: ReactNode;
  fallback?: ReactNode;
  onError?: (error: Error, info: ErrorInfo) => void;
};

export function AppErrorBoundary({ children, fallback, onError }: Props) {
  const { t } = useTranslation();
  const [retryKey, setRetryKey] = useState(0);
  const defaultFallback = (
    <div data-testid={selectors.errorBoundary.root}>
      <ErrorState
        title={t(strings.errorBoundary.title)}
        message={t(strings.errorBoundary.message)}
        actions={
          <Button
            data-testid={selectors.errorBoundary.retryButton}
            onClick={() => setRetryKey((key) => key + 1)}
          >
            {t(strings.errorBoundary.retry)}
          </Button>
        }
      />
    </div>
  );

  return (
    <ErrorBoundary
      key={retryKey}
      resetKeys={[]}
      onError={onError}
      fallback={fallback !== undefined ? fallback : defaultFallback}
    >
      {children}
    </ErrorBoundary>
  );
}
