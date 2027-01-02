import { useEffect, useSyncExternalStore } from 'react';
import { gate, type SignInState } from './gate';

export const useSignIn = (): SignInState => useSyncExternalStore(gate.subscribe, gate.state);

/** Looks again when the person comes back to this tab, because they may have signed in elsewhere. */
export function useSignedInElsewhere(): void {
  useEffect(() => {
    const look = () => { if (document.visibilityState === 'visible') void gate.lookAgain(); };
    document.addEventListener('visibilitychange', look);
    return () => { document.removeEventListener('visibilitychange', look); };
  }, []);
}
