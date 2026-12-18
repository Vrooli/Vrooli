import { AsyncPanel, type AsyncPanelProps } from "./AsyncPanel";

/** A retry button appears only when the caller passes a handler, and JSON args cannot carry one. */
export function Retryable({ args }: { args: AsyncPanelProps }) {
  return <AsyncPanel {...args} onRetry={() => undefined} />;
}
