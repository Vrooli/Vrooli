import { beforeEach, describe, expect, it } from "vitest";
import { MESSAGES_POSITION_TTL_MS, useMessagesViewStore } from "./useMessagesViewStore";

const KEY = "wc-messages-view";

function persisted(): { version: number; state: { viewModes: Record<string, string>; positions: Record<string, unknown>; attentionReturns: Record<string, unknown>; attentionTarget?: unknown } } {
  return JSON.parse(localStorage.getItem(KEY) ?? "{}") as ReturnType<typeof persisted>;
}

const place = { topEventId: "e42", topSequence: 42, offsetPx: 18, follow: false };

describe("useMessagesViewStore", () => {
  beforeEach(() => {
    localStorage.clear();
    useMessagesViewStore.setState({ viewModes: {}, positions: {}, attentionReturns: {}, attentionTarget: null });
  });

  it("[REQ:P0-017b] persists the per-session view mode under wc-messages-view", () => {
    useMessagesViewStore.getState().setViewMode("s1", "messages");

    expect(persisted().version).toBe(3);
    expect(persisted().state.viewModes).toEqual({ s1: "messages" });
  });

  it("migrates the retired browser view while preserving other conversation state", async () => {
    const positions = { conversation: { ...place, savedAt: Date.now() } };
    localStorage.setItem(KEY, JSON.stringify({
      version: 2,
      state: { viewModes: { attachment: "browser", conversation: "messages", shell: "terminal" }, positions },
    }));

    await useMessagesViewStore.persist.rehydrate();

    expect(useMessagesViewStore.getState().viewModes).toEqual({ attachment: "terminal", conversation: "messages", shell: "terminal" });
    expect(useMessagesViewStore.getState().positions).toEqual(positions);
    expect(persisted().version).toBe(3);
  });

  it("[REQ:P0-017b] stores the top message, its offset, follow, and the save time", () => {
    const before = Date.now();
    useMessagesViewStore.getState().savePosition("s1", place);

    const saved = useMessagesViewStore.getState().positions.s1;
    expect(saved).toMatchObject(place);
    expect(saved?.savedAt).toBeGreaterThanOrEqual(before);
    expect(persisted().state.positions.s1).toMatchObject(place);
  });

  it("hydrates an unfinished attention return and atomically saves its restored position", async () => {
    const now = Date.now();
    const pending = { ...place, savedAt: now, filters: { role: "all", status: "all", content: "all", sort: "newest", group: "turn" } } as const;
    const store = useMessagesViewStore.getState();
    store.setAttentionReturn("s1", pending);
    store.setAttentionReturn("expired", { ...place, savedAt: now - MESSAGES_POSITION_TTL_MS - 1000 });
    store.setAttentionTarget({ sessionId: "s1", kind: "prompt" });
    const saved = persisted();
    expect(saved.state.attentionTarget).toBeUndefined();
    store.setAttentionReturn("s1", null);
    store.setAttentionTarget(null);
    localStorage.setItem(KEY, JSON.stringify(saved));
    await useMessagesViewStore.persist.rehydrate();

    const restored = useMessagesViewStore.getState().attentionReturns.s1!;
    expect(restored).toEqual(pending);
    expect(useMessagesViewStore.getState().attentionReturns.expired).toBeUndefined();
    expect(useMessagesViewStore.getState().attentionTarget).toBeNull();
    store.completeAttentionReturn("s1", pending);
    expect(useMessagesViewStore.getState().attentionReturns.s1).toBe(restored);
    store.completeAttentionReturn("s1", restored);
    expect(persisted().state.attentionReturns.s1).toBeUndefined();
    expect(persisted().state.positions.s1).toMatchObject({ ...place, filters: pending.filters });
    await useMessagesViewStore.persist.rehydrate();
    expect(useMessagesViewStore.getState().positions.s1?.filters).toEqual(pending.filters);
  });

  it("[REQ:P0-017b] forget removes both the view mode and the position", () => {
    const store = useMessagesViewStore.getState();
    store.setViewMode("s1", "messages");
    store.savePosition("s1", place);
    store.setViewMode("s2", "messages");

    store.forget("s1");

    expect(useMessagesViewStore.getState().viewModes).toEqual({ s2: "messages" });
    expect(useMessagesViewStore.getState().positions).toEqual({});
  });

  it("[REQ:P0-017b] drops positions older than 30 days when it hydrates", async () => {
    const now = Date.now();
    localStorage.setItem(KEY, JSON.stringify({
      version: 1,
      state: {
        viewModes: { fresh: "messages" },
        positions: {
          fresh: { ...place, savedAt: now - 1000 },
          stale: { ...place, savedAt: now - MESSAGES_POSITION_TTL_MS - 1000 },
        },
      },
    }));

    await useMessagesViewStore.persist.rehydrate();

    expect(Object.keys(useMessagesViewStore.getState().positions)).toEqual(["fresh"]);
    expect(useMessagesViewStore.getState().viewModes).toEqual({ fresh: "messages" });
  });

  it("[REQ:P0-017b] migrates a version-0 payload to version 1", async () => {
    localStorage.setItem(KEY, JSON.stringify({ version: 0, state: { viewModes: { s1: "messages" } } }));

    await useMessagesViewStore.persist.rehydrate();

    expect(useMessagesViewStore.getState().viewModes).toEqual({ s1: "messages" });
    expect(useMessagesViewStore.getState().positions).toEqual({});
    expect(persisted().version).toBe(3);
  });
});
