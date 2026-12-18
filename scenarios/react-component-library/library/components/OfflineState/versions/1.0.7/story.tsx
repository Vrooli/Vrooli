import { OfflineState, type OfflineStateProps } from "./OfflineState";

/** An offline state the caller can retry: the retry callback cannot travel in args. */
export function Retryable({ args }: { args: Omit<OfflineStateProps, "onRetry"> }) {
  return <OfflineState {...args} onRetry={() => undefined} />;
}
