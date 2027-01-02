import { useDelayedPending } from '@vrooli/react-component-library/useDelayedPending/1';

/** Share the RCL delay while making the indicator disappear in the same render that settles work. */
export function usePendingIndicator(pending: boolean, delay: number): boolean {
  const delayed = useDelayedPending(pending, delay);
  return pending && delayed;
}
