import { act, renderHook } from "@testing-library/react";
import { useState } from "react";
import { describe, it, expect, vi } from "vitest";
import { useVoiceSubmission } from "./useVoiceSubmission";

const task = "Browser task. Draft hello in Message";
function setup(kind: "browser" | "chat" = "browser") {
  const submit = vi.fn(() => Promise.resolve());
  const view = renderHook(({ scope, enabled }) => {
    const [draft, stage] = useState("");
    const control = useVoiceSubmission({ kind, scope, enabled, draft, read: () => draft, stage, submit });
    return { ...control, draft, stage };
  }, { initialProps: { scope: "current", enabled: true } });
  return { ...view, submit };
}

describe("browser task voice confirmation", () => {
  it("submits only the unchanged draft on an exact separate follow-up", async () => {
    const { result, submit } = setup();
    act(() => { expect(result.current.receive(task, false)).toBe(true); });
    expect(result.current.ready).toBe(true);
    expect(submit).not.toHaveBeenCalled();
    await act(async () => {
      const same = result.current.receive;
      await same("Run browser task.", true);
      await same("Run browser task.", true);
    });
    expect(submit).toHaveBeenCalledTimes(1);
    expect(submit).toHaveBeenCalledWith(task);
    expect(result.current.ready).toBe(false);
  });
  it.each(["changed", "disabled", "switched", "cancelled", "new command", "near match"])("refuses a %s request", async reason => {
    const { result, rerender, submit } = setup();
    act(() => { expect(result.current.receive(task, false)).toBe(true); });
    if (reason === "changed") act(() => result.current.stage("Other"));
    if (reason === "disabled") rerender({ scope: "current", enabled: false });
    if (reason === "switched") rerender({ scope: "next", enabled: true });
    if (reason === "cancelled") act(() => result.current.cancel());
    await act(async () => {
      await result.current.receive(reason === "near match" ? "Run browser tasks" : "Run browser task", reason !== "new command");
    });
    expect(submit).not.toHaveBeenCalled();
    expect(result.current.ready).toBe(false);
  });
  it("leaves typed and existing drafts alone", () => {
    const { result, submit } = setup();
    act(() => result.current.stage(task));
    expect(result.current.receive("Run browser task", false)).toBeNull();
    expect(result.current.receive(task, false)).toBeNull();
    expect(submit).not.toHaveBeenCalled();
  });
});

describe("ordinary chat voice confirmation", () => {
  it("requires an explicit request and a separate exact confirmation", async () => {
    const { result, submit } = setup("chat");
    expect(result.current.receive("Hello", false)).toBeNull();
    expect(result.current.receive("Send message", false)).toBeNull();
    expect(result.current.receive(task, false)).toBeNull();
    const prompt = "Ask Portal. Please say hello.";
    act(() => { expect(result.current.receive(prompt, false)).toBe(true); });
    expect(submit).not.toHaveBeenCalled();
    await act(async () => { await result.current.receive("Send message.", true); });
    expect(submit).toHaveBeenCalledTimes(1);
    expect(submit).toHaveBeenCalledWith(prompt);
  });
  it.each(["Run browser task", "Send messages", "Please send message"])("rejects %s", async phrase => {
    const { result, submit } = setup("chat");
    act(() => { expect(result.current.receive("Ask Portal, hello", false)).toBe(true); });
    await act(async () => { await result.current.receive(phrase, true); });
    expect(submit).not.toHaveBeenCalled();
    expect(result.current.ready).toBe(false);
  });
});
