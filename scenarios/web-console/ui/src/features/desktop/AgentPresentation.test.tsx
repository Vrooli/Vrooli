import { afterEach, expect, it, vi } from "vitest";
import { act, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { strings } from "../../consts/strings";
import { AgentPresentation } from "./AgentPresentation";

vi.mock("../../lib/auth", () => ({ getAccessToken: vi.fn().mockResolvedValue(null) }));

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

it("follows a visible agent turn without a control lease and retires the connection on each handoff", async () => {
  const clearRect = vi.fn();
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue({
    save() {}, setTransform() {}, clearRect, restore() {},
  } as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 60, 320, 240));
  const requests: { path: string; signal: AbortSignal }[] = [];
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    expect(init.credentials).toBe("same-origin");
    expect(init.cache).toBe("no-store");
    expect(init.body).toBeUndefined();
    expect(new Headers(init.headers).has("X-Device-Target-Lease")).toBe(false);
    expect(new Headers(init.headers).has("X-Browser-Target-Lease")).toBe(false);
    const signal = init.signal;
    if (!signal) throw new Error("An activity subscription must be abortable");
    requests.push({ path: new URL(url, window.location.href).pathname, signal });
    return new Promise<Response>(resolve => {
      signal.addEventListener("abort", () => { resolve(new Response(null, { status: 409 })); }, { once: true });
    });
  });
  function layer(provider: "browser" | "device", id: string, turn: string) {
    return <AgentPresentation source={{ target: { provider, id }, turn }}
      viewport={{ width: 640, height: 480 }} frame={{ width: 1280, height: 960 }} />;
  }
  const view = render(layer("browser", "one", "a"));
  await waitFor(() => { expect(requests).toHaveLength(1); });
  expect(requests[0]?.path).toBe("/api/v1/browser/targets/one/activity");
  expect(screen.getByTestId("agent-presentation")).toHaveAttribute("aria-hidden", "true");
  expect(screen.getByTestId("agent-presentation").style.pointerEvents).toBe("none");
  view.rerender(layer("browser", "one", "a"));
  expect(requests[0]?.signal.aborted).toBe(false);
  view.rerender(layer("device", "guest", "a"));
  expect(requests[0]?.signal.aborted).toBe(true);
  await waitFor(() => { expect(requests).toHaveLength(2); });
  expect(requests[1]?.path).toBe("/api/v1/device/targets/guest/activity");
  view.rerender(layer("device", "guest", "b"));
  expect(requests[1]?.signal.aborted).toBe(true);
  await waitFor(() => { expect(requests).toHaveLength(3); });
  clearRect.mockClear();
  act(() => { window.dispatchEvent(new Event("pagehide")); });
  expect(requests[2]?.signal.aborted).toBe(true);
  expect(clearRect).toHaveBeenCalled();
  act(() => { window.dispatchEvent(new Event("pageshow")); });
  await waitFor(() => { expect(requests).toHaveLength(4); });
  view.unmount();
  expect(requests[3]?.signal.aborted).toBe(true);
});

it("paints a streamed browser click at the displayed frame coordinates and cancels the feed on unmount", async () => {
  const translate = vi.fn();
  const context = {
    translate, globalAlpha: 1, measureText: () => ({ width: 80 }),
    save() {}, restore() {}, setTransform() {}, clearRect() {}, scale() {}, rotate() {},
    beginPath() {}, closePath() {}, moveTo() {}, lineTo() {}, arc() {}, roundRect() {},
    fill() {}, stroke() {}, fillText() {},
  };
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 60, 320, 240));
  const cancel = vi.fn();
  const stream = new ReadableStream<Uint8Array>({
    start(controller) {
      controller.enqueue(new TextEncoder().encode('{"kind":"click","at":{"x":160,"y":360}}\n'));
    },
    cancel,
  });
  vi.stubGlobal("fetch", vi.fn(async () => new Response(stream, {
    headers: { "Content-Type": "application/x-ndjson" },
  })));
  const view = render(<AgentPresentation source={{ target: { provider: "browser", id: "one" }, turn: "a" }}
    viewport={{ width: 640, height: 480 }} frame={{ width: 1280, height: 960 }} />);
  await waitFor(() => expect(translate).toHaveBeenCalledWith(80, 180));
  expect(view.container.querySelector("[aria-live=polite]")).toHaveTextContent(strings.agentPresentation.click);
  view.unmount();
  expect(cancel).toHaveBeenCalledOnce();
});
