import type { Cursor, MessageSummary } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { messagesClient } from "../api/messages";

type Stream = { account: string; buffer: MessageSummary[]; cursor?: Cursor; done: boolean; failed: boolean };
export type UnifiedStreams = Stream[];
export const createUnifiedStreams = (accounts: string[]): UnifiedStreams => accounts.map((account) => ({ account, buffer: [], done: false, failed: false }));
const compare = (a: MessageSummary, b: MessageSummary) => a.capturedUnixMs !== b.capturedUnixMs ? (a.capturedUnixMs > b.capturedUnixMs ? -1 : 1) : a.accountId !== b.accountId ? (a.accountId < b.accountId ? -1 : 1) : a.messageId === b.messageId ? 0 : a.messageId < b.messageId ? -1 : 1;

// Merge bounded per-account pages without crossing account authority. Empty
// streams are refilled before choosing the next row so pagination preserves a
// stable global order; a failed stream is explicitly reported as incomplete.
export async function nextUnifiedPage(streams: UnifiedStreams, limit = 25, labelId = "", query = "") {
  const messages: MessageSummary[] = [];
  let scans = 0;
  while (messages.length < limit) {
    const empty = streams.filter((s) => !s.failed && !s.done && s.buffer.length === 0);
    // A matching row may be on a later captured page. Bound work per user
    // action; do not emit other accounts' rows ahead of an unscanned stream.
    if (empty.length > 0 && scans >= 8) break;
    if (empty.length > 0) scans++;
    await Promise.all(empty.map(async (s) => {
      try {
        const result = await messagesClient.listMessages({ accountId: s.account, limit: 25, cursor: s.cursor, labelId, query });
        if (result.messages.some((m) => m.accountId !== s.account) || (result.next && s.cursor && result.next.messageId === s.cursor.messageId && result.next.capturedUnixMs === s.cursor.capturedUnixMs)) throw new Error("invalid account page");
        s.buffer = [...result.messages]; s.cursor = result.next; s.done = !result.next;
      } catch { s.failed = true; }
    }));
    if (streams.some((s) => !s.failed && !s.done && s.buffer.length === 0)) continue;
    let selected: Stream | undefined;
    for (const stream of streams) {
      const candidate = stream.buffer[0]; const current = selected?.buffer[0];
      if (candidate && (!current || compare(candidate, current) < 0)) selected = stream;
    }
    if (!selected) break;
    const item = selected.buffer.shift(); if (item) messages.push(item);
  }
  return { messages, more: streams.some((s) => s.buffer.length > 0 || (!s.done && !s.failed)), failed: streams.filter((s) => s.failed).map((s) => s.account) };
}
