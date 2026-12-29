/** UTF-16 spans in the original draft. Keep these in memory only. */
export interface DictationEdit {
  readonly source: string;
  readonly start: number;
  readonly end: number;
  readonly before: string;
  readonly after: string;
  readonly rule: "en-leading-hesitation" | "en-restart" | "en-scheduled-time" | "en-weekday-repair" | "en-message" | "en-list" | "en-item-list" | "en-paragraphs" | "en-email" | "en-quantity-repair" | "dictionary" | "en-file-request" | "en-explicit-spelling" | "locale" | "context";
}

export function span(source: string, start: number, before: string, after: string, rule: DictationEdit["rule"]): DictationEdit {
  return { source, start, end: start + before.length, before, after, rule };
}

export const quoted = /["“”‘«»「」『』`]|(?:^|[^\p{L}\p{N}])['’]/u;
