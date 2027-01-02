import { createContext, useContext } from 'react';

/** True when the route is showing another machine with read-only access. */
export const RemoteReadOnlyContext = createContext(false);

export function useRemoteReadOnly(): boolean {
  return useContext(RemoteReadOnlyContext);
}
