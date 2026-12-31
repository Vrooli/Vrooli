import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { createSaveQueue } from "./saveQueue";
import { saveNotice } from "./saveNotice";
import { BrandRequestError } from "../../api/brandRequest";

beforeEach(() => vi.useFakeTimers());
afterEach(() => vi.useRealTimers());

it("keeps a failed save actionable until the latest revision is confirmed", async () => {
  const notice = document.createElement("aside");
  let value = "Old";
  const writes: string[] = [];
  const queue = createSaveQueue((begin) => {
    begin();
    writes.push(value);
    if (writes.length === 1)
      return Promise.reject(
        new BrandRequestError("workspace_error", "Check storage.", 500),
      );
    return Promise.resolve();
  }, saveNotice(notice));
  queue.schedule();
  value = "New";
  queue.schedule();
  await vi.advanceTimersByTimeAsync(10_000);
  expect(writes).toEqual(["New"]);
  expect(notice.querySelector("[role=alert]")?.textContent).toContain(
    "Check storage.",
  );
  expect(notice.querySelector("[data-a=retrySave]")).not.toBeNull();
  expect(queue.dirty).toBe(true);
  value = "Latest";
  await queue.retry();
  expect(writes).toEqual(["New", "Latest"]);
  expect(queue.dirty).toBe(false);
  expect(notice.textContent).toBe("Saved");
  await vi.advanceTimersByTimeAsync(2_000);
  expect(notice.hidden).toBe(true);
});

it("never replaces a conflict with the previous success timer or invites an overwrite", async () => {
  const notice = document.createElement("aside");
  const show = saveNotice(notice);
  show({ state: "saving" });
  expect(notice.textContent).toBe("Saving…");
  show({ state: "saved" });
  show({
    state: "blocked",
    error: new BrandRequestError(
      "revision_conflict",
      "Newer edits exist.",
      412,
    ),
  });
  await vi.advanceTimersByTimeAsync(10_000);
  expect(notice.hidden).toBe(false);
  expect(notice.querySelector("button")?.textContent).toBe("Download edits");
  expect(notice.querySelector("[data-a=retrySave]")).toBeNull();
});

it("does not announce success between a pending write and an intervening edit", async () => {
  let resolve: () => void = () => {};
  const first = new Promise<void>((done) => {
    resolve = done;
  });
  const publish = vi.fn();
  let count = 0;
  const queue = createSaveQueue((begin) => {
    begin();
    return ++count === 1 ? first : Promise.resolve();
  }, publish);
  const write = queue.flush();
  queue.schedule();
  resolve();
  await write;
  expect(queue.dirty).toBe(true);
  expect(publish.mock.calls.map(([s]) => s.state)).toEqual(["saving"]);
  await vi.advanceTimersByTimeAsync(1000);
  expect(count).toBe(2);
  expect(publish.mock.calls.map(([s]) => s.state)).toEqual(["saving", "saved"]);
});

it("never claims an unchanged workspace was saved", async () => {
  const publish = vi.fn();
  const queue = createSaveQueue(() => Promise.resolve(), publish);
  queue.schedule();
  await queue.flush();
  expect(queue.dirty).toBe(false);
  expect(publish).not.toHaveBeenCalled();
});

it("withdraws the last receipt as soon as the next edit arrives", async () => {
  const notice = document.createElement("aside");
  const queue = createSaveQueue((begin) => {
    begin();
    return Promise.resolve();
  }, saveNotice(notice));
  await queue.flush();
  expect(notice.textContent).toBe("Saved");
  queue.schedule();
  expect(notice.textContent).toBe("");
  expect(notice.hidden).toBe(true);
  expect(queue.dirty).toBe(true);
  await vi.advanceTimersByTimeAsync(180);
  expect(notice.textContent).toBe("Saved");
});

it.each([
  "timeout",
  "network",
  "save_unconfirmed",
  "invalid_response",
  "http_502",
  "http_504",
])("offers inspection instead of blind replay after %s", (code) => {
  const notice = document.createElement("aside");
  const show = saveNotice(notice);
  show({
    state: "blocked",
    error: new BrandRequestError(code, "Check the saved version."),
  });
  expect(notice.textContent).toContain("Save unconfirmed");
  expect(notice.querySelector("a")?.href).toBe(location.href);
  expect(notice.querySelector("a")?.target).toBe("_blank");
  expect(notice.querySelector("[data-a=retrySave]")).toBeNull();
  expect(notice.querySelector("[data-a=downloadEdits]")).not.toBeNull();
});
