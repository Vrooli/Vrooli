import { describe, expect, it } from 'vitest';
import { deferredWorkspaceReducer, isWorkspaceId } from './deferredWorkspace';

describe('deferredWorkspaceReducer', () => {
  const loading = { kind: 'loading', id: 'investigations-workspace', announce: true } as const;

  it('advances only the matching loading workspace and preserves announcement intent', () => {
    expect(deferredWorkspaceReducer(loading, { type: 'failed', id: 'investigations-workspace' })).toEqual({
      kind: 'failed', id: 'investigations-workspace', announce: true,
    });
    expect(deferredWorkspaceReducer(loading, { type: 'failed', id: 'infrastructure-workspace' })).toBe(loading);
    expect(deferredWorkspaceReducer(loading, { type: 'mounted', id: 'investigations-workspace' })).toEqual({
      kind: 'ready', id: 'investigations-workspace', announce: true,
    });
  });

  it('ignores late mount and timeout events after the workspace is ready or closed', () => {
    const ready = { kind: 'ready', id: 'investigations-workspace', announce: false } as const;
    const closed = { kind: 'closed' } as const;
    expect(deferredWorkspaceReducer(ready, { type: 'failed', id: 'investigations-workspace' })).toBe(ready);
    expect(deferredWorkspaceReducer(closed, { type: 'failed', id: 'investigations-workspace' })).toBe(closed);
    expect(deferredWorkspaceReducer(closed, { type: 'mounted', id: 'investigations-workspace' })).toBe(closed);
  });

  it('dismisses announcement intent without changing lifecycle state', () => {
    expect(deferredWorkspaceReducer(loading, { type: 'dismiss-announcement' })).toEqual({
      ...loading, announce: false,
    });
    expect(deferredWorkspaceReducer({ kind: 'closed' }, { type: 'dismiss-announcement' })).toEqual({ kind: 'closed' });
  });

  it('accepts only the known deferred destinations from the URL', () => {
    expect(isWorkspaceId('infrastructure-workspace')).toBe(true);
    expect(isWorkspaceId('investigations-workspace')).toBe(true);
    expect(isWorkspaceId('other')).toBe(false);
  });
});
