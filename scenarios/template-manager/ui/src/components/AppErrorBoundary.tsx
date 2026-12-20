import {
  ErrorBoundary,
  type ErrorBoundaryProps,
} from "@vrooli/react-component-library/ErrorBoundary/1";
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

export { AppErrorBoundary as ErrorBoundary };
