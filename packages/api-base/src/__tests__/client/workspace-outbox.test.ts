import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createWorkspaceOutbox } from "../../client/workspace-outbox.js";

type Entry = { id: string; workspace: string; body: string };

const options = {
  namespace: "test-outbox",
  key: (entry: Entry) => entry.id,
  accept: (entry: unknown, workspace: string): entry is Entry => {
    if (typeof entry !== "object" || entry === null) return false;
    const value = entry as Record<string, unknown>;
    return typeof value.id === "string" && value.workspace === workspace && typeof value.body === "string";
  },
  compare: (a: Entry, b: Entry) => a.body.localeCompare(b.body),
};

function outbox() {
  return createWorkspaceOutbox<Entry>(options);
}

function entry(id: string, workspace: string, body = id): Entry {
  return { id, workspace, body };
}

function dispatchStorage(key: string | null, storageArea: Storage = window.localStorage) {
  window.dispatchEvent(new StorageEvent("storage", { key, storageArea }));
}

describe("workspace outbox", () => {
  beforeEach(() => localStorage.clear());
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
    localStorage.clear();
  });

  it("keeps distinct cross-tab writes and removal without a whole-queue blob", () => {
    const tabA = outbox();
    const tabB = outbox();
    const first = entry("a", "w1", "alpha");
    const second = entry("b", "w1", "beta");

    tabA.put("w1", first);
    tabB.put("w1", second);

    expect(tabB.list("w1")).toEqual([first, second]);
    expect(tabA.get("w1", "a")).toEqual(first);
    expect(localStorage.length).toBe(2);
    expect(localStorage.getItem(tabA.storageKey("w1", "a"))).toBe(JSON.stringify(first));
    expect(JSON.parse(localStorage.getItem(tabA.storageKey("w1", "b"))!)).toEqual(second);

    tabB.remove("w1", "a");
    expect(tabA.list("w1")).toEqual([second]);
    expect(tabA.get("w1", "a")).toBeUndefined();
    expect(localStorage.length).toBe(1);
  });

  it("isolates workspaces and namespaces at the delimiter boundary", () => {
    const box = outbox();
    const short = entry("same", "w", "short");
    const colon = entry("same", "w:x", "colon");
    const long = entry("same", "wx", "long");
    const rawId = entry("a:b", "w", "raw");

    box.put("w", short);
    box.put("w:x", colon);
    box.put("wx", long);
    box.put("w", rawId);

    expect(box.storageKey("w", "a:b")).toBe("test-outbox:w:a:b");
    expect(box.storageKey("w:x", "same")).toBe(`test-outbox:${encodeURIComponent("w:x")}:same`);
    expect(box.list("w")).toEqual([rawId, short]);
    expect(box.list("w:x")).toEqual([colon]);
    expect(box.list("wx")).toEqual([long]);
    expect(box.get("w", "same")).toEqual(short);
    expect(box.get("w:x", "same")).toEqual(colon);
    expect(box.get("wx", "a:b")).toBeUndefined();
  });

  it("ignores malformed, foreign, and key-mismatched records and never overwrites them", () => {
    const box = outbox();
    const malformedKey = box.storageKey("w", "bad");
    localStorage.setItem(malformedKey, "{not json");
    localStorage.setItem(box.storageKey("w", "foreign"), JSON.stringify(entry("foreign", "other")));
    localStorage.setItem(box.storageKey("w", "mismatch"), JSON.stringify(entry("different", "w")));
    localStorage.setItem(box.storageKey("w", "null"), "null");

    expect(box.list("w")).toEqual([]);
    expect(box.get("w", "bad")).toBeUndefined();
    expect(box.get("w", "foreign")).toBeUndefined();
    expect(box.get("w", "mismatch")).toBeUndefined();

    expect(() => box.put("w", entry("bad", "w"))).toThrow();
    for (const id of ["bad", "foreign", "mismatch", "null"]) {
      const key = box.storageKey("w", id);
      const original = localStorage.getItem(key);
      expect(() => box.remove("w", id)).toThrow();
      expect(localStorage.getItem(key)).toBe(original);
    }
    expect(localStorage.getItem(malformedKey)).toBe("{not json");
    expect(() => box.put("w", entry("foreign", "w"))).toThrow();
    expect(localStorage.getItem(box.storageKey("w", "foreign"))).toBe(JSON.stringify(entry("foreign", "other")));
    expect(() => box.put("w", entry("mismatch", "w"))).toThrow();
    expect(localStorage.getItem(box.storageKey("w", "mismatch"))).toBe(JSON.stringify(entry("different", "w")));
    expect(() => box.put("w", entry("null", "w"))).toThrow();
    expect(localStorage.getItem(box.storageKey("w", "null"))).toBe("null");
  });

  it("validates workspace and id and reports storage failures", () => {
    const box = outbox();
    for (const bad of ["", null, undefined] as unknown as string[]) {
      expect(() => box.list(bad)).toThrow();
      expect(() => box.storageKey(bad, "id")).toThrow();
      expect(() => box.get(bad, "id")).toThrow();
    }
    expect(() => box.storageKey("w", "")).toThrow();
    expect(() => box.get("w", "")).toThrow();
    expect(() => box.remove("w", "")).toThrow();

    const denied = (overrides: Record<string, unknown>) => ({
      length: 1,
      key: () => "test-outbox:w:a",
      getItem: () => null,
      setItem: () => {},
      removeItem: () => {},
      ...overrides,
    });

    vi.stubGlobal("localStorage", denied({ setItem: () => { throw new Error("denied"); } }));
    expect(() => box.put("w", entry("a", "w"))).toThrow();

    vi.stubGlobal("localStorage", denied({ getItem: () => { throw new Error("denied"); } }));
    expect(() => box.list("w")).toThrow();
    expect(() => box.get("w", "a")).toThrow();

    vi.stubGlobal("localStorage", denied({
      getItem: () => JSON.stringify(entry("a", "w")),
      removeItem: () => { throw new Error("denied"); },
    }));
    expect(() => box.remove("w", "a")).toThrow();

    vi.stubGlobal("localStorage", undefined);
    expect(() => box.list("w")).toThrow();
  });

  it("keeps the previous entry if serialization changes its identity", () => {
    const box = outbox();
    const original = entry("a", "w");
    box.put("w", original);
    const invalid = { ...original, toJSON: () => entry("b", "w") };
    expect(() => box.put("w", invalid)).toThrow();
    expect(box.list("w")).toEqual([original]);
  });

  it("notifies subscribers for external workspace changes, clear, and unsubscribe only", () => {
    const box = outbox();
    const wsNotify = vi.fn();
    const otherNotify = vi.fn();
    const offWs = box.subscribe("w", wsNotify);
    const offOther = box.subscribe("wx", otherNotify);

    box.put("w", entry("a", "w"));
    expect(wsNotify).not.toHaveBeenCalled();

    dispatchStorage(box.storageKey("w", "a"));
    expect(wsNotify).toHaveBeenCalledTimes(1);
    expect(otherNotify).not.toHaveBeenCalled();

    dispatchStorage(box.storageKey("wx", "a"));
    expect(wsNotify).toHaveBeenCalledTimes(1);
    expect(otherNotify).toHaveBeenCalledTimes(1);

    dispatchStorage(null);
    expect(wsNotify).toHaveBeenCalledTimes(2);
    expect(otherNotify).toHaveBeenCalledTimes(2);

    offWs();
    offWs();
    dispatchStorage(null);
    expect(wsNotify).toHaveBeenCalledTimes(2);
    expect(otherNotify).toHaveBeenCalledTimes(3);
    offOther();
  });

  it("can be imported and used without browser globals", async () => {
    const data = new Map<string, string>();
    const fakeStorage = {
      get length() { return data.size; },
      key: (index: number) => Array.from(data.keys())[index] ?? null,
      getItem: (key: string) => data.get(key) ?? null,
      setItem: (key: string, value: string) => { data.set(key, value); },
      removeItem: (key: string) => { data.delete(key); },
    };
    vi.stubGlobal("window", undefined);
    vi.stubGlobal("localStorage", fakeStorage);
    const mod = await import("../../client/workspace-outbox.js?node-import");
    const box = mod.createWorkspaceOutbox<Entry>(options);
    const value = entry("node", "w");

    box.put("w", value);
    expect(box.list("w")).toEqual([value]);
    expect(box.subscribe("w", () => {})).toBeTypeOf("function");
    box.remove("w", "node");
    expect(box.list("w")).toEqual([]);
  });
});
