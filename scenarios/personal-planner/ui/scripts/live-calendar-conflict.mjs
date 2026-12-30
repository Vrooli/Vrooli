// Deterministic stale-editor proof for one persisted synthetic calendar event.
// Both pages are already open on Calendar in independent authenticated contexts
// for the same workspace. This module only drives the real UI and typed Connect.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { performance } from "node:perf_hooks";

const CALENDAR = "calendar.CalendarService/";
const TIMEOUT = 25_000;
const SETTLE_MS = 400;
const now = () => performance.now();
const elapsed = (start, end) => Math.max(0, Math.round(end - start));
const log = (stage) => console.log(`live-calendar-conflict: ${stage}`);

function exactText(value) {
  return new RegExp("^" + value.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "$");
}

async function rpcResult(page, method, input = {}) {
  return page.evaluate(async ({ method, input }) => {
    const response = await fetch("/vrooli.personal_planner.v1." + method, {
      method: "POST",
      credentials: "same-origin",
      cache: "no-store",
      headers: { "Content-Type": "application/json", "Connect-Protocol-Version": "1" },
      body: JSON.stringify(input),
    });
    const text = await response.text();
    let data = null;
    if (text) {
      try { data = JSON.parse(text); } catch { /* keep the raw text for diagnostics */ }
    }
    return { ok: response.ok, status: response.status, data, text: text.slice(0, 240) };
  }, { method, input });
}

async function rpc(page, method, input = {}) {
  const result = await rpcResult(page, method, input);
  if (!result.ok) {
    throw new Error(method + " returned " + result.status + (result.text ? ": " + result.text : ""));
  }
  return result.data ?? {};
}

function isLiveChangeRequest(request, page) {
  try {
    const url = new URL(request.url());
    return url.origin === new URL(page.url()).origin
      && url.pathname.endsWith("/vrooli.live_change.v1.ChangeFeedService/WatchChanges")
      && request.method() === "POST"
      && Boolean(request.postDataJSON()?.after);
  } catch {
    return false;
  }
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

function isCalendarUpdateResponse(response, page) {
  try {
    const url = new URL(response.url());
    return url.origin === new URL(page.url()).origin
      && url.pathname.endsWith("/vrooli.personal_planner.v1.calendar.CalendarService/UpdateEvent")
      && response.request().method() === "POST";
  } catch {
    return false;
  }
}

// Wait for a WatchChanges reply whose cursor actually advanced. A timed-out
// long poll can return the unchanged cursor, which is not an incoming change.
async function waitForLiveChange(page, timeout = TIMEOUT) {
  const deadline = Date.now() + timeout;
  while (Date.now() < deadline) {
    const remaining = Math.max(1, deadline - Date.now());
    const response = await page.waitForResponse((r) => isLiveChangeResponse(r, page), { timeout: remaining });
    let after = null;
    try { after = response.request().postDataJSON()?.after ?? null; } catch { /* ignore malformed body */ }
    let cursor = null;
    try {
      const body = await response.json();
      cursor = typeof body?.cursor === "string" ? body.cursor : null;
    } catch { /* ignore unreadable body */ }
    if (response.status() === 200 && typeof cursor === "string" && cursor !== after) {
      return { status: response.status(), at: now() };
    }
  }
  throw new Error("calendar conflict did not observe an incoming live change");
}

function hasCompleteEvent(event) {
  const allDay = event?.all_day ?? event?.allDay;
  if (typeof event?.timezone !== "string" || !event.timezone || typeof event.availability !== "string") return false;
  if (typeof allDay !== "boolean") return false;
  if (allDay) {
    return typeof (event.start_date ?? event.startDate) === "string"
      && typeof (event.end_date_exclusive ?? event.endDateExclusive) === "string";
  }
  return typeof (event.start_at ?? event.startAt) === "string"
    && typeof (event.end_at ?? event.endAt) === "string";
}

async function completeEvent(page, event) {
  if (hasCompleteEvent(event)) return event;
  const response = await rpc(page, CALENDAR + "GetEvent", { eventId: event.id });
  const remote = response?.event;
  assert.ok(remote?.id, "GetEvent did not return the durable event");
  assert.equal(remote.id, event.id, "GetEvent returned a different event");
  assert.equal(Number(remote.revision), Number(event.revision), "input event revision is not current");
  assert.equal(remote.title, event.title, "input event title is not current");
  assert.equal(remote.notes, event.notes, "input event notes are not current");
  return remote;
}

function wireEvent(event, overrides = {}) {
  assert.ok(event?.id, "a persisted calendar event with an id is required");
  const revision = Number(event.revision);
  assert.ok(Number.isFinite(revision) && revision > 0, "a positive event revision is required");
  const title = overrides.title ?? event.title;
  const notes = overrides.notes ?? event.notes;
  assert.equal(typeof title, "string");
  assert.ok(title.trim().length > 0, "event title is required");
  assert.equal(typeof notes, "string");
  const allDay = event.all_day ?? event.allDay;
  const startDate = event.start_date ?? event.startDate ?? "";
  const endDateExclusive = event.end_date_exclusive ?? event.endDateExclusive ?? "";
  const startAt = event.start_at ?? event.startAt ?? "";
  const endAt = event.end_at ?? event.endAt ?? "";
  assert.equal(typeof event.timezone, "string");
  assert.ok(event.timezone.length > 0, "event timezone is required");
  assert.equal(typeof allDay, "boolean", "event all-day flag is required");
  if (allDay) {
    assert.match(startDate, /^\d{4}-\d{2}-\d{2}$/, "date-only event start date is invalid");
    assert.match(endDateExclusive, /^\d{4}-\d{2}-\d{2}$/, "date-only event end date is invalid");
  } else {
    assert.ok(startAt && endAt, "timed event instants are required");
  }
  return {
    id: event.id,
    title,
    subject: event.subject ?? "",
    notes,
    location: event.location ?? "",
    eventKind: event.event_kind ?? event.eventKind ?? "personal",
    availability: event.availability ?? "busy",
    timezone: event.timezone,
    allDay,
    startDate,
    endDateExclusive,
    startAt,
    endAt,
  };
}

async function openEventEditor(page, title) {
  const eventButton = page.getByRole("button", { name: exactText(title), exact: true });
  await eventButton.first().waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await eventButton.count(), 1, "expected one accessible calendar event marker");
  await eventButton.click({ timeout: TIMEOUT });

  const eventDrawer = page.getByRole("dialog", { name: exactText(title), exact: true });
  await eventDrawer.waitFor({ state: "visible", timeout: TIMEOUT });
  const edit = eventDrawer.getByRole("button", { name: "Edit event", exact: true });
  await edit.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await edit.count(), 1, "expected one Edit event control");
  await edit.click({ timeout: TIMEOUT });

  const editor = page.getByRole("dialog", { name: "Event editor", exact: true });
  await editor.waitFor({ state: "visible", timeout: TIMEOUT });
  return editor;
}

export async function verifyCalendarConflict(first, second, event) {
  const startedAt = now();
  assert.ok(first && second && first !== second, "two distinct pages are required");
  assert.notEqual(first.context(), second.context(), "pages must use independent browser contexts");
  assert.equal(new URL(first.url()).origin, new URL(second.url()).origin, "pages must share one origin");
  assert.ok(event?.id, "persisted calendar event is required");
  assert.equal(typeof event.title, "string");
  assert.ok(event.title.length > 0, "persisted event title is required");
  assert.equal(typeof event.notes, "string", "persisted event notes are required");
  const baseRevision = Number(event.revision);
  assert.ok(Number.isFinite(baseRevision) && baseRevision > 0, "persisted event needs a positive revision");

  const source = await completeEvent(first, event);
  const sourceAllDay = source.all_day ?? source.allDay;
  const sourceStartDate = source.start_date ?? source.startDate ?? "";
  const sourceEndDate = source.end_date_exclusive ?? source.endDateExclusive ?? "";
  const marker = randomBytes(4).toString("hex");
  const draftTitle = `Draft ${marker}`;
  const draftNotes = `First draft ${marker}: ${source.notes}`.slice(0, 2000);
  const remoteNotes = `Second update ${marker}: ${source.notes}`.slice(0, 2000);
  assert.notEqual(draftTitle, source.title, "draft title must differ from the persisted title");
  assert.notEqual(draftNotes, source.notes, "draft notes must differ from the persisted notes");
  assert.notEqual(remoteNotes, source.notes, "remote notes must differ from the persisted notes");
  assert.notEqual(remoteNotes, draftNotes, "remote notes must differ from the draft notes");

  // Wait for a fresh long poll so the remote write is delivered while the
  // editor draft is open, even if the previous poll was already settling.
  log("live-window");
  await first.waitForRequest((request) => isLiveChangeRequest(request, first), { timeout: TIMEOUT });

  log("open-editor");
  const editorStartedAt = now();
  const editor = await openEventEditor(first, source.title);
  const titleField = editor.getByLabel("Title", { exact: true });
  const notesField = editor.getByLabel("Notes", { exact: true });
  await titleField.waitFor({ state: "visible", timeout: TIMEOUT });
  await notesField.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await titleField.inputValue(), source.title, "event editor did not load the persisted title");
  assert.equal(await notesField.inputValue(), source.notes, "event editor did not load the persisted notes");
  const editorOpenedMs = elapsed(editorStartedAt, now());

  log("draft");
  await titleField.fill(draftTitle);
  await notesField.fill(draftNotes);
  assert.equal(await titleField.inputValue(), draftTitle, "draft title was not entered intact");
  assert.equal(await notesField.inputValue(), draftNotes, "draft notes were not entered intact");

  log("remote-update");
  const remoteEvent = wireEvent(source, { notes: remoteNotes });
  const liveSeen = waitForLiveChange(first);
  const updateStartedAt = now();
  const updated = await rpc(second, CALENDAR + "UpdateEvent", {
    event: remoteEvent,
    expectedRevision: baseRevision,
  });
  const updateAcknowledgedAt = now();
  const updatedEvent = updated?.event;
  assert.ok(updatedEvent?.id, "UpdateEvent did not return the persisted event");
  assert.equal(updatedEvent.id, source.id, "UpdateEvent changed event identity");
  assert.equal(updatedEvent.title, source.title, "remote UpdateEvent changed the title unexpectedly");
  assert.equal(updatedEvent.notes, remoteNotes, "UpdateEvent did not persist the remote notes");
  const remoteRevision = Number(updatedEvent.revision);
  assert.equal(remoteRevision, baseRevision + 1, "UpdateEvent did not advance the revision once");
  const remoteUpdateMs = elapsed(updateStartedAt, updateAcknowledgedAt);

  const live = await liveSeen;
  assert.equal(live.status, 200, "live change notification was rejected");
  const liveNotificationMs = elapsed(updateStartedAt, live.at);

  log("draft-retained");
  // Give a non-deferred refresh time to apply; either way the open draft, not
  // the remote revision, must still own the editor fields.
  await first.waitForTimeout(SETTLE_MS);
  await editor.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await titleField.inputValue(), draftTitle, "incoming refresh replaced the event draft title");
  assert.equal(await notesField.inputValue(), draftNotes, "incoming refresh replaced the event draft notes");
  assert.equal(await titleField.isEditable(), true, "event draft title became read-only after the incoming refresh");
  assert.equal(await notesField.isEditable(), true, "event draft notes became read-only after the incoming refresh");

  log("stale-ui");
  const review = editor.getByRole("button", { name: "Review event", exact: true });
  await review.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await review.isEnabled(), true, "stale draft cannot be reviewed");
  await review.click({ timeout: TIMEOUT });
  await editor.getByText("Review before saving", { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  await editor.getByText(draftTitle, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  await editor.getByText(draftNotes, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });

  const saveChanges = editor.getByRole("button", { name: "Save changes", exact: true });
  await saveChanges.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await saveChanges.isEnabled(), true, "stale draft cannot be saved");
  const staleUiStartedAt = now();
  const staleUiResponsePromise = first.waitForResponse((r) => isCalendarUpdateResponse(r, first), { timeout: TIMEOUT });
  await saveChanges.click({ timeout: TIMEOUT });
  const staleUiResponse = await staleUiResponsePromise;
  assert.equal(staleUiResponse.status(), 409, "stale event edit was not rejected as a revision conflict");
  const conflictWarning = editor.getByRole("alert").filter({ hasText: /changed|latest state|overwrite/i });
  await conflictWarning.waitFor({ state: "visible", timeout: TIMEOUT });
  const staleUiConflictMs = elapsed(staleUiStartedAt, now());
  await editor.getByText(draftTitle, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  await editor.getByText(draftNotes, { exact: true }).waitFor({ state: "visible", timeout: TIMEOUT });
  const reload = editor.getByRole("button", { name: "Reload latest", exact: true });
  await reload.waitFor({ state: "visible", timeout: TIMEOUT });
  assert.equal(await reload.isEnabled(), true, "stale conflict did not keep the reload-latest escape");

  log("stale-api");
  const staleApiStartedAt = now();
  const stale = await rpcResult(second, CALENDAR + "UpdateEvent", {
    event: wireEvent(source, { title: draftTitle, notes: draftNotes }),
    expectedRevision: baseRevision,
  });
  assert.equal(stale.status, 409, "stale UpdateEvent precondition was not rejected");
  assert.equal(stale.data?.code, "aborted", "stale UpdateEvent did not report an aborted precondition");
  const staleApiRejectMs = elapsed(staleApiStartedAt, now());

  log("durable");
  const durableStartedAt = now();
  const readDurable = async (page) => {
    const response = await rpc(page, CALENDAR + "GetEvent", { eventId: source.id });
    const durable = response?.event;
    assert.ok(durable?.id, "GetEvent did not return durable event state");
    return durable;
  };
  const [firstDurable, secondDurable] = await Promise.all([readDurable(first), readDurable(second)]);
  for (const [name, durable] of [["first", firstDurable], ["second", secondDurable]]) {
    assert.equal(durable.id, source.id, `${name} GetEvent returned a different event`);
    assert.equal(durable.title, source.title, `${name} durable title was overwritten`);
    assert.equal(durable.notes, remoteNotes, `${name} durable notes lost the remote update`);
    assert.equal(Number(durable.revision), remoteRevision, `${name} durable revision changed after stale attempts`);
    assert.notEqual(durable.title, draftTitle, `${name} durable title contains the stale draft`);
    assert.notEqual(durable.notes, draftNotes, `${name} durable notes contain the stale draft`);
    assert.equal(Boolean(durable.canceled), false, `${name} durable event is canceled`);
    assert.equal(durable.availability, source.availability, `${name} durable availability changed`);
    assert.equal(durable.timezone, source.timezone, `${name} durable timezone changed`);
    if (sourceAllDay === true) {
      assert.equal(durable.allDay, true, `${name} durable event lost its date-only form`);
      assert.equal(durable.startDate, sourceStartDate, `${name} durable start date changed`);
      assert.equal(durable.endDateExclusive, sourceEndDate, `${name} durable exclusive end date changed`);
    }
  }
  const durableSignature = (durable) => JSON.stringify({
    id: durable.id,
    title: durable.title,
    notes: durable.notes,
    revision: String(durable.revision),
    allDay: durable.allDay,
    startDate: durable.startDate,
    endDateExclusive: durable.endDateExclusive,
    availability: durable.availability,
    timezone: durable.timezone,
  });
  assert.equal(durableSignature(firstDurable), durableSignature(secondDurable), "independent contexts read different durable event state");
  const durableVerifyMs = elapsed(durableStartedAt, now());

  log("close");
  const close = editor.getByRole("button", { name: "Close", exact: true });
  await close.waitFor({ state: "visible", timeout: TIMEOUT });
  await close.click({ timeout: TIMEOUT });
  await editor.waitFor({ state: "hidden", timeout: TIMEOUT });

  log("done");
  return {
    ok: true,
    surface: "calendar-conflict",
    calendarConflict: {
      editorOpened: true,
      unsavedDraft: true,
      remoteWriteCommitted: true,
      incomingLiveNotificationObserved: true,
      draftRetainedAfterIncomingRefresh: true,
      staleUiEditAttempted: true,
      staleUiEditRejected: true,
      warningShown: true,
      staleApiPreconditionRejected: true,
      noOverwrite: true,
      durableMatchesBothViews: true,
    },
    elapsedMs: {
      total: elapsed(startedAt, now()),
      openEditor: editorOpenedMs,
      remoteUpdateAck: remoteUpdateMs,
      liveNotification: liveNotificationMs,
      staleUiConflict: staleUiConflictMs,
      staleApiReject: staleApiRejectMs,
      durableVerify: durableVerifyMs,
    },
  };
}
