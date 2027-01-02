import { useEffect, useRef } from 'react';

/** True after commit, and re-armed when StrictMode replays effects. */
export function useMountedRef() {
  const mounted = useRef(false);
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; };
  }, []);
  return mounted;
}
