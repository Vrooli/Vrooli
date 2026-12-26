import { AsyncBoundary, type AsyncBoundaryProps } from "./AsyncBoundary";

/** Supplies the retry callback args cannot carry, and pins the timing and network inputs so a story is deterministic. */
export function Retryable({ args }: { args: Omit<AsyncBoundaryProps, "retry"> }) {
  return <AsyncBoundary {...args} retry={() => undefined} detectOffline={false} loadingDelay={0} />;
}
