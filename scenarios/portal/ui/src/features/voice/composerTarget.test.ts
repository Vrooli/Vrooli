import { afterEach, describe, expect, it, vi } from "vitest";
import { ComposerTarget, composerRequest } from "./composerTarget";

const origin = "http://localhost:21233";

function fixture() {
  const postMessage = vi.fn();
  const child = { postMessage } as unknown as Window;
  const target = new ComposerTarget(child, origin);
  function ack(overrides = {}, source = child, from = origin) {
    const { id, session } = postMessage.mock.calls.at(-1)?.[0];
    window.dispatchEvent(new MessageEvent("message", {
      origin: from, source, data: { channel: "vrooli.composer.result.v1", id, session, ok: true, ...overrides },
    }));
  }
  return { target, postMessage, child, ack };
}

afterEach(() => vi.useRealTimers());

describe("viewer composer commands", () => {
  it("reserves exact commands and keeps ordinary Portal text local", () => {
    expect(composerRequest("Focus the message input!", false, true)).toEqual({ action: "focus" });
    expect(composerRequest("Focus message in put.", false, true)).toEqual({ action: "focus" });
    expect(composerRequest("Send mes sage.", true, true)).toEqual({ action: "insert", text: "Send mes sage." });
    expect(composerRequest("Undo dictation.", true, true)).toEqual({ action: "undo" });
    expect(composerRequest("Send message.", true, true)).toEqual({ action: "send" });
    expect(composerRequest("literal send message", true, true)).toEqual({ action: "insert", text: "send message" });
    expect(composerRequest("please send message", true, true)).toEqual({ action: "insert", text: "please send message" });
    expect(composerRequest("please send message", false, true)).toBeNull();
    expect(composerRequest("general chat", true, false)).toBeNull();
    expect(composerRequest("dictate hello", true, false)).toEqual({ action: "insert", text: "hello" });
    expect(composerRequest("Return to Portal", true, true)).toEqual({ action: "release" });
  });

  it("binds every acknowledgement to frame, origin, request and session", async () => {
    const { target, postMessage, child, ack } = fixture();
    expect(await target.perform({ action: "send" })).toBe(false);
    expect(postMessage).not.toHaveBeenCalled();
    const focus = target.perform({ action: "focus" });
    ack({}, window);
    ack({}, child, "https://other.example");
    ack({ id: "old" });
    ack({ session: "old" });
    await Promise.resolve();
    expect(target.focused).toBe(false);
    ack();
    expect(await focus).toBe(true);
    const insert = target.perform({ action: "insert", text: "test" });
    const [first, second] = postMessage.mock.calls;
    expect(second?.[0]).toMatchObject({ channel: "vrooli.composer.v1", action: "insert",
      session: first?.[0].session, text: "test" });
    expect(second?.[1]).toBe(origin);
    expect(second?.[0].id).not.toBe(first?.[0].id);
    ack();
    expect(await insert).toBe(true);
    const release = target.perform({ action: "release" });
    ack();
    expect(await release).toBe(true);
    expect(target.focused).toBe(false);
  });

  it("recovers a lost insertion ACK without replaying the field mutation", async () => {
    vi.useFakeTimers();
    const { target, postMessage, ack } = fixture();
    const focus = target.perform({ action: "focus" });
    ack();
    await focus;
    const insert = target.perform({ action: "insert", text: "Wait." });
    const { id, session } = postMessage.mock.calls.at(-1)?.[0];
    await vi.advanceTimersByTimeAsync(1600);
    expect(postMessage.mock.calls.at(-1)?.[0]).toEqual({ channel: "vrooli.composer.v1", id, session, action: "receipt" });
    ack();
    expect(await insert).toBe(true);
    expect(postMessage.mock.calls.filter(([data]) => data.action === "insert")).toHaveLength(1);
  });

  it("never retries an uncertain send, never queues a duplicate and requires new focus", async () => {
    vi.useFakeTimers();
    const { target, postMessage, ack } = fixture();
    const focus = target.perform({ action: "focus" });
    ack();
    await focus;
    const send = target.perform({ action: "send" });
    expect(await target.perform({ action: "send" })).toBe(false);
    await vi.advanceTimersByTimeAsync(7000);
    expect(await send).toBe(false);
    ack();
    expect(await target.perform({ action: "send" })).toBe(false);
    expect(postMessage).toHaveBeenCalledTimes(2);
  });

  it("revokes the session on navigation even if an ACK arrives later", async () => {
    const { target, ack } = fixture();
    const focus = target.perform({ action: "focus" });
    target.dispose();
    ack();
    expect(await focus).toBe(false);
    expect(await target.perform({ action: "focus" })).toBe(false);
  });
});
