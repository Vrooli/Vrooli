import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { readFile } from "node:fs/promises";
import { resolve } from "node:path";

const store = vi.hoisted(() => ({
  list: vi.fn<() => Promise<Array<{ id: string; name: string; type: string; addedAt: number; blob: Blob }>>>(),
  put: vi.fn(),
  putMany: vi.fn(),
  remove: vi.fn(),
}));

vi.mock("../../public/frame/frame-store.mjs", () => ({ frameStore: store }));

const markup = await readFile(resolve(process.cwd(), "public/frame/index.html"), "utf8");
const defaultInnerHeight = window.innerHeight;

async function mountFrame() {
  document.documentElement.innerHTML = markup;
  vi.resetModules();
  await import("../../public/frame/frame.mjs");
  await Promise.resolve();
  await Promise.resolve();
}

describe("standalone frame experience", () => {
  beforeEach(() => {
    vi.useFakeTimers();
    localStorage.clear();
    store.list.mockResolvedValue([]);
    store.put.mockReset();
    store.putMany.mockReset().mockResolvedValue(undefined);
    store.remove.mockReset();
    URL.createObjectURL = vi.fn(() => "blob:frame-photo") as typeof URL.createObjectURL;
    URL.revokeObjectURL = vi.fn();
  });

  afterEach(() => {
    vi.clearAllTimers();
    vi.useRealTimers();
    Object.defineProperty(window, "innerHeight", { configurable: true, value: defaultInnerHeight });
    document.documentElement.replaceChildren();
  });

  it("keeps the standalone photo surface local-only and blocks filename markup", async () => {
    const policy = document.createElement("template");
    policy.innerHTML = markup;
    const csp = policy.content.querySelector<HTMLMetaElement>('meta[http-equiv="Content-Security-Policy"]')?.content ?? "";
    expect(csp).not.toBe("");
    const directives = new Map<string, string[]>();
    for (const directive of csp.split(";")) {
      const [name, ...sources] = directive.trim().split(/\s+/);
      if (name) directives.set(name, sources);
    }
    expect(directives.get("default-src")).toEqual(["'none'"]);
    expect(directives.get("connect-src")).toEqual(["'none'"]);
    expect(directives.get("script-src")).toEqual(["'self'"]);
    expect(directives.get("style-src")).toEqual(["'self'"]);
    expect(directives.get("img-src")).toEqual(["'self'", "blob:"]);
    expect(directives.get("worker-src")).toEqual(["'self'"]);
    expect(directives.get("object-src")).toEqual(["'none'"]);
    expect(directives.get("form-action")).toEqual(["'none'"]);
    expect([...directives.values()].flat()).not.toContain("*");
    expect([...directives.values()].flat()).not.toContain("'unsafe-inline'");
    expect(policy.content.querySelector('meta[name="referrer"]')?.getAttribute("content")).toBe("no-referrer");
    expect(policy.content.querySelectorAll("script[src^='http'],link[href^='http']")).toHaveLength(0);
    expect(policy.content.querySelector(".privacy-boundary")?.textContent).toContain("cannot send photo data through fetch, API, or WebSocket requests");
    expect(policy.content.querySelector(".privacy-boundary")?.textContent).toContain("other Portal pages on this site could read them");

    const name = '<img src="https://photos.invalid/private.jpg" onerror="alert(1)">.jpg';
    store.list.mockResolvedValue([{ id: "untrusted-name", name, type: "image/jpeg", addedAt: 1, blob: new Blob(["fixture"], { type: "image/jpeg" }) }]);
    await mountFrame();
    document.querySelector<HTMLButtonElement>("#photo-stage")!.click();
    document.querySelector<HTMLButtonElement>("#manage-photos")!.click();

    expect(document.querySelector("#photo-list")?.textContent).toContain(name);
    expect(document.querySelector("#photo-list img")).toBeNull();
    expect(document.querySelector("#photo-list [onerror]")).toBeNull();
  });

  it("starts in Photos, remembers Widgets, and returns to the launcher with universal exit", async () => {
    await mountFrame();
    expect(document.querySelector("#photo-view")?.hasAttribute("hidden")).toBe(false);
    expect(document.querySelector("#apps-view")?.hasAttribute("hidden")).toBe(true);

    document.querySelector<HTMLButtonElement>('[data-app="widgets"]')!.click();
    expect(localStorage.getItem("vrooli-frame-last-app")).toBe("widgets");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    expect(document.querySelector("#apps-view")?.hasAttribute("hidden")).toBe(false);
    expect(document.querySelector("#last-opened")?.textContent).toContain("Widgets");

    document.documentElement.innerHTML = markup;
    vi.resetModules();
    await import("../../public/frame/frame.mjs");
    await Promise.resolve();
    expect(document.querySelector("#widgets-view")?.hasAttribute("hidden")).toBe(false);
  });

  it("shows and dismisses the photo overlay, advances photos, and returns Home without changing originals", async () => {
    const photos = [
      { id: "one", name: "one.jpg", type: "image/jpeg", addedAt: 1, blob: new Blob(["one"], { type: "image/jpeg" }) },
      { id: "two", name: "two.jpg", type: "image/jpeg", addedAt: 2, blob: new Blob(["two"], { type: "image/jpeg" }) },
    ];
    store.list.mockResolvedValue(photos);
    await mountFrame();

    document.querySelector<HTMLButtonElement>("#photo-stage")!.click();
    expect(document.querySelector("#photo-overlay")?.hasAttribute("hidden")).toBe(false);
    document.querySelector<HTMLButtonElement>("#next-photo")!.click();
    expect(document.querySelector("#photo-count")?.textContent).toContain("2 of 2");
    document.querySelector<HTMLButtonElement>("#frame-home")!.click();
    expect(document.querySelector("#apps-view")?.hasAttribute("hidden")).toBe(false);
    expect(store.remove).not.toHaveBeenCalled();
  });

  it("routes horizontal photo swipes and bottom-edge exit from the full-screen photo button", async () => {
    const photos = [
      { id: "one", name: "one.jpg", type: "image/jpeg", addedAt: 1, blob: new Blob(["one"], { type: "image/jpeg" }) },
      { id: "two", name: "two.jpg", type: "image/jpeg", addedAt: 2, blob: new Blob(["two"], { type: "image/jpeg" }) },
    ];
    store.list.mockResolvedValue(photos);
    Object.defineProperty(window, "innerHeight", { configurable: true, value: 400 });
    await mountFrame();
    const stage = document.querySelector<HTMLButtonElement>("#photo-stage")!;
    const pointer = (type: string, x: number, y: number) => stage.dispatchEvent(new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y }));

    pointer("pointerdown", 260, 180);
    pointer("pointerup", 150, 180);
    expect(document.querySelector("#photo-count")?.textContent).toContain("2 of 2");
    stage.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(document.querySelector("#photo-overlay")?.hasAttribute("hidden")).toBe(true);

    pointer("pointerdown", 210, 380);
    pointer("pointerup", 210, 270);
    stage.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(document.querySelector("#apps-view")?.hasAttribute("hidden")).toBe(false);
    expect(document.querySelector("#photo-overlay")?.hasAttribute("hidden")).toBe(true);

  });

  it("keeps the experience usable when local storage cannot be read", async () => {
    store.list.mockRejectedValue(new Error("local_storage_unavailable"));
    await mountFrame();
    expect(document.querySelector("#photo-view")?.hasAttribute("hidden")).toBe(false);
    expect(document.querySelector("#toast")?.textContent).toContain("does not provide local photo storage");
  });

  it("validates a batch before one atomic local-store write", async () => {
    await mountFrame();
    const input = document.querySelector<HTMLInputElement>("#photo-files")!;
    Object.defineProperty(input, "files", { configurable: true, value: [
      new File(["fixture bytes"], "fixture.jpg", { type: "image/jpeg" }),
      new File(["not an image"], "fixture.svg", { type: "image/svg+xml" }),
    ] });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await Promise.resolve();
    await Promise.resolve();

    expect(store.putMany).toHaveBeenCalledTimes(1);
    expect(store.putMany.mock.calls[0]?.[0]).toHaveLength(1);
    expect(store.put).not.toHaveBeenCalled();
    expect(document.querySelector("#import-status")?.textContent).toContain("1 photo copied");
    expect(document.querySelector("#import-status")?.textContent).toContain("1 unsupported file skipped");
  });

  it("reports a failed atomic batch without claiming that any photo was saved", async () => {
    store.putMany.mockRejectedValue(new Error("quota_exceeded"));
    await mountFrame();
    const input = document.querySelector<HTMLInputElement>("#photo-files")!;
    Object.defineProperty(input, "files", { configurable: true, value: [
      new File(["fixture bytes"], "fixture.jpg", { type: "image/jpeg" }),
      new File(["fixture bytes"], "fixture-2.jpg", { type: "image/jpeg" }),
    ] });
    input.dispatchEvent(new Event("change", { bubbles: true }));
    await Promise.resolve();
    await Promise.resolve();

    expect(store.putMany).toHaveBeenCalledTimes(1);
    expect(document.querySelector("#import-status")?.textContent).toContain("could not save these files");
    expect(document.querySelector("#import-status")?.textContent).not.toContain("copied into this browser");
  });
});
