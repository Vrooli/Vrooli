import { useCallback, useRef, useState } from 'react';

/** Run one async action at a time; the ref closes the same-tick double-submit gap. */
export function useSingleFlightAction(action: () => void | Promise<void>) {
  const inFlight = useRef(false);
  const [pending, setPending] = useState(false);
  const run = useCallback(async () => {
    if (inFlight.current) return;
    inFlight.current = true;
    setPending(true);
    try {
      await action();
    } finally {
      inFlight.current = false;
      setPending(false);
    }
  }, [action]);

  return { pending, run };
}
