import { act, cleanup, render } from "@testing-library/react";
import { useRef } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Surface } from "../api/surfaces";
import { forgetOperatorProof, operatorScope, setOperatorScope } from "../app/operator";
import { updatePreferences } from "../app/preferences";
import { AgentPresentation } from "./AgentPresentation";

const surface: Surface = {
  id: "guest-one",
  name: "Temporary Android",
  kind: "emulator",
  availability: "ready",
  driver: "agent",
  control_id: "turn",
  agent_run_id: "run",
  capabilities: ["frame", "frame-stream"],
  can_observe: true,
};
const size = { width: 320, height: 640 };
const painted = { current: { size } };

function Observer({ change, rotate }: { change?: Partial<Surface>; rotate?: boolean }) {
  const status = useRef<HTMLSpanElement>(null);
  const view = { mode: "frame-stream" as const, size: rotate ? { width: 640, height: 320 } : size };
  return (
    <>
      <span role="status" ref={status} />
      <AgentPresentation status={status} surface={{ ...surface, ...change }} viewer={{ view, painted }} />
    </>
  );
}

const request = vi.fn<typeof fetch>();
const cancel = vi.fn();
const clearRect = vi.fn();

function respond(status = 200, scope = "current") {
  return new Response(new ReadableStream({ cancel }), {
    status,
    headers: { "X-Surface-Scope": scope, "Content-Type": "application/x-ndjson" },
  });
}
function call(index = 0) {
  const [url, options] = request.mock.calls[index] ?? [];
  if (!url || !options?.signal) throw new Error("Expected an abortable activity request");
  return { url, options, signal: options.signal, headers: new Headers(options.headers) };
}

describe("live agent presentation", () => {
  let resetContext: () => void;
  beforeEach(() => {
    vi.useFakeTimers();
    vi.stubGlobal("fetch", request.mockImplementation(() => Promise.resolve(respond())));
    vi.stubGlobal("IntersectionObserver", undefined);
    vi.stubGlobal("ResizeObserver", undefined);
    setOperatorScope("current");
    const box = vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect");
    box.mockReturnValue(new DOMRect(0, 0, 160, 320));
    const context = vi.spyOn(HTMLCanvasElement.prototype, "getContext");
    resetContext = () => {
      context.mockReturnValue(null);
      box.mockRestore();
    };
    context.mockReturnValue({
      setTransform() {}, save() {}, restore() {}, clearRect,
    } as unknown as CanvasRenderingContext2D);
  });

  afterEach(() => {
    cleanup();
    setOperatorScope(null);
    updatePreferences({ privateCovers: false, devices: {}, agentMotion: "natural" });
    resetContext();
    vi.unstubAllGlobals();
    vi.clearAllMocks();
    vi.useRealTimers();
  });

  it("opens one read-only subscription per turn and clears a rotation in place", async () => {
    const host = render(<Observer />);
    await vi.advanceTimersByTimeAsync(1);
    const first = call();
    expect(first.url).toMatch(/\/api\/v1\/surfaces\/guest-one\/activity$/);
    expect(first.headers.get("accept")).toBe("application/x-ndjson");
    expect(first.headers.get("x-surface-client")).toBe("studio");
    expect(first.options.method ?? "GET").toBe("GET");
    expect(first.options).toMatchObject({ cache: "no-store", credentials: "same-origin", redirect: "error" });
    expect(first.options.body).toBeUndefined();
    clearRect.mockClear();
    host.rerender(<Observer rotate change={{ name: "Updated name" }} />);
    expect(clearRect).toHaveBeenCalled();
    expect(request).toHaveBeenCalledOnce();
    expect(first.signal.aborted).toBe(false);
    host.rerender(<Observer change={{ control_id: "second" }} />);
    expect(first.signal.aborted).toBe(true);
    expect(cancel).toHaveBeenCalledOnce();
    const next = call(1);
    host.rerender(<Observer change={{ driver: "human" }} />);
    expect(next.signal.aborted).toBe(true);
    expect(host.container.querySelector("canvas")).toBeNull();
  });

  it("drops the feed synchronously when proof changes or the operator hides previews", () => {
    const host = render(<Observer />);
    const initial = call();
    act(() => {
      forgetOperatorProof();
      expect(initial.signal.aborted).toBe(true);
    });
    expect(host.container.querySelector("canvas")).toBeNull();
    act(() => setOperatorScope("current"));
    const resumed = call(1);
    act(() => updatePreferences({ privateCovers: true }));
    expect(resumed.signal.aborted).toBe(true);
    expect(host.container.querySelector("canvas")).toBeNull();
    act(() => updatePreferences({ privateCovers: false, devices: { "guest-one": { cover: "private" } } }));
    act(() => updatePreferences({ devices: {}, agentMotion: "off" }));
    expect(request).toHaveBeenCalledTimes(2);
  });

  it("does not display agent activity for locked, hidden, disabled or inactive targets", () => {
    const host = render(<Observer change={{ driver: "idle" }} />);
    host.rerender(<Observer change={{ lock_state: "locked" }} />);
    host.rerender(<Observer change={{ screen_state: "off" }} />);
    host.rerender(<Observer change={{ can_observe: false }} />);
    host.rerender(<Observer change={{ availability: "offline" }} />);
    expect(request).not.toHaveBeenCalled();
    expect(host.container.querySelector("canvas")).toBeNull();
  });

  it.each([[403, ""], [200, "other"], [200, ""], [503, "current"]] as const)(
    "ends an optional %d response with scope %s without polling or changing ownership",
    async (status, scope) => {
      request.mockImplementationOnce(() => Promise.resolve(respond(status, scope)));
      const host = render(<Observer />);
      await vi.advanceTimersByTimeAsync(30_000);
      host.rerender(<Observer change={{ name: "Still visible" }} />);
      expect(cancel).toHaveBeenCalledOnce();
      expect(call().signal.aborted).toBe(true);
      expect(request).toHaveBeenCalledOnce();
      expect(operatorScope()).toBe("current");
    },
  );
});
