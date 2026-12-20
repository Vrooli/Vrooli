import { selectors } from "../consts/selectors";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ErrorState as RclErrorState } from "@vrooli/react-component-library/ErrorState/1";

export interface ErrorStateProps {
  /** Pre-translated title. */
  title: string;
  /** Pre-translated message body (e.g. via decodeApiError). */
  message: string;
  /** Pre-translated retry label. If undefined, no retry affordance renders. */
  retryLabel?: string;
  /** Retry handler; required when retryLabel is set. */
  onRetry?: () => void;
  className?: string;
}

export function RequestErrorNotice({ title, message, retryLabel, onRetry, className }: ErrorStateProps) {
  const retryAction = retryLabel && onRetry ? (
    <Button
      data-testid={selectors.shared.errorState.retryButton}
      variant="ghost"
      size="sm"
      onClick={onRetry}
    >
      {retryLabel}
    </Button>
  ) : null;

  return (
    <div data-testid={selectors.shared.errorState.root}>
      <RclErrorState
        className={className}
        title={<span data-testid={selectors.shared.errorState.title}>{title}</span>}
        message={<span data-testid={selectors.shared.errorState.message}>{message}</span>}
        actions={retryAction}
      />
    </div>
  );
}
