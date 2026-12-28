import { IndexedDBTurnJournalStore } from "./turnJournal";

const KEY = "vrooli.audio-capture-browser.local-review.v1";
export const REVIEW_CHANGED = "vrooli:local-recording-change";

// Keep only opaque journal keys in this tab. Neither transcripts nor resume
// credentials belong to the review index. IndexedDB owns the actual expiry.
const pageOnly = new Set<string>();

export function needsDownload(key: string): boolean {
  return pageOnly.has(key);
}

function storedKeys(): string[] {
  try {
    const rows: unknown = JSON.parse(sessionStorage.getItem(KEY) ?? "[]");
    return Array.isArray(rows) ? rows.filter((id): id is string => typeof id === "string") : [];
  } catch {
    return [];
  }
}

export function reviewKeys(): string[] {
  return [...new Set([...storedKeys(), ...pageOnly])];
}

export function updateReviewKey(key: string, saved: boolean): void {
  const keys = new Set(storedKeys());
  pageOnly.delete(key);
  if (saved) keys.add(key);
  else keys.delete(key);
  try {
    if (keys.size) sessionStorage.setItem(KEY, JSON.stringify([...keys]));
    else sessionStorage.removeItem(KEY);
  } catch {
    // Keep the opaque lookup key usable until navigation. Never copy audio.
    if (saved) pageOnly.add(key);
  }
  if (typeof window !== "undefined") window.dispatchEvent(new Event(REVIEW_CHANGED));
}

export async function availableReviews(store: IndexedDBTurnJournalStore) {
  const keys = new Set(reviewKeys());
  if (!keys.size) return [];
  return (await store.listRetired()).filter(turn => keys.has(turn.key));
}

// Only a mounted review control can accept the latest unsaved recording.
// No audio in browser events, persistent storage, or a global cache.
type TemporaryReviewListener = (key: string, blob?: Blob) => void;
const listeners = new Set<TemporaryReviewListener>();

export function subscribeTemporaryReview(listener: TemporaryReviewListener) {
  listeners.add(listener);
  return () => { listeners.delete(listener); };
}

export function publishTemporaryReview(key: string, wav?: () => Blob) {
  if (!listeners.size) return;
  const blob = wav?.();
  for (const listener of listeners) listener(key, blob);
}
