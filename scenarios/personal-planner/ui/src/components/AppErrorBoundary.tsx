import { useState, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { StandaloneScreen } from "./StandaloneScreen";

type Props = {
  children: ReactNode;
  fallback?: ReactNode;
  onError?: (error: Error, info: ErrorInfo) => void;
};

/** Last line of defence: a render crash anywhere shows a calm card with Try again instead of a blank page. */
export function AppErrorBoundary({ children, fallback, onError }: Props) {
  const { t } = useTranslation();
  const [retryKey, setRetryKey] = useState(0);
  const defaultFallback = (
    <div data-testid={selectors.errorBoundary.root}>
      <StandaloneScreen labelledBy="planner-error-heading">
        <h1 id="planner-error-heading" className="serif">{t(strings.errorBoundary.title)}</h1>
        <p className="muted" role="alert">{t(strings.errorBoundary.message)}</p>
        <button type="button" className="btn" data-testid={selectors.errorBoundary.retryButton} onClick={() => setRetryKey((key) => key + 1)}>
          {t(strings.errorBoundary.retry)}
        </button>
      </StandaloneScreen>
    </div>
  );

  return (
    <ErrorBoundary key={retryKey} resetKeys={[]} onError={onError} fallback={fallback !== undefined ? fallback : defaultFallback}>
      {children}
    </ErrorBoundary>
  );
}
