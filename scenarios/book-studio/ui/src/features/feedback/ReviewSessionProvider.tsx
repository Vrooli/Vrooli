import { useCallback, useEffect, useMemo, useReducer, useRef, useState, type ReactNode } from "react";

import { deleteAttachment, uploadAttachment } from "../../api/studio";
import { newKey, type DraftMark } from "./marks";
import { draftHasContent, SessionContext, type DraftFile, type FeedbackDraft, type ReviewSession, type ShownMark } from "./session";

const EMPTY: FeedbackDraft = { text: "", decision: null, ratings: {}, marks: [], files: [] };

type Action =
  | { type: "text"; text: string }
  | { type: "decision"; decision: string | null }
  | { type: "rating"; aspect: string; value: number | null }
  | { type: "ratings-clear" }
  | { type: "mark-add"; mark: DraftMark }
  | { type: "mark-remove"; key: string }
  | { type: "mark-crop"; key: string; cropId: string }
  | { type: "file-add"; file: DraftFile }
  | { type: "file-update"; key: string; patch: Partial<DraftFile> }
  | { type: "file-remove"; key: string }
  | { type: "reset" };

function reduce(draft: FeedbackDraft, action: Action): FeedbackDraft {
  switch (action.type) {
    case "text": return { ...draft, text: action.text };
    case "decision": return { ...draft, decision: action.decision };
    case "rating": {
      const ratings = { ...draft.ratings };
      if (action.value === null) Reflect.deleteProperty(ratings, action.aspect);
      else ratings[action.aspect] = action.value;
      return { ...draft, ratings };
    }
    case "ratings-clear": return { ...draft, ratings: {} };
    case "mark-add": return { ...draft, marks: [...draft.marks, action.mark] };
    case "mark-remove": return { ...draft, marks: draft.marks.filter((mark) => mark.key !== action.key) };
    case "mark-crop": return { ...draft, marks: draft.marks.map((mark) => (mark.key === action.key ? { ...mark, cropId: action.cropId } : mark)) };
    case "file-add": return { ...draft, files: [...draft.files, action.file] };
    case "file-update": return { ...draft, files: draft.files.map((file) => (file.key === action.key ? { ...file, ...action.patch } : file)) };
    case "file-remove": return { ...draft, files: draft.files.filter((file) => file.key !== action.key) };
    case "reset": return EMPTY;
  }
}

const STORAGE_PREFIX = "book-studio.feedback-draft.v1.";

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function restore(editionId: string): FeedbackDraft {
  try {
    const stored: unknown = JSON.parse(window.localStorage.getItem(STORAGE_PREFIX + editionId) ?? "null");
    if (!isRecord(stored)) return EMPTY;
    return {
      text: typeof stored.text === "string" ? stored.text : "",
      decision: typeof stored.decision === "string" ? stored.decision : null,
      ratings: isRecord(stored.ratings) ? Object.fromEntries(Object.entries(stored.ratings).filter((entry): entry is [string, number] => typeof entry[1] === "number")) : {},
      marks: Array.isArray(stored.marks) ? (stored.marks as DraftMark[]).filter((mark) => typeof mark.key === "string" && typeof mark.leafId === "string") : [],
      files: Array.isArray(stored.files) ? (stored.files as DraftFile[]).filter((file) => file.status === "ready" && Boolean(file.attachment)) : [],
    };
  } catch {
    return EMPTY;
  }
}

function persist(editionId: string, draft: FeedbackDraft) {
  const key = STORAGE_PREFIX + editionId;
  try {
    if (!draftHasContent(draft)) { window.localStorage.removeItem(key); return; }
    const files = draft.files.filter((file) => file.status === "ready");
    try {
      window.localStorage.setItem(key, JSON.stringify({ ...draft, files }));
    } catch {
      // The pictures are the bulk; a full store still keeps the words and the marks themselves.
      window.localStorage.setItem(key, JSON.stringify({ ...draft, files, marks: draft.marks.map((mark) => ({ ...mark, thumb: null })) }));
    }
  } catch {
    // A browser without storage keeps the draft for this visit only.
  }
}

/** Holds one edition's unsent message and the marking state the reader and the panel share. */
export function ReviewSessionProvider({ editionId, children }: { editionId: string; children: ReactNode }) {
  const [draft, dispatch] = useReducer(reduce, editionId, restore);
  const [marking, setMarking] = useState(false);
  const [shown, setShown] = useState<ShownMark | null>(null);
  const sources = useRef(new Map<string, File>());
  const composeHandler = useRef<(() => void) | null>(null);
  const nonce = useRef(0);

  useEffect(() => { persist(editionId, draft); }, [editionId, draft]);

  const upload = useCallback((key: string, file: File) => {
    uploadAttachment(editionId, file, file.name)
      .then((attachment) => { dispatch({ type: "file-update", key, patch: { status: "ready", attachment } }); })
      .catch(() => { dispatch({ type: "file-update", key, patch: { status: "error" } }); });
  }, [editionId]);

  const addFiles = useCallback((files: readonly File[]) => {
    for (const file of files) {
      const key = newKey();
      sources.current.set(key, file);
      dispatch({ type: "file-add", file: { key, name: file.name, size: file.size, mediaType: file.type, status: "uploading" } });
      upload(key, file);
    }
  }, [upload]);

  const retryFile = useCallback((key: string) => {
    const file = sources.current.get(key);
    if (!file) return;
    dispatch({ type: "file-update", key, patch: { status: "uploading" } });
    upload(key, file);
  }, [upload]);

  const removeFile = useCallback((key: string) => {
    sources.current.delete(key);
    dispatch({ type: "file-remove", key });
  }, []);

  const showMark = useCallback<ReviewSession["showMark"]>((leafId, mark) => {
    nonce.current += 1;
    setShown({ leafId, mark, nonce: nonce.current });
  }, []);
  const revealReader = useCallback(() => { showMark("", null); }, [showMark]);
  const clearShown = useCallback(() => { setShown(null); }, []);

  const session = useMemo<ReviewSession>(() => ({
    editionId,
    draft,
    hasContent: draftHasContent(draft),
    uploading: draft.files.some((file) => file.status === "uploading"),
    setText: (text) => { dispatch({ type: "text", text }); },
    setDecision: (decision) => { dispatch({ type: "decision", decision }); },
    setRating: (aspect, value) => { dispatch({ type: "rating", aspect, value }); },
    clearRatings: () => { dispatch({ type: "ratings-clear" }); },
    addMark: (mark) => { dispatch({ type: "mark-add", mark: { ...mark, key: newKey() } }); },
    removeMark: (key) => { dispatch({ type: "mark-remove", key }); },
    setMarkCrop: (key, cropId) => { dispatch({ type: "mark-crop", key, cropId }); },
    addFiles,
    retryFile,
    removeFile: (key) => {
      const attachment = draft.files.find((file) => file.key === key)?.attachment;
      // The file was only ever part of this draft, so the stored copy goes with it.
      if (attachment) void deleteAttachment(attachment.id).catch(() => undefined);
      removeFile(key);
    },
    reset: () => { sources.current.clear(); dispatch({ type: "reset" }); },
    marking,
    setMarking,
    showMark,
    revealReader,
    shown,
    clearShown,
    compose: () => { composeHandler.current?.(); },
    onCompose: (handler) => { composeHandler.current = handler; },
  }), [editionId, draft, marking, shown, addFiles, retryFile, removeFile, showMark, revealReader, clearShown]);

  return <SessionContext.Provider value={session}>{children}</SessionContext.Provider>;
}
