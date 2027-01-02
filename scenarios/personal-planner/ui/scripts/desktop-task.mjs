// Run on a Playwright page opened by the private desktop test harness.
// The first visit needs a fresh, disposable profile. Keep the returned
// receipt in memory for subsequent visits with a new window and API process.
import assert from "node:assert/strict";
import { createHash, randomBytes } from "node:crypto";

const work = "work.WorkService/";

async function read(page, method, input = {}) {
  return page.evaluate(async ({ method, input }) => {
    const response = await fetch("/vrooli.personal_planner.v1." + method, {
      method: "POST",
      headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
      body: JSON.stringify(input),
    });
    if (!response.ok) throw new Error(method + " returned " + response.status);
    return response.json();
  }, { method, input });
}

export async function desktopTask(page, previous) {
  const capture = page.getByRole("button", { name: "Capture", exact: true });
  const input = page.getByRole("textbox", { name: "Capture or search" });
  await capture.waitFor();
  // Letters keep this identifier out of the natural-language time parser.
  const marker = previous?.marker ?? String.fromCharCode(...randomBytes(10).map((n) => 97 + n % 26));
  const title = "Return library books " + marker;
  if (!previous) {
    const { workItems } = await read(page, work + "ListWorkItems");
    assert.equal(workItems?.length ?? 0, 0, "a fresh planner is required");
    // An explicit time pins this block. A floating item may legitimately
    // leave the Inbox as soon as the planner finds a place for it.
    await capture.click();
    await input.fill(title + " tomorrow 10am 30m");
    const [saved] = await Promise.all([
      page.waitForResponse((response) => new URL(response.url()).pathname.endsWith(work + "CaptureWork")),
      input.press("Enter"),
    ]);
    assert.equal(saved.status(), 200, "capture rejected");
    await input.waitFor({ state: "hidden" });
  }
  await capture.click();
  await input.fill(marker);
  await page.getByRole("button", { name: title, exact: true }).click();
  await page.getByRole("textbox").filter({ hasText: title }).waitFor();

  const { workItems } = await read(page, work + "ListWorkItems");
  assert.equal(workItems?.length, 1);
  const [task] = workItems;
  assert.equal(task.title, title);
  assert.ok(task.id && Number(task.revision) > 0, "missing durable item identity");
  assert.equal(task.remainingMinutes, 30);
  const day = task.latestReservedDate;
  assert.match(day, /^\d{4}-\d{2}-\d{2}$/);
  const { items } = await read(page, "calendar.CalendarService/ListCalendarFeed", { startLocalDate: day, endLocalDate: day });
  const blocks = items.filter((entry) => entry.workItemId === task.id);
  assert.equal(blocks.length, 1, "missing or repeated appointment");
  const [block] = blocks;
  assert.equal(block.title, title);
  assert.equal(block.startMinute, 600);
  assert.equal(block.endMinute, 630);
  assert.ok(block.refId && !block.flexible, "missing pinned appointment");
  const digest = createHash("sha256").update(JSON.stringify([task, block])).digest("hex");
  if (previous) assert.equal(digest, previous.digest, "saved task or calendar block changed");
  return { marker, digest, items: workItems.length, appointments: blocks.length };
}
