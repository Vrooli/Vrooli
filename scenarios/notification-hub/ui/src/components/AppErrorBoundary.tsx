import {
  ErrorBoundary,
  type ErrorBoundaryProps,
} from "@vrooli/react-component-library/ErrorBoundary/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type Props = Pick<ErrorBoundaryProps, "children" | "fallback" | "onError">;

export function AppErrorBoundary({ children, fallback, onError }: Props) {
  const { t } = useTranslation();
  return (
    <ErrorBoundary
      resetKeys={[]}
      fallback={fallback}
      onError={onError}
      title={t(strings.errorBoundary.title)}
      message={t(strings.errorBoundary.message)}
    >
      {children}
    </ErrorBoundary>
  );
}

export function ErrorFallback({ onRetry }: { onRetry: () => void }) {
  const { t } = useTranslation();
  return (
    <div
      data-testid={selectors.errorBoundary.root}
      role="alert"
      className="flex min-h-dvh flex-col items-center justify-center bg-app-background p-6 text-app-foreground"
    >
      <div className="w-full max-w-md rounded-panel border border-app-border bg-app-surface p-6 text-center">
        <h1 className="text-2xl font-semibold">{t(strings.errorBoundary.title)}</h1>
        <p className="mt-3 text-app-muted-foreground">{t(strings.errorBoundary.message)}</p>
        <Button
          data-testid={selectors.errorBoundary.retryButton}
          className="mt-5"
          onClick={onRetry}
        >
          {t(strings.errorBoundary.retry)}
        </Button>
      </div>
    </div>
  );
}

export { AppErrorBoundary as ErrorBoundary };
