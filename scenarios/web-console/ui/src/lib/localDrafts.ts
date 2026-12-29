const PREFIX = "wc-mobile-draft";

export function draftKey(sessionId?: string | null): string {
  return sessionId ? `${PREFIX}-${sessionId}` : PREFIX;
}

export interface LocalDraft {
  sessionId: string | null;
  text: string;
}

export function listLocalDrafts(): LocalDraft[] | null {
  try {
    const drafts: LocalDraft[] = [];
    for (let i = 0; i < localStorage.length; i++) {
      const key = localStorage.key(i);
      if (!key || (key !== PREFIX && !key.startsWith(PREFIX + "-"))) continue;
      const text = localStorage.getItem(key);
      if (text) drafts.push({ sessionId: key.slice(PREFIX.length + 1) || null, text });
    }
    return drafts;
  } catch {
    return null;
  }
}

// Only follow server-confirmed ancestry, newest first. A conflicting draft
// stays available in Settings, even after the current draft is sent.
export function recoverLocalDraft(id: string, ancestors: string[], occupied: boolean): string | undefined {
  let recovered: string | undefined;
  try {
    const target = draftKey(id);
    for (const ancestor of ancestors) {
      if (!ancestor || ancestor === id) continue;
      const source = draftKey(ancestor);
      const conflict = `wc-draft-conflict-${ancestor}`;
      const text = localStorage.getItem(source);
      if (!text || localStorage.getItem(conflict)) continue;
      if (occupied || localStorage.getItem(target)) {
        localStorage.setItem(conflict, "1");
        continue;
      }
      localStorage.setItem(target, text);
      recovered = text;
      localStorage.removeItem(source);
    }
  } catch {
    // A failed destination write leaves the original intact.
  }
  return recovered;
}
