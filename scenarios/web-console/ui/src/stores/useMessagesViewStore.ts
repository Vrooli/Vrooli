import { create } from "zustand";
import { READER_FONT_DEFAULT } from "@vrooli/file-viewer";
import { persist } from "zustand/middleware";
import type { MessageFilterState } from "../components/MessageJumpList.helpers";

/** The conversation view beneath any workspace tool. */
export type PaneViewMode = "terminal" | "messages";

/**
 * Where the reader left a session's Messages list: the top visible message,
 * how far that message's top sits above the viewport top, and whether the
 * list was following new content. `topSequence` lets restore page the message
 * in when it is outside the loaded window.
 */
export interface MessagesPosition {
  topEventId: string;
  topSequence: number;
  offsetPx: number;
  follow: boolean;
  savedAt: number;
  filters?: MessageFilterState;
}

/** Positions older than this are dropped when the store hydrates. */
export const MESSAGES_POSITION_TTL_MS = 30 * 24 * 60 * 60 * 1000;

/**
 * The reader open in a session's pane: the reply it shows, and the newest
 * sequence it has accounted for, so replies arriving later read as new.
 */
export interface OpenReader {
  eventId: string;
  seenThrough: number;
}

export type AttentionTarget =
  | { sessionId: string; kind: "reply"; eventId: string; sequence: number }
  | { sessionId: string; kind: "prompt" };

interface MessagesViewState {
  viewModes: Record<string, PaneViewMode>;
  positions: Record<string, MessagesPosition>;
  /** One persisted text size shared by the list and reader. */
  messagesFontSize: number;
  /** Open readers by session. Kept while the page lives (a tab switch
   *  remounts the pane), never across a reload. */
  readers: Record<string, OpenReader>;
  attentionTarget: AttentionTarget | null;
  attentionReturns: Record<string, MessagesPosition>;
  /** A request to open the message export selection flow for one session. */
  exportSelectionRequest: { sessionId: string; id: number } | null;
}

interface MessagesViewActions {
  setViewMode: (sessionId: string, mode: PaneViewMode) => void;
  savePosition: (sessionId: string, position: Omit<MessagesPosition, "savedAt">) => void;
  setMessagesFontSize: (size: number) => void;
  setAttentionReturn: (sessionId: string, position: MessagesPosition | null) => void;
  completeAttentionReturn: (sessionId: string, expected: MessagesPosition, filters?: MessageFilterState) => void;
  setAttentionTarget: (target: AttentionTarget | null) => void;
  /** Opens (or moves) a session's reader; null closes it. */
  setReader: (sessionId: string, reader: OpenReader | null) => void;
  /** Opens the message export selection flow the next time the session's messages are visible. */
  requestExportSelection: (sessionId: string) => void;
  consumeExportSelectionRequest: (id: number) => void;
  /** Drops everything remembered for a session; called when it is deleted. */
  forget: (sessionId: string) => void;
}

export function pruneStalePositions<T extends MessagesPosition>(
  positions: Record<string, T>,
  now: number,
): Record<string, T> {
  return Object.fromEntries(
    Object.entries(positions).filter(([, position]) => now - position.savedAt <= MESSAGES_POSITION_TTL_MS),
  );
}

/**
 * Per-session Messages view memory that survives reloads: the pane's view
 * mode and the reader's place in the list. Kept apart from the workspace
 * store so it has its own small migration ladder and can be forgotten per
 * session.
 */
export const useMessagesViewStore = create<MessagesViewState & MessagesViewActions>()(
  persist(
    (set) => ({
      viewModes: {},
      positions: {},
      messagesFontSize: READER_FONT_DEFAULT,
      readers: {},
      attentionTarget: null,
      attentionReturns: {},
      exportSelectionRequest: null,
      requestExportSelection: (sessionId) => set((state) => ({
        exportSelectionRequest: { sessionId, id: (state.exportSelectionRequest?.id ?? 0) + 1 },
      })),
      consumeExportSelectionRequest: (id) => set((state) => (
        state.exportSelectionRequest?.id === id ? { exportSelectionRequest: null } : state
      )),
      setAttentionReturn: (sessionId, position) => set(state => {
        const attentionReturns = { ...state.attentionReturns };
        if (position) attentionReturns[sessionId] = position;
        else delete attentionReturns[sessionId];
        return { attentionReturns };
      }),
      completeAttentionReturn: (sessionId, expected, filters = expected.filters) => set(state => {
        if (state.attentionReturns[sessionId] !== expected) return state;
        const attentionReturns = { ...state.attentionReturns };
        delete attentionReturns[sessionId];
        return {
          attentionReturns,
          positions: {
            ...state.positions,
            [sessionId]: { ...expected, filters, follow: false, savedAt: Date.now() },
          },
        };
      }),
      setAttentionTarget: (target) => set({ attentionTarget: target }),
      setViewMode: (sessionId, mode) => { set((state) => ({ viewModes: { ...state.viewModes, [sessionId]: mode } })); },
      savePosition: (sessionId, position) => {
        set((state) => ({ positions: { ...state.positions, [sessionId]: { ...position, savedAt: Date.now() } } }));
      },
      setMessagesFontSize: (size) => { set({ messagesFontSize: size }); },
      setReader: (sessionId, reader) => {
        set((state) => {
          const others = Object.fromEntries(Object.entries(state.readers).filter(([id]) => id !== sessionId));
          return { readers: reader ? { ...others, [sessionId]: reader } : others };
        });
      },
      forget: (sessionId) => {
        set((state) => ({
          viewModes: Object.fromEntries(Object.entries(state.viewModes).filter(([id]) => id !== sessionId)),
          positions: Object.fromEntries(Object.entries(state.positions).filter(([id]) => id !== sessionId)),
          attentionReturns: Object.fromEntries(Object.entries(state.attentionReturns).filter(([id]) => id !== sessionId)),
          readers: Object.fromEntries(Object.entries(state.readers).filter(([id]) => id !== sessionId)),
          attentionTarget: state.attentionTarget?.sessionId === sessionId ? null : state.attentionTarget,
          exportSelectionRequest: state.exportSelectionRequest?.sessionId === sessionId ? null : state.exportSelectionRequest,
        }));
      },
    }),
    {
      name: "wc-messages-view",
      version: 3,
      migrate: (persisted, version) => {
        const state = (persisted ?? {}) as Record<string, unknown>;
        if (version < 1) {
          // Version 0 predates positions: keep its view modes, remember no place.
          state.viewModes ??= {};
          state.positions ??= {};
        }
        if (version < 2) {
          const legacy = state.readerFontSize;
          state.messagesFontSize = typeof legacy === "number" ? legacy : READER_FONT_DEFAULT;
          delete state.readerFontSize;
        }
        if (version < 3 && state.viewModes && typeof state.viewModes === "object") {
          state.viewModes = Object.fromEntries(Object.entries(state.viewModes).map(([sessionId, mode]) => [
            sessionId, mode === "messages" ? "messages" : "terminal",
          ]));
        }
        return state as unknown as MessagesViewState & MessagesViewActions;
      },
      partialize: (state) => ({
        viewModes: state.viewModes, positions: state.positions,
        attentionReturns: state.attentionReturns, messagesFontSize: state.messagesFontSize,
      }),
      merge: (persisted, current) => {
        const state = (persisted ?? {}) as Partial<MessagesViewState>;
        const now = Date.now();
        return {
          ...current,
          viewModes: state.viewModes ?? current.viewModes,
          positions: pruneStalePositions(state.positions ?? {}, now),
          attentionReturns: pruneStalePositions(state.attentionReturns ?? {}, now),
          messagesFontSize: typeof state.messagesFontSize === "number" ? state.messagesFontSize : current.messagesFontSize,
        };
      },
    },
  ),
);
