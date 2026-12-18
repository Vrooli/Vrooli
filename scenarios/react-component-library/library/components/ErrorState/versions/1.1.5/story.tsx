import { ErrorState, type ErrorStateProps } from "./ErrorState";

type StoryProps = { args: Omit<ErrorStateProps, "onRetry" | "actions" | "children"> };

/** A failure the caller can retry: the retry callback cannot travel in args. */
export function Retryable({ args }: StoryProps) {
  return <ErrorState {...args} onRetry={() => undefined} />;
}

/** A failure with an extra recovery action beyond retry, which is slot content. */
export function WithAction({ args }: StoryProps) {
  return (
    <ErrorState
      {...args}
      actions={
        <button type="button" data-testid="story-error-action">
          Re-apply profile
        </button>
      }
    />
  );
}
