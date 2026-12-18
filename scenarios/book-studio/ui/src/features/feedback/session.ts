import { createContext, useContext } from "react";

import type { Attachment, Mark, Ratings } from "../../api/studio";
import type { DraftMark } from "./marks";

export interface DraftFile {
  key: string;
  name: string;
  size: number;
  mediaType: string;
  status: "uploading" | "ready" | "error";
  attachment?: Attachment;
}

/** Everything the operator has put into a message that is not sent yet. */
export interface FeedbackDraft {
  text: string;
  decision: string | null;
  ratings: Ratings;
  marks: DraftMark[];
  files: DraftFile[];
}

export function draftHasContent(draft: FeedbackDraft): boolean {
  return draft.text.trim().length > 0
    || draft.decision !== null
    || Object.keys(draft.ratings).length > 0
    || draft.marks.length > 0
    || draft.files.some((file) => file.status === "ready");
}

/** What the reader has been asked to show: a leaf, optionally with one saved mark on it. An empty leaf id only brings the reader into view. */
export interface ShownMark { leafId: string; mark: Mark | null; nonce: number }

export interface ReviewSession {
  editionId: string;
  draft: FeedbackDraft;
  hasContent: boolean;
  uploading: boolean;
  setText: (text: string) => void;
  setDecision: (decision: string | null) => void;
  setRating: (aspect: string, value: number | null) => void;
  clearRatings: () => void;
  addMark: (mark: Omit<DraftMark, "key">) => void;
  removeMark: (key: string) => void;
  /** Remember where a mark's picture was stored, so sending again does not upload it twice. */
  setMarkCrop: (key: string, attachmentId: string) => void;
  addFiles: (files: readonly File[]) => void;
  retryFile: (key: string) => void;
  removeFile: (key: string) => void;
  reset: () => void;
  /** Mark mode: pressing or dragging on a page draws a mark instead of turning the page. */
  marking: boolean;
  setMarking: (marking: boolean) => void;
  /** Ask the reader to turn to a leaf, optionally showing one saved mark on it. */
  showMark: (leafId: string, mark: Mark | null) => void;
  /** Bring the reader into view without turning the page. */
  revealReader: () => void;
  shown: ShownMark | null;
  clearShown: () => void;
  /** Bring the text box into reach: focus it beside the book, or open the sheet on a phone. */
  compose: () => void;
  onCompose: (handler: (() => void) | null) => void;
}

export const SessionContext = createContext<ReviewSession | null>(null);

export function useReviewSession(): ReviewSession {
  const session = useContext(SessionContext);
  if (!session) throw new Error("useReviewSession needs a ReviewSessionProvider");
  return session;
}

/** The same hook for views that also render outside a review (a cover in a dialog, a test). */
export function useOptionalReviewSession(): ReviewSession | null {
  return useContext(SessionContext);
}
