/**
 * Session Store
 *
 * Centralized Zustand store for recording session state.
 * This is the single source of truth for all session-related data,
 * ensuring WebSocket subscriptions and API calls use the correct session ID.
 *
 * Key benefits:
 * - Prevents stale session ID issues after driver restart
 * - Centralizes session validation before WebSocket subscriptions
 * - Provides consistent state access across all recording components
 */

import { create } from 'zustand';
import { subscribeWithSelector } from 'zustand/middleware';
import { getApiBase } from '@/config';
import { timelineEntryId, timelineEntryTimestamp, type ActualViewport } from '../api/schemas';
import type { Page } from '../hooks/usePages';
import type { TimelineEntry } from '../api/schemas';
import type { RetryState } from '../services';
import type { FrameStats } from '../hooks/useFrameStats';

// ============================================================================
// Types
// ============================================================================

/** Page color for visual distinction in multi-tab UI */
export type PageColor =
  | 'bg-[color:var(--color-primary-blue-500)]'
  | 'bg-[color:var(--color-success-green-500)]'
  | 'bg-[color:var(--color-accent-purple-500)]'
  | 'bg-[color:var(--color-warning-orange-500)]'
  | 'bg-[color:var(--color-accent-pink-500)]'
  | 'bg-[color:var(--color-info-cyan-500)]'
  | 'bg-[color:var(--color-warning-yellow-500)]'
  | 'bg-[color:var(--color-danger-red-500)]'
  | 'bg-[color:var(--color-neutral-gray-500)]';

/** Frame dimensions from the stream (bitmap size) */
export interface FrameDimensions {
  width: number;
  height: number;
}

/** Display dimensions (rendered on screen) */
export interface DisplayDimensions {
  width: number;
  height: number;
}

/** Live stream connection metadata displayed in browser chrome. */
export interface StreamConnectionStatus {
  isConnected: boolean;
  isWebSocket: boolean;
  lastFrameTime?: string;
}

// ============================================================================
// Store State Interface
// ============================================================================

interface SessionState {
  // Core session identity
  sessionId: string | null;
  profileId: string | null;
  actualViewport: ActualViewport | null;
  /** Session has been confirmed to exist on the server */
  isValidated: boolean;

  // Lifecycle state
  isCreating: boolean;
  isValidating: boolean;
  error: string | null;
  retryState: RetryState;

  // Pages/Tabs
  pages: Map<string, Page>;
  activePageId: string | null;
  pageColorMap: Map<string, PageColor>;

  // Timeline
  timelineEntries: TimelineEntry[];
  timelineLoading: boolean;
  timelineTotalCount: number;
  timelineHasMore: boolean;

  // Display dimensions (for coordinate mapping)
  frameDimensions: FrameDimensions | null;
  displayDimensions: DisplayDimensions | null;

  // Live preview metadata (kept out of RecordingSession React state)
  recordingPageTitle: string;
  recordingFrameStats: FrameStats | null;
  connectionStatus: StreamConnectionStatus | null;
}

// ============================================================================
// Store Actions Interface
// ============================================================================

interface SessionActions {
  // Session lifecycle
  setSession: (data: {
    sessionId: string;
    profileId?: string | null;
    actualViewport?: ActualViewport | null;
  }) => void;
  /** Validate that a session exists on the server before subscribing */
  validateSession: (sessionId: string, options?: { profileId?: string | null; signal?: AbortSignal }) => Promise<boolean>;
  clearSession: () => void;
  /** An opaque owner can retire its own loading flag without clearing a successor's. */
  setIsCreating: (isCreating: boolean, owner?: object) => void;
  setIsValidating: (isValidating: boolean) => void;
  setError: (error: string | null) => void;
  setRetryState: (retryState: Partial<RetryState>) => void;
  /** Update session ID without full session data (e.g., from URL) */
  setSessionId: (sessionId: string | null) => void;
  /** Mark session as validated (when we know it's valid from another source) */
  markValidated: () => void;

  // Pages/Tabs
  setPages: (pages: Map<string, Page>) => void;
  addPage: (page: Page) => void;
  updatePage: (pageId: string, updates: Partial<Page>) => void;
  removePage: (pageId: string) => void;
  setActivePageId: (pageId: string | null) => void;
  updatePageColorMap: (pages: Page[]) => void;

  // Timeline
  setTimelineEntries: (entries: TimelineEntry[]) => void;
  addTimelineEntry: (entry: TimelineEntry) => void;
  setTimelineLoading: (loading: boolean) => void;
  setTimelineMeta: (meta: { totalCount?: number; hasMore?: boolean }) => void;
  clearTimeline: () => void;

  // Display dimensions
  setFrameDimensions: (dims: FrameDimensions | null) => void;
  setDisplayDimensions: (dims: DisplayDimensions | null) => void;

  // Live preview metadata
  setRecordingPageTitle: (title: string) => void;
  setRecordingFrameStats: (stats: FrameStats | null) => void;
  setConnectionStatus: (status: StreamConnectionStatus | null) => void;
  clearLivePreviewMetadata: () => void;
}

type SessionStore = SessionState & SessionActions;

// ============================================================================
// Constants
// ============================================================================

const PAGE_COLORS: PageColor[] = [
  'bg-[color:var(--color-primary-blue-500)]',
  'bg-[color:var(--color-success-green-500)]',
  'bg-[color:var(--color-accent-purple-500)]',
  'bg-[color:var(--color-warning-orange-500)]',
  'bg-[color:var(--color-accent-pink-500)]',
  'bg-[color:var(--color-info-cyan-500)]',
  'bg-[color:var(--color-warning-yellow-500)]',
  'bg-[color:var(--color-danger-red-500)]',
  'bg-[color:var(--color-neutral-gray-500)]',
];

const initialRetryState: RetryState = {
  inCooldown: false,
  maxRetriesExceeded: false,
  nextRetryAt: null,
  attempts: 0,
};

const initialState: SessionState = {
  sessionId: null,
  profileId: null,
  actualViewport: null,
  isValidated: false,
  isCreating: false,
  isValidating: false,
  error: null,
  retryState: initialRetryState,
  pages: new Map(),
  activePageId: null,
  pageColorMap: new Map(),
  timelineEntries: [],
  timelineLoading: false,
  timelineTotalCount: 0,
  timelineHasMore: false,
  frameDimensions: null,
  displayDimensions: null,
  recordingPageTitle: '',
  recordingFrameStats: null,
  connectionStatus: null,
};

// ============================================================================
// Store Implementation
// ============================================================================

export const useSessionStore = create<SessionStore>()(
  subscribeWithSelector((set, get) => {
    let validationGeneration = 0;
    let validationController: AbortController | null = null;
    let creationOwner: object | undefined;
    const retireValidation = () => {
      validationGeneration += 1;
      validationController?.abort();
      validationController = null;
    };
    return {
    ...initialState,

    // ========================================================================
    // Session Lifecycle Actions
    // ========================================================================

    setSession: (data) => {
      retireValidation();
      creationOwner = undefined;
      console.log('[sessionStore] setSession called:', {
        sessionId: data.sessionId,
        profileId: data.profileId ?? null,
        isValidated: true,
      });
      return set({
        sessionId: data.sessionId,
        profileId: data.profileId ?? null,
        actualViewport: data.actualViewport ?? null,
        isValidated: true,
        isCreating: false,
        isValidating: false,
        error: null,
      });
    },

    validateSession: async (sessionId: string, options?: { profileId?: string | null; signal?: AbortSignal }) => {
      if (options?.signal?.aborted) return false;
      const state = get();

      console.log('[sessionStore] validateSession called:', {
        sessionId,
        currentSessionId: state.sessionId,
        currentIsValidated: state.isValidated,
      });

      // Already validated this session
      if (state.sessionId === sessionId && state.isValidated) {
        retireValidation();
        set({ isValidating: false });
        console.log('[sessionStore] Session already validated, skipping');
        return true;
      }

      retireValidation();
      const generation = validationGeneration;
      const controller = new AbortController();
      validationController = controller;
      const isCurrent = () => generation === validationGeneration && !controller.signal.aborted;
      const retireFromCaller = () => {
        if (!isCurrent()) return;
        retireValidation();
        set({ isValidating: false });
      };
      options?.signal?.addEventListener('abort', retireFromCaller, { once: true });

      set({ isValidating: true, error: null });

      try {
        const apiUrl = getApiBase();
        const res = await fetch(`${apiUrl}/recordings/live/${sessionId}/pages`, { signal: controller.signal });
        if (!isCurrent()) return false;
        const isValid = res.ok;

        console.log('[sessionStore] Validation result:', { sessionId, isValid, status: res.status });

        if (isValid) {
          set({
            sessionId,
            ...(options?.profileId !== undefined ? { profileId: options.profileId } : {}),
            isValidated: true,
            isValidating: false,
            error: null,
          });
        } else {
          set({
            isValidated: false,
            isValidating: false,
            // Don't set error here - caller may want to create a new session
          });
        }

        return isValid;
      } catch (err) {
        if (!isCurrent()) return false;
        console.error('[sessionStore] Session validation failed:', err);
        set({
          isValidated: false,
          isValidating: false,
        });
        return false;
      } finally {
        options?.signal?.removeEventListener('abort', retireFromCaller);
        if (isCurrent()) validationController = null;
      }
    },

    clearSession: () => {
      retireValidation();
      creationOwner = undefined;
      console.log('[sessionStore] clearSession called - resetting to initial state');
      return set(initialState);
    },

    setIsCreating: (isCreating, owner) => {
      if (!isCreating && owner !== undefined && creationOwner !== owner) return;
      creationOwner = isCreating ? owner : undefined;
      set({ isCreating });
    },

    setIsValidating: (isValidating) => set({ isValidating }),

    setError: (error) => set({ error }),

    setRetryState: (retryState) =>
      set((s) => ({
        retryState: { ...s.retryState, ...retryState },
      })),

    setSessionId: (sessionId) => {
      retireValidation();
      set({
        sessionId,
        isValidated: false, // Need to validate when setting from URL
        isValidating: false,
      });
    },

    markValidated: () => {
      retireValidation();
      set({ isValidated: true, isValidating: false });
    },

    // ========================================================================
    // Pages/Tabs Actions
    // ========================================================================

    setPages: (pages) => set({ pages }),

    addPage: (page) =>
      set((s) => {
        const next = new Map(s.pages);
        next.set(page.id, page);
        return { pages: next };
      }),

    updatePage: (pageId, updates) =>
      set((s) => {
        const existing = s.pages.get(pageId);
        if (!existing) return {};

        const next = new Map(s.pages);
        next.set(pageId, { ...existing, ...updates });
        return { pages: next };
      }),

    removePage: (pageId) =>
      set((s) => {
        const next = new Map(s.pages);
        next.delete(pageId);
        return { pages: next };
      }),

    setActivePageId: (activePageId) => set({ activePageId }),

    updatePageColorMap: (pages) => {
      const defaultColor = PAGE_COLORS[0] ?? 'bg-[color:var(--color-neutral-gray-500)]';
      const map = new Map<string, PageColor>();

      // Sort by creation time for consistent color assignment
      const sortedPages = [...pages].sort(
        (a, b) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime()
      );

      sortedPages.forEach((page, index) => {
        const color = PAGE_COLORS[index % PAGE_COLORS.length];
        map.set(page.id, color ?? defaultColor);
      });

      set({ pageColorMap: map });
    },

    // ========================================================================
    // Timeline Actions
    // ========================================================================

    setTimelineEntries: (timelineEntries) => set({ timelineEntries }),

    addTimelineEntry: (entry) =>
      set((s) => {
        // Check if entry already exists
        if (s.timelineEntries.some((e) => timelineEntryId(e) === timelineEntryId(entry))) {
          return {};
        }

        const updated = [...s.timelineEntries, entry];
        // Sort by timestamp
        updated.sort(
          (a, b) => new Date(timelineEntryTimestamp(a)).getTime() - new Date(timelineEntryTimestamp(b)).getTime()
        );

        return {
          timelineEntries: updated,
          timelineTotalCount: s.timelineTotalCount + 1,
        };
      }),

    setTimelineLoading: (timelineLoading) => set({ timelineLoading }),

    setTimelineMeta: (meta) =>
      set((s) => ({
        timelineTotalCount: meta.totalCount ?? s.timelineTotalCount,
        timelineHasMore: meta.hasMore ?? s.timelineHasMore,
      })),

    clearTimeline: () =>
      set({
        timelineEntries: [],
        timelineLoading: false,
        timelineTotalCount: 0,
        timelineHasMore: false,
      }),

    // ========================================================================
    // Display Dimensions Actions
    // ========================================================================

    setFrameDimensions: (frameDimensions) => set({ frameDimensions }),

    setDisplayDimensions: (displayDimensions) => set({ displayDimensions }),

    // ========================================================================
    // Live Preview Metadata Actions
    // ========================================================================

    setRecordingPageTitle: (recordingPageTitle) =>
      set((s) => (s.recordingPageTitle === recordingPageTitle ? {} : { recordingPageTitle })),

    setRecordingFrameStats: (recordingFrameStats) => set({ recordingFrameStats }),

    setConnectionStatus: (connectionStatus) =>
      set((s) => {
        const current = s.connectionStatus;
        if (
          current?.isConnected === connectionStatus?.isConnected &&
          current?.isWebSocket === connectionStatus?.isWebSocket &&
          current?.lastFrameTime === connectionStatus?.lastFrameTime
        ) {
          return {};
        }
        return { connectionStatus };
      }),

    clearLivePreviewMetadata: () =>
      set({
        recordingPageTitle: '',
        recordingFrameStats: null,
        connectionStatus: null,
      }),
    };
  })
);

// ============================================================================
// Selector Hooks
// ============================================================================

/** Get current session ID */
export const useSessionId = () => useSessionStore((s) => s.sessionId);

/** Check if session is validated (confirmed to exist on server) */
export const useIsSessionValidated = () => useSessionStore((s) => s.isValidated);

/** Check if session is being created */
export const useIsCreatingSession = () => useSessionStore((s) => s.isCreating);

/** Check if session is being validated */
export const useIsValidatingSession = () => useSessionStore((s) => s.isValidating);

/** Get session error */
export const useSessionError = () => useSessionStore((s) => s.error);

/** Get retry state for UI feedback */
export const useRetryState = () => useSessionStore((s) => s.retryState);

/** Get actual viewport from session */
export const useActualViewport = () => useSessionStore((s) => s.actualViewport);

/** Get pages map */
export const usePages = () => useSessionStore((s) => s.pages);

/** Get pages as sorted array */
export const usePageList = () =>
  useSessionStore((s) => {
    const list = Array.from(s.pages.values());
    list.sort((a, b) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime());
    return list;
  });

/** Get open (not closed) pages */
export const useOpenPages = () =>
  useSessionStore((s) => {
    const list = Array.from(s.pages.values()).filter((p) => p.status === 'active');
    list.sort((a, b) => new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime());
    return list;
  });

/** Get active page ID */
export const useActivePageId = () => useSessionStore((s) => s.activePageId);

/** Get active page object */
export const useActivePage = () =>
  useSessionStore((s) => (s.activePageId ? s.pages.get(s.activePageId) ?? null : null));

/** Get page color map */
export const usePageColorMap = () => useSessionStore((s) => s.pageColorMap);

/** Get timeline entries */
export const useTimelineEntries = () => useSessionStore((s) => s.timelineEntries);

/** Check if timeline is loading */
export const useTimelineLoading = () => useSessionStore((s) => s.timelineLoading);

/** Get frame dimensions */
export const useFrameDimensions = () => useSessionStore((s) => s.frameDimensions);

/** Get display dimensions */
export const useDisplayDimensions = () => useSessionStore((s) => s.displayDimensions);

/** Get recording page title for browser chrome */
export const useRecordingPageTitle = () => useSessionStore((s) => s.recordingPageTitle);

/** Get recording frame stats for browser chrome */
export const useRecordingFrameStats = () => useSessionStore((s) => s.recordingFrameStats);

/** Get recording stream connection status */
export const useRecordingConnectionStatus = () => useSessionStore((s) => s.connectionStatus);

/** Get combined session/validation state for components that need both */
export const useSessionState = () =>
  useSessionStore((s) => ({
    sessionId: s.sessionId,
    isValidated: s.isValidated,
    isCreating: s.isCreating,
    isValidating: s.isValidating,
    error: s.error,
  }));
