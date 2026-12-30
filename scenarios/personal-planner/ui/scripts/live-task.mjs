// Deterministic live-update proof run against two already-open Planner pages.
// Both pages must belong to independent, authenticated contexts for the same
// fresh synthetic workspace. This module only observes the real UI and API.
import assert from "node:assert/strict";
import { verifyCalendarConflict } from "./live-calendar-conflict.mjs";
import { randomBytes } from "node:crypto";
import { performance } from "node:perf_hooks";

const WORK = "work.WorkService/";
const CALENDAR = "calendar.CalendarService/";
const CALENDAR_CREATE = "/vrooli.personal_planner.v1." + CALENDAR + "CreateEvent";
const ACTIVE_WORK = { scope: "WORK_ITEM_LIST_SCOPE_ACTIVE", limit: 50 };
const TIMEOUT = 25_000;
const DRAFT_SETTLE_MS = 400;
const now = () => performance.now();
const elapsed = (start, end) => Math.max(0, Math.round(end - start));
const log = (stage) => console.log(`live-task: ${stage}`);
const armed = (promise) => {
  promise.catch(() => {});
  return promise;
};

async function rpc(page, method, input = {}, { allowNotFound = false } = {}) {
  return page.evaluate(async ({ method, input, allowNotFound }) => {
    const response = await fetch("/vrooli.personal_planner.v1." + method, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
      body: JSON.stringify(input),
    });
    if (response.status === 404 && allowNotFound) return null;
    const text = await response.text();
    if (!response.ok) {
      throw new Error(method + " returned " + response.status + (text ? ": " + text.slice(0, 160) : ""));
    }
    return text ? JSON.parse(text) : {};
  }, { method, input, allowNotFound });
}

async function captureByApi(page, title, idempotencyKey) {
  const result = await rpc(page, WORK + "CaptureWork", {
    title,
    description: "",
    remainingMinutes: 5,
    idempotencyKey,
  });
  const item = result?.workItem;
  assert.ok(item?.id, "CaptureWork did not return work item identity");
  assert.equal(item.title, title, "CaptureWork acknowledged a different title");
  assert.ok(Number(item.revision) > 0, "CaptureWork did not return a positive revision");
  return result;
}

const isOpen = (item) => item.status === "WORK_ITEM_STATUS_OPEN" || item.status === 1;
const isPlanned = (item) => item.triageState === "WORK_TRIAGE_STATE_PLANNED" || item.triageState === 2;

async function freshActiveWork(page) {
  const result = await rpc(page, WORK + "ListWorkItems", ACTIVE_WORK);
  return result.workItems ?? [];
}

async function acceptedAllocation(page, item, day, cache) {
  let allocations = cache.get(day);
  if (!allocations) {
    const result = await rpc(page, CALENDAR + "ListAllocations", { startLocalDate: day, endLocalDate: day });
    allocations = result.allocations ?? [];
    cache.set(day, allocations);
  }
  return allocations.find((allocation) =>
    allocation.workItemId === item.id && allocation.state === "accepted") ?? null;
}

function exactTitle(label) {
  return new RegExp("^" + label.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
}

function inboxTitles(page, label) {
  return page.locator(".ibx-item .ti").filter({ hasText: exactTitle(label) });
}

async function waitForInboxMarker(page, label, timeout = TIMEOUT) {
  const titles = inboxTitles(page, label);
  await titles.waitFor({ state: "visible", timeout });
  const at = now();
  assert.equal(await titles.count(), 1, `expected one rendered Inbox title for ${label}`);
  assert.equal(((await titles.textContent()) ?? "").trim(), label, "Inbox title text changed");
  const row = page.locator(".ibx-item").filter({
    has: page.locator(".ti").filter({ hasText: exactTitle(label) }),
  });
  assert.equal(await row.count(), 1, `expected one Inbox row for ${label}`);
  assert.ok(await row.first().isVisible(), "Inbox row is not visible");
  return at;
}

async function ensureInbox(page, name) {
  const path = new URL(page.url()).pathname.replace(/\/+$/, "") || "/";
  if (path !== "/inbox") {
    const nav = page.locator("nav").getByRole("button", { name: /^Inbox\b/ });
    await nav.first().click({ timeout: TIMEOUT });
    await page.waitForURL((url) => (url.pathname.replace(/\/+$/, "") || "/") === "/inbox", { timeout: TIMEOUT });
  }
  const heading = page.locator(".ibx-head h1");
  await heading.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.match(((await heading.textContent()) ?? "").trim(), /^Inbox\b/, `${name} is not showing Inbox`);
  await page.locator(".zero").waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await page.locator(".ibx-item").count(), 0, `${name} Inbox is not empty`);
}

async function ensureCalendar(page, name) {
  const path = new URL(page.url()).pathname.replace(/\/+$/, "") || "/";
  if (path !== "/calendar") {
    const nav = page.locator("nav").getByRole("button", { name: /^Calendar\b/ });
    await nav.first().click({ timeout: TIMEOUT });
    await page.waitForURL((url) => (url.pathname.replace(/\/+$/, "") || "/") === "/calendar", { timeout: TIMEOUT });
  }
  const toolbar = page.locator(".cal-toolbar");
  await toolbar.waitFor({ state: "visible", timeout: TIMEOUT });
  await page.locator(".cal-head").waitFor({ state: "visible", timeout: TIMEOUT });
  const newEvent = toolbar.getByRole("button", { name: "New event", exact: true });
  await newEvent.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await newEvent.count(), 1, `${name} is not showing one New event control`);
}

function calendarEventMarkers(page, label) {
  return page.locator(".dateonly button, .month button.e").filter({ hasText: exactTitle(label) });
}

async function waitForCalendarEventMarker(page, label, timeout = TIMEOUT) {
  const markers = calendarEventMarkers(page, label);
  await markers.waitFor({ state: "visible", timeout });
  const at = now();
  assert.equal(await markers.count(), 1, `expected one rendered Calendar event for ${label}`);
  assert.equal(((await markers.textContent()) ?? "").trim(), label, "Calendar event title text changed");
  return at;
}

async function listCalendarEvents(page, day) {
  const result = await rpc(page, CALENDAR + "ListEvents", { startLocalDate: day, endLocalDate: day });
  if (result.events === undefined) return [];
  if (!Array.isArray(result.events)) throw new Error("calendar event list did not return events");
  return result.events;
}

async function lookupCalendarEventByKey(page, key) {
  const result = await rpc(page, CALENDAR + "GetEventCommandStatus", { idempotencyKey: key }, { allowNotFound: true });
  return result?.event ?? null;
}

async function readPendingCalendarCreate(page, title) {
  return page.evaluate((title) => {
    const prefix = "personal-planner:calendar-pending:v2:";
    const matches = [];
    for (let i = 0; i < window.localStorage.length; i += 1) {
      const storageKey = window.localStorage.key(i);
      if (!storageKey?.startsWith(prefix)) continue;
      const raw = window.localStorage.getItem(storageKey);
      if (!raw) continue;
      let entry;
      try { entry = JSON.parse(raw); } catch { continue; }
      if (entry?.input?.title !== title || !entry.workspace || !entry.key) continue;
      if (storageKey !== prefix + encodeURIComponent(entry.workspace) + ":" + entry.key) continue;
      matches.push({ storageKey, key: entry.key, input: entry.input });
    }
    return matches;
  }, title);
}

async function armCalendarContinuity(page, token) {
  const armedAt = await page.evaluate((token) => {
    const head = document.querySelector(".cal-head");
    if (!head) return false;
    window.__plannerLiveProof = token;
    head.__plannerLiveProof = token;
    return true;
  }, token);
  assert.equal(armedAt, true, "Calendar head is missing before the offline proof");
}

async function assertCalendarContinuity(page, token, name) {
  const current = await page.evaluate(() => ({
    path: window.location.pathname.replace(/\/+$/, "") || "/",
    windowToken: window.__plannerLiveProof ?? null,
    headToken: document.querySelector(".cal-head")?.__plannerLiveProof ?? null,
  }));
  assert.equal(current.path, "/calendar", `${name} left Calendar`);
  assert.equal(current.windowToken, token, `${name} reloaded during the calendar offline reconnect`);
  assert.equal(current.headToken, token, `${name} remounted the Calendar route during the calendar offline reconnect`);
}

async function openNewEventEditor(page) {
  const newEvent = page.locator(".cal-toolbar").getByRole("button", { name: "New event", exact: true });
  await newEvent.click({ timeout: TIMEOUT });
  const dialog = page.getByRole("dialog", { name: "Event editor", exact: true });
  await dialog.waitFor({ state: "visible", timeout: TIMEOUT });
  const title = dialog.getByLabel("Title", { exact: true });
  await title.waitFor({ state: "visible", timeout: TIMEOUT });
  return { dialog, title };
}

function isLiveChangeResponse(response, page) {
  try {
    const url = new URL(response.url());
    return url.origin === new URL(page.url()).origin
      && url.pathname.endsWith("/vrooli.live_change.v1.ChangeFeedService/WatchChanges")
      && response.request().method() === "POST"
      && Boolean(response.request().postDataJSON()?.after);
  } catch {
    return false;
  }
}

function isCaptureResponse(response) {
  try {
    return response.request().method() === "POST"
      && new URL(response.url()).pathname.endsWith("/vrooli.personal_planner.v1.work.WorkService/CaptureWork");
  } catch {
    return false;
  }
}

async function waitForCursorSubscription(page) {
  const response = await page.waitForResponse((r) => isLiveChangeResponse(r, page), { timeout: TIMEOUT });
  assert.equal(response.status(), 200, "live change subscription was rejected");
}

async function openCapture(page) {
  const buttons = page.getByRole("button", { name: "Capture", exact: true });
  await buttons.first().waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await buttons.count(), 1, "expected one Capture control");
  await buttons.click({ timeout: TIMEOUT });
  const input = page.getByRole("textbox", { name: "Capture or search", exact: true });
  await input.waitFor({ state: "visible", timeout: TIMEOUT });
  return input;
}

async function captureViaUi(page, remotePage, label) {
  const input = await openCapture(page);
  await input.fill(label);
  assert.equal(await input.inputValue(), label, "Capture draft was not entered intact");
  const localSeen = armed(waitForInboxMarker(page, label));
  const remoteSeen = armed(waitForInboxMarker(remotePage, label));
  const responsePromise = page.waitForResponse(isCaptureResponse, { timeout: TIMEOUT });
  const startedAt = now();
  await input.press("Enter");
  const response = await responsePromise;
  assert.equal(response.status(), 200, "CaptureWork UI request was rejected");
  await input.waitFor({ state: "hidden", timeout: TIMEOUT });
  const [localAt, remoteAt] = await Promise.all([localSeen, remoteSeen]);
  return { localMs: elapsed(startedAt, localAt), remoteMs: elapsed(startedAt, remoteAt) };
}

export async function liveTask(first, second) {
  assert.ok(first && second && first !== second, "two distinct pages are required");
  assert.notEqual(first.context(), second.context(), "pages must use independent browser contexts");
  assert.equal(new URL(first.url()).origin, new URL(second.url()).origin, "pages must share one origin");

  // Synthetic words contain no day, time, length, repeat, or goal tokens, so
  // Capture leaves every item in the timezone-independent Inbox.
  const run = randomBytes(6).toString("hex");
  const label = (role) => `Zed ${role} ${run}`;
  const key = (role) => `live-proof:${role}:${randomBytes(8).toString("hex")}`;

  log("inbox");
  await Promise.all([ensureInbox(first, "first"), ensureInbox(second, "second")]);
  const fresh = await freshActiveWork(first);
  assert.equal(fresh.length, 0, "a fresh synthetic workspace is required");

  log("subscriptions");
  await Promise.all([waitForCursorSubscription(first), waitForCursorSubscription(second)]);
  await Promise.all([first.locator(".ibx-head h1").waitFor({ state: "visible" }), second.locator(".ibx-head h1").waitFor({ state: "visible" })]);

  log("api");
  const agentLabel = label("agent");
  const firstAgentSeen = armed(waitForInboxMarker(first, agentLabel));
  const secondAgentSeen = armed(waitForInboxMarker(second, agentLabel));
  await captureByApi(first, agentLabel, key("agent"));
  const acknowledgedAt = now();
  const [firstAgentAt, secondAgentAt] = await Promise.all([firstAgentSeen, secondAgentSeen]);
  const apiAcknowledgmentToVisibleMs = {
    first: elapsed(acknowledgedAt, firstAgentAt),
    second: elapsed(acknowledgedAt, secondAgentAt),
  };

  log("ui-first");
  const firstLabel = label("first");
  const firstWrite = await captureViaUi(first, second, firstLabel);

  log("ui-second");
  const secondLabel = label("second");
  const secondWrite = await captureViaUi(second, first, secondLabel);

  log("draft");
  const draftLabel = label("draft");
  const deferredLabel = label("deferred");
  const draftInput = await openCapture(first);
  await draftInput.fill(draftLabel);
  assert.equal(await draftInput.inputValue(), draftLabel, "Capture draft was not entered intact");
  const deferredSeenBySecond = armed(waitForInboxMarker(second, deferredLabel));
  const liveSeenByFirst = first.waitForResponse((r) => isLiveChangeResponse(r, first), { timeout: TIMEOUT });
  await captureByApi(second, deferredLabel, key("deferred"));
  await deferredSeenBySecond;
  const liveResponse = await liveSeenByFirst;
  assert.equal(liveResponse.status(), 200, "live change notification failed during draft");
  // Give a non-deferred refresh time to apply; either way, the open draft must survive.
  await first.waitForTimeout(DRAFT_SETTLE_MS);
  await draftInput.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await draftInput.inputValue(), draftLabel, "live update replaced the open Capture draft");
  assert.equal(await inboxTitles(first, draftLabel).count(), 0, "unsubmitted draft was accidentally committed");
  const closeStartedAt = now();
  await draftInput.press("Escape");
  await draftInput.waitFor({ state: "hidden", timeout: TIMEOUT });
  const deferredAt = await waitForInboxMarker(first, deferredLabel);
  const draftCloseCatchUpMs = elapsed(closeStartedAt, deferredAt);

  log("offline");
  const offlineLabel = label("offline");
  const offlineContext = first.context();
  const offlineStatus = first.locator('[data-live-state="offline"]');
  let restoredAt;
  try {
    await offlineContext.setOffline(true);
    await offlineStatus.waitFor({ state: "visible", timeout: TIMEOUT });
    const offlineSecondSeen = armed(waitForInboxMarker(second, offlineLabel));
    await captureByApi(second, offlineLabel, key("offline"));
    await offlineSecondSeen;
    assert.equal(await inboxTitles(first, offlineLabel).count(), 0, "offline page received a remote write");
  } finally {
    await offlineContext.setOffline(false);
    restoredAt = now();
  }
  const offlineFirstAt = await waitForInboxMarker(first, offlineLabel, TIMEOUT);
  await offlineStatus.waitFor({ state: "hidden", timeout: TIMEOUT });
  const offlineCatchUpMs = elapsed(restoredAt, offlineFirstAt);

  log("verify");
  const markers = [agentLabel, firstLabel, secondLabel, deferredLabel, offlineLabel];
  const rendered = {};
  for (const [name, page] of [["first", first], ["second", second]]) {
    await page.locator(".ibx-head h1").waitFor({ state: "visible", timeout: TIMEOUT });
    assert.match(((await page.locator(".ibx-head h1").textContent()) ?? "").trim(), /^Inbox\b/, `${name} left Inbox`);
    const titles = (await page.locator(".ibx-item .ti").allTextContents()).map((text) => text.trim());
    assert.equal(await page.locator(".ibx-item").count(), titles.length, `${name} Inbox rows and titles disagree`);
    assert.equal(new Set(titles).size, titles.length, `${name} Inbox renders duplicate titles`);
    for (const title of titles) assert.ok(markers.includes(title), `${name} Inbox renders an unexpected item`);
    assert.equal(await inboxTitles(page, draftLabel).count(), 0, "unsubmitted draft is rendered as an item");
    rendered[name] = new Set(titles);
  }

  // Read fresh state through both authenticated contexts. Automatic placement
  // may move flexible captures out of the Inbox after their live checkpoint;
  // that is valid only when the persisted domain state explains the move.
  const [firstItems, secondItems] = await Promise.all([freshActiveWork(first), freshActiveWork(second)]);
  for (const [name, items] of [["first", firstItems], ["second", secondItems]]) {
    assert.deepEqual(items.map((item) => item.title).sort(), [...markers].sort(), `${name} persisted titles are missing or changed`);
    assert.ok(!items.some((item) => item.title === draftLabel), "unsubmitted draft was persisted");
  }
  assert.deepEqual(
    firstItems.map((item) => `${item.id}:${item.title}`).sort(),
    secondItems.map((item) => `${item.id}:${item.title}`).sort(),
    "independent contexts read different workspaces",
  );
  const byTitle = new Map(firstItems.map((item) => [item.title, item]));
  const allocationCache = new Map();
  const leftInbox = new Set();
  for (const marker of markers) {
    const item = byTitle.get(marker);
    assert.ok(item?.id && Number(item.revision) > 0, `${marker} lost durable identity`);
    assert.ok(isOpen(item), `${marker} is no longer open persisted work`);
    const missingFrom = ["first", "second"].filter((name) => !rendered[name].has(marker));
    if (!missingFrom.length) continue;
    leftInbox.add(marker);
    assert.ok(isPlanned(item), `${marker} left Inbox on ${missingFrom.join("/")} without planned state`);
    assert.match(item.latestReservedDate ?? "", /^\d{4}-\d{2}-\d{2}$/, `${marker} is planned without a reserved date`);
    const allocation = await acceptedAllocation(first, item, item.latestReservedDate, allocationCache);
    assert.ok(allocation, `${marker} is planned without an accepted calendar allocation`);
    assert.equal(allocation.flexible, true, `${marker} left Inbox without automatic flexible placement`);
  }

  log("calendar");
  await Promise.all([ensureCalendar(first, "first"), ensureCalendar(second, "second")]);
  const continuityToken = randomBytes(8).toString("hex");
  await Promise.all([armCalendarContinuity(first, continuityToken), armCalendarContinuity(second, continuityToken)]);
  let calendarCreateRequests = 0;
  const countCalendarCreate = (request) => {
    try {
      if (request.method() === "POST" && new URL(request.url()).pathname === CALENDAR_CREATE) {
        calendarCreateRequests += 1;
      }
    } catch {
      // Ignore non-URL request records.
    }
  };
  first.on("request", countCalendarCreate);
  second.on("request", countCalendarCreate);
  const calendarLabel = label("calendar");
  const eventNotes = `Synthetic calendar proof ${run}`;
  let eventDay;
  let eventEndDate;
  let eventTimezone;
  let pendingKey;
  let calendarRestoredAt;

  try {
    await offlineContext.setOffline(true);
    await offlineStatus.waitFor({ state: "visible", timeout: TIMEOUT });
    const { dialog, title } = await openNewEventEditor(first);
    eventDay = ((await dialog.getByLabel("Date", { exact: true }).inputValue()) ?? "").trim();
    assert.match(eventDay, /^\d{4}-\d{2}-\d{2}$/, "New event did not start on a valid civil date");
    await first.waitForFunction(() => {
      const input = document.querySelector('input[aria-label="Time zone"]');
      return input instanceof HTMLInputElement && input.value.trim().length > 0;
    }, null, { timeout: TIMEOUT });
    eventTimezone = ((await dialog.getByLabel("Time zone", { exact: true }).inputValue()) ?? "").trim();
    await title.fill(calendarLabel);
    assert.equal(await title.inputValue(), calendarLabel, "Calendar event title was not entered intact");
    const notes = dialog.getByLabel("Notes", { exact: true });
    await notes.fill(eventNotes);
    assert.equal(await notes.inputValue(), eventNotes, "Calendar event notes were not entered intact");
    const allDay = dialog.getByRole("checkbox", { name: "All day", exact: true });
    await allDay.check({ timeout: TIMEOUT });
    assert.equal(await allDay.isChecked(), true, "All day was not selected");
    eventEndDate = ((await dialog.getByLabel("Ends before", { exact: true }).inputValue()) ?? "").trim();
    assert.match(eventEndDate, /^\d{4}-\d{2}-\d{2}$/, "All-day event did not have a civil exclusive end");
    assert.ok(eventEndDate > eventDay, "All-day event end is not after its start");

    await dialog.getByRole("button", { name: "Review event", exact: true }).click({ timeout: TIMEOUT });
    await dialog.getByText("Review before saving", { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    await dialog.getByText("Nothing is written until you save this reviewed event.", { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    const reviewed = (await dialog.textContent()) ?? "";
    assert.ok(reviewed.includes(calendarLabel), "Review did not show the synthetic event title");
    assert.ok(reviewed.includes(eventNotes), "Review did not show the synthetic event notes");
    const beforeSave = await listCalendarEvents(second, eventDay);
    assert.equal(beforeSave.filter((event) => event.title === calendarLabel).length, 0, "event existed before the reviewed save");

    await dialog.getByRole("button", { name: "Save event", exact: true }).click({ timeout: TIMEOUT });
    await dialog.getByText("Reviewed event kept safely. It will be checked when the connection returns.", { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
    const pendingList = dialog.locator('section[aria-label="Waiting to connect"]');
    await pendingList.waitFor({ state: "visible", timeout: TIMEOUT });
    assert.equal(await pendingList.locator("b").filter({ hasText: exactTitle(calendarLabel) }).count(), 1, "pending UI did not show the reviewed event once");
    assert.equal(await dialog.getByText("Pending events: 1", { exact: true }).count(), 1, "event editor pending count was not one");
    assert.equal(await dialog.getByRole("button", { name: "Check now", exact: true }).count(), 1, "event editor did not offer pending reconciliation");
    const pendingNotice = first.locator(".cal-toolbar").getByRole("button", { name: "Pending events: 1", exact: true });
    await pendingNotice.waitFor({ state: "visible", timeout: TIMEOUT });
    assert.equal(await pendingNotice.count(), 1, "Calendar pending notice did not show one queued event");

    const pendingEntries = await readPendingCalendarCreate(first, calendarLabel);
    assert.equal(pendingEntries.length, 1, "offline reviewed event was not persisted under one workspace key");
    const pending = pendingEntries[0];
    pendingKey = pending.key;
    assert.match(pendingKey, /^event:/, "pending reviewed event lost its event command key");
    assert.equal(pending.input.title, calendarLabel, "pending event title changed");
    assert.equal(pending.input.notes, eventNotes, "pending event notes changed");
    assert.equal(pending.input.all_day, true, "pending event lost its all-day flag");
    assert.equal(pending.input.start_date, eventDay, "pending event start date changed");
    assert.equal(pending.input.end_date_exclusive, eventEndDate, "pending event end date changed");
    assert.equal(pending.input.availability, "busy", "pending event availability changed");
    assert.equal(pending.input.event_kind, "personal", "pending event kind changed");
    assert.equal(pending.input.timezone, eventTimezone, "pending event timezone changed");

    await dialog.getByRole("button", { name: "Close", exact: true }).last().click({ timeout: TIMEOUT });
    await dialog.waitFor({ state: "hidden", timeout: TIMEOUT });
    assert.equal(await calendarEventMarkers(first, calendarLabel).count(), 0, "offline event rendered before reconnect");
    assert.equal(await calendarEventMarkers(second, calendarLabel).count(), 0, "offline event reached the second view before reconnect");
    const beforeReconnect = await listCalendarEvents(second, eventDay);
    assert.equal(beforeReconnect.filter((event) => event.title === calendarLabel).length, 0, "offline event persisted before reconnect");
    assert.equal(calendarCreateRequests, 0, "offline reviewed save sent a calendar event write");
  } finally {
    await offlineContext.setOffline(false);
    calendarRestoredAt = now();
  }

  log("calendar-reconnect");
  const [firstEventAt, secondEventAt] = await Promise.all([
    waitForCalendarEventMarker(first, calendarLabel),
    waitForCalendarEventMarker(second, calendarLabel),
  ]);
  const calendarCatchUpMs = {
    first: elapsed(calendarRestoredAt, firstEventAt),
    second: elapsed(calendarRestoredAt, secondEventAt),
  };
  await Promise.all([
    assertCalendarContinuity(first, continuityToken, "first"),
    assertCalendarContinuity(second, continuityToken, "second"),
  ]);
  assert.equal(await first.locator(".cal-toolbar").getByRole("button", { name: /^Pending events:/ }).count(), 0, "pending notice remained after reconnect");
  assert.equal((await readPendingCalendarCreate(first, calendarLabel)).length, 0, "pending reviewed event remained queued after reconnect");
  assert.equal(calendarCreateRequests, 1, "reconnect did not send exactly one calendar event write");
  first.off("request", countCalendarCreate);
  second.off("request", countCalendarCreate);

  log("calendar-verify");
  const [firstEvents, secondEvents] = await Promise.all([
    listCalendarEvents(first, eventDay),
    listCalendarEvents(second, eventDay),
  ]);
  const persisted = {};
  for (const [name, events] of [["first", firstEvents], ["second", secondEvents]]) {
    const hits = events.filter((event) => event.title === calendarLabel);
    assert.equal(hits.length, 1, `${name} persisted ${hits.length} matching calendar events instead of one`);
    const event = hits[0];
    assert.ok(event.id, `${name} persisted calendar event lost its identity`);
    assert.equal(event.title, calendarLabel, `${name} persisted calendar event title changed`);
    assert.equal(event.notes, eventNotes, `${name} persisted calendar event notes changed`);
    assert.equal(event.allDay, true, `${name} persisted calendar event lost its all-day flag`);
    assert.equal(event.startDate, eventDay, `${name} persisted calendar event start date changed`);
    assert.equal(event.endDateExclusive, eventEndDate, `${name} persisted calendar event end date changed`);
    assert.equal(event.availability, "busy", `${name} persisted calendar event availability changed`);
    assert.equal(event.eventKind, "personal", `${name} persisted calendar event kind changed`);
    assert.equal(event.timezone, eventTimezone, `${name} persisted calendar event timezone changed`);
    assert.ok(Number(event.revision) > 0, `${name} persisted calendar event has no positive revision`);
    assert.ok(!event.canceled, `${name} persisted calendar event is canceled`);
    persisted[name] = event;
  }
  assert.equal(persisted.first.id, persisted.second.id, "independent contexts read different calendar event identities");
  assert.equal(persisted.first.revision, persisted.second.revision, "independent contexts read different calendar event revisions");
  const [firstByKey, secondByKey] = await Promise.all([
    lookupCalendarEventByKey(first, pendingKey),
    lookupCalendarEventByKey(second, pendingKey),
  ]);
  for (const [name, event] of [["first", firstByKey], ["second", secondByKey]]) {
    assert.ok(event, `${name} could not read the reconciled event by its reviewed command key`);
    assert.equal(event.id, persisted.first.id, `${name} command key resolved to a different event`);
    assert.equal(event.title, calendarLabel, `${name} command key resolved to a different title`);
  }

  const calendarConflict = await verifyCalendarConflict(first, second, persisted.first);
  log("done");
  return {
    ok: true,
    surface: "inbox",
    allLiveUpdatesObserved: true,
    apiAcknowledgmentToVisibleMs,
    userWriteToRemoteVisibleMs: {
      firstToSecond: firstWrite.remoteMs,
      secondToFirst: secondWrite.remoteMs,
    },
    draft: {
      preserved: true,
      visibleAfterClosingDraftMs: draftCloseCatchUpMs,
    },
    offlineCatchUp: {
      detected: true,
      visibleAfterReconnectMs: offlineCatchUpMs,
    },
    inboxAtEnd: { first: rendered.first.size, second: rendered.second.size },
    persistedWorkItems: markers.length,
    leftInboxNaturally: leftInbox.size,
    scheduledReasonsVerified: leftInbox.size,
    calendarConflict,
    calendarOffline: {
      reviewed: true,
      pendingPersisted: true,
      noWriteBeforeReconnect: true,
      noReload: true,
      noRouteRemount: true,
      visibleAfterReconnectMs: calendarCatchUpMs,
      createRequests: calendarCreateRequests,
      matchingPersistedEvents: 1,
      sameEventInBothViews: true,
      idempotencyKeyReconciled: true,
    },
  };
}
