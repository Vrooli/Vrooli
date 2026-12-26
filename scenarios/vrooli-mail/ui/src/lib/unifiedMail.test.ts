import { afterEach, expect, it, vi } from "vitest";
import { createUnifiedStreams, nextUnifiedPage } from "./unifiedMail";

const mocks = vi.hoisted(() => ({ list: vi.fn() }));
vi.mock("../api/messages", () => ({ messagesClient: { listMessages: mocks.list } }));
afterEach(() => vi.resetAllMocks());
const item = (accountId: string, messageId: string, capturedUnixMs: bigint) => ({ accountId, messageId, capturedUnixMs });

it("merges accounts in order while preserving each account cursor", async () => {
  mocks.list.mockImplementation(({ accountId, cursor }) => {
    if (accountId === "a" && !cursor) return Promise.resolve({ messages: [item("a", "a1", 100n)], next: { messageId: "a1", capturedUnixMs: 100n } });
    if (accountId === "a") return Promise.resolve({ messages: [item("a", "a2", 80n)], next: undefined });
    return Promise.resolve({ messages: [item("b", "b1", 90n), item("b", "b2", 70n)], next: undefined });
  });
  const streams = createUnifiedStreams(["a", "b"]);
  const first = await nextUnifiedPage(streams, 2);
  expect(first.messages.map((m) => m.messageId)).toEqual(["a1", "b1"]); expect(first.more).toBe(true);
  const second = await nextUnifiedPage(streams, 2);
  expect(second.messages.map((m) => m.messageId)).toEqual(["a2", "b2"]); expect(second.more).toBe(false);
});
it("reports inaccessible or mismatched accounts without mixing their data", async () => {
  mocks.list.mockImplementation(({ accountId }) => accountId === "a" ? Promise.resolve({ messages: [item("a", "ok", 1n)] }) : Promise.resolve({ messages: [item("a", "wrong", 2n)] }));
  const result = await nextUnifiedPage(createUnifiedStreams(["a", "b"]));
  expect(result.messages.map((m) => m.messageId)).toEqual(["ok"]); expect(result.failed).toEqual(["b"]);
});
it("continues across empty search pages before emitting another account's older match", async () => {
  mocks.list.mockImplementation(({ accountId, cursor }) => {
    if (accountId === "a" && !cursor) return Promise.resolve({ messages: [], next: { messageId: "scanned", capturedUnixMs: 100n } });
    if (accountId === "a") return Promise.resolve({ messages: [item("a", "match", 90n)], next: undefined });
    return Promise.resolve({ messages: [item("b", "older", 80n)], next: undefined });
  });
  const result = await nextUnifiedPage(createUnifiedStreams(["a", "b"]), 25, "INBOX", "needle");
  expect(result.messages.map((m) => m.messageId)).toEqual(["match", "older"]);
  expect(mocks.list).toHaveBeenCalledWith(expect.objectContaining({ accountId: "a", query: "needle", labelId: "INBOX" }));
});
it("pauses bounded scanning rather than ordering another account ahead of an unseen match", async () => {
  mocks.list.mockImplementation(({ accountId, cursor }) => {
    if (accountId === "b") return Promise.resolve({ messages: [item("b", "older", 1n)], next: undefined });
    const page = cursor ? Number(cursor.messageId) : 0;
    if (page < 8) return Promise.resolve({ messages: [], next: { messageId: String(page + 1), capturedUnixMs: BigInt(100 - page) } });
    return Promise.resolve({ messages: [item("a", "match", 90n)], next: undefined });
  });
  const streams = createUnifiedStreams(["a", "b"]);
  const first = await nextUnifiedPage(streams, 25, "INBOX", "needle");
  expect(first.messages).toEqual([]); expect(first.more).toBe(true);
  const next = await nextUnifiedPage(streams, 25, "INBOX", "needle");
  expect(next.messages.map((m) => m.messageId)).toEqual(["match", "older"]);
});
