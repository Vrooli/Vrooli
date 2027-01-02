import { expect, it, vi } from "vitest";
import { refreshConversationSession } from "../useConversationSession";
import { createConversationRepairQueue } from "../conversationRepairQueue";
import { useConversationStore } from "../../stores/useConversationStore";

vi.mock("@vrooli/api-base", () => ({ resolveApiBase: () => window.location.origin }));
vi.mock("../../lib/errors", () => ({ logActionFailure: vi.fn() }));

it.each(["network", "account", "desktop"])("repairs a gap after a stalled %s read", async (stall) => {
  const request = vi.fn<typeof fetch>();
  vi.stubGlobal("fetch", request);
  const getAccessToken = vi.fn(async (): Promise<string | null> => null);
  const getLocalSessionToken = vi.fn(async (): Promise<string | null> => null);
  vi.stubGlobal("desktop", { auth: { getAccessToken, getLocalSessionToken } });
  useConversationStore.setState({ sessions: {} });
  vi.useFakeTimers();
  const queue = createConversationRepairQueue(() => stall);
  const session = () => {
    const current = useConversationStore.getState().sessions[stall];
    if (!current) throw new Error("Expected session to remain attached");
    return current;
  };
  try {
    request.mockResolvedValueOnce(Response.json({
      events: [{ id: "first", sessionId: stall, sequence: "1", text: "Original" }],
      totalCount: "1",
    }));
    await refreshConversationSession(stall);
    const first = session().events[0];
    if (!first) throw new Error("Expected the initial message");
    useConversationStore.getState().appendEvent({ ...first, id: "live", sequence: 3, text: "Live" });
    expect(session().hasSequenceGap).toBe(true);

    let release = () => {};
    if (stall !== "network") {
      const token = stall === "account" ? getAccessToken : getLocalSessionToken;
      token.mockImplementationOnce(() => new Promise(resolve => { release = () => resolve(null); }));
    } else request.mockImplementationOnce((_, init) => new Promise<Response>((_, reject) => {
      init?.signal?.addEventListener("abort", () => {
        reject(init.signal?.reason);
      });
    }));
    request.mockImplementationOnce(async () => Response.json({
      events: [{ id: "reply", sessionId: stall, sequence: "2", text: "Recovered" }],
      totalCount: "3",
    }));
    queue.request(stall);
    await vi.advanceTimersByTimeAsync(0);
    const sent = stall === "network" ? 2 : 1;
    expect(request).toHaveBeenCalledTimes(sent);
    expect(session().events.map(event => event.id)).toEqual(["first", "live"]);
    await vi.advanceTimersByTimeAsync(30_000);
    expect(session().error?.retryable).toBe(true);
    await vi.advanceTimersByTimeAsync(1000);
    expect(request).toHaveBeenCalledTimes(sent + 1);
    release();
    await vi.advanceTimersByTimeAsync(0);
    expect(request).toHaveBeenCalledTimes(sent + 1);
    expect(session().hasSequenceGap).toBe(false);
    expect(session().status).toBe("loaded");
    expect(session().events.map(event => event.id)).toEqual(["first", "reply", "live"]);
  } finally {
    queue.dispose();
    vi.useRealTimers();
    vi.unstubAllGlobals();
  }
});
