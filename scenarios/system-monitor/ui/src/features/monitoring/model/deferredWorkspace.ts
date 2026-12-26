export type WorkspaceId = 'infrastructure-workspace' | 'investigations-workspace';

export type DeferredWorkspaceState =
  | { kind: 'closed' }
  | { kind: 'loading' | 'ready' | 'failed'; id: WorkspaceId; announce: boolean };

export type DeferredWorkspaceAction =
  | { type: 'open'; id: WorkspaceId; announce: boolean }
  | { type: 'mounted'; id: WorkspaceId }
  | { type: 'failed'; id: WorkspaceId }
  | { type: 'dismiss-announcement' };

export function isWorkspaceId(value: string): value is WorkspaceId {
  return value === 'infrastructure-workspace' || value === 'investigations-workspace';
}

/** Owns the only legal transitions for a deferred Overview workspace. */
export function deferredWorkspaceReducer(
  state: DeferredWorkspaceState,
  action: DeferredWorkspaceAction,
): DeferredWorkspaceState {
  switch (action.type) {
    case 'open':
      return { kind: 'loading', id: action.id, announce: action.announce };
    case 'mounted':
      return state.kind === 'loading' && state.id === action.id
        ? { kind: 'ready', id: action.id, announce: state.announce }
        : state;
    case 'failed':
      return state.kind === 'loading' && state.id === action.id
        ? { kind: 'failed', id: action.id, announce: state.announce }
        : state;
    case 'dismiss-announcement':
      return state.kind !== 'closed' && state.announce
        ? { ...state, announce: false }
        : state;
  }
}
