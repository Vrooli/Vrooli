import { readDraft, writeDraft } from "../composer/useComposerDraft";

export function sessionDraftStorageKey(sessionId: string): string {
  return `swarm-session-draft:${sessionId}`;
}

export function readSessionDraft(sessionId: string): string {
  return readDraft(sessionDraftStorageKey(sessionId));
}

/** Prefill a newly drafted session from the attach-to-session sheet. */
export function writeSessionDraft(sessionId: string, text: string): void {
  writeDraft(sessionDraftStorageKey(sessionId), text);
}
