import { useSyncExternalStore } from 'react';

const query = () => window.matchMedia('(max-width: 760px)');

function subscribe(changed: () => void): () => void {
  const list = query();
  list.addEventListener('change', changed);
  return () => { list.removeEventListener('change', changed); };
}

/** A phone, where a day's track is too small to press. */
export const useNarrow = (): boolean => useSyncExternalStore(subscribe, () => query().matches);
