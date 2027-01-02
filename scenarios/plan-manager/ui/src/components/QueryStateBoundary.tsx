import { type ReactNode } from "react";
import { AsyncBoundary as RclAsyncBoundary } from "@vrooli/react-component-library/AsyncBoundary/1";
import { EmptyState as RclEmptyState } from "@vrooli/react-component-library/EmptyState/1";
import { ErrorState as RclErrorState } from "@vrooli/react-component-library/ErrorState/1";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { errorMessage } from "../lib/errorMessage";

/**
 * Maps query data into the released loading, error, and empty-state assets.
 */
export interface QueryStateBoundaryProps {
  isLoading: boolean;
  error: unknown;
  /** When true, render the empty state instead of children. */
  isEmpty?: boolean;
  /** Test id applied to whichever state element renders. */
  testIdPrefix: string;
  /** Optional override copy for the empty state. */
  emptyLabel?: string;
  children: ReactNode;
}

export function QueryStateBoundary({
  isLoading,
  error,
  isEmpty,
  testIdPrefix,
  emptyLabel,
  children,
}: QueryStateBoundaryProps) {
  const { t } = useTranslation();

  if (isLoading) return (
    <div data-testid={`${testIdPrefix}-${selectors.asyncSuffix.loading}`}>
      <RclAsyncBoundary
        status="pending"
        detectOffline={false}
        loadingDelay={0}
        loadingLabel={t(strings.common.loading)}
        loadingDetail=""
      />
    </div>
  );

  if (error) {
    const message = errorMessage(error, t);
    return (
      <div data-testid={`${testIdPrefix}-${selectors.asyncSuffix.error}`}>
        <RclErrorState title={message} message="" />
      </div>
    );
  }

  if (isEmpty) {
    return (
      <div data-testid={`${testIdPrefix}-${selectors.asyncSuffix.empty}`}>
        <RclEmptyState title={emptyLabel ?? t(strings.common.empty)} density="compact" />
      </div>
    );
  }

  return <>{children}</>;
}
