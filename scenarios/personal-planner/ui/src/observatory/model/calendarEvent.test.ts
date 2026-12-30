import { describe, expect, it } from "vitest";
import type { CalendarEvent } from "../../api/calendar";
import { draftOfManualEvent, emptyManualEventDraft, manualEventInput, manualEventProblem, sameCalendarEventInput } from "./calendarEvent";

const accepted: CalendarEvent = {
  id: "e1", title: "Dentist", subject: "", notes: "Bring forms", event_kind: "personal",
  availability: "busy", timezone: "UTC", all_day: false, start_date: "", end_date_exclusive: "",
  start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
  provider: "native", provider_calendar_id: "", provider_event_id: "", occurrence_id: "",
  revision: 2, created_at: "2026-12-01T00:00:00Z", updated_at: "2026-12-01T00:00:00Z",
};

describe("manual calendar event draft", () => {
  it("reviews only complete fields and builds an exact timed payload", () => {
    const draft = { ...emptyManualEventDraft("2026-12-20", "UTC", "10:00"), title: "  Dentist  ", notes: "Bring forms" };
    expect(manualEventProblem(draft)).toBeNull();
    expect(manualEventInput(draft)).toMatchObject({
      title: "Dentist", notes: "Bring forms", event_kind: "personal", availability: "busy", all_day: false,
      start_at: "2026-12-20T10:00:00.000Z", end_at: "2026-12-20T11:00:00.000Z",
    });
    expect(manualEventProblem({ ...draft, title: " " })).toBe("title");
    expect(manualEventProblem({ ...draft, start: "02:30", timezone: "America/New_York", date: "2026-03-08" })).toBe("time");
    expect(manualEventProblem({ ...draft, minutes: 0 })).toBe("length");
  });

  it("uses an exclusive end date for all-day events and rejects an end on or before the start", () => {
    const draft = { ...emptyManualEventDraft("2026-12-20", "UTC"), title: "Trip", allDay: true, endDate: "2026-12-22" };
    expect(manualEventInput(draft)).toMatchObject({
      all_day: true, start_date: "2026-12-20", end_date_exclusive: "2026-12-22", start_at: "", end_at: "",
    });
    expect(manualEventProblem({ ...draft, endDate: "2026-12-20" })).toBe("end");
  });

  it("round-trips an accepted event and notices when a reviewed payload differs", () => {
    const draft = draftOfManualEvent(accepted);
    expect(draft).toMatchObject({ title: "Dentist", date: "2026-12-20", start: "10:00", minutes: 60, fold: null });
    const input = manualEventInput(draft, accepted);
    expect(input && sameCalendarEventInput(accepted, input)).toBe(true);
    const changed = input && { ...input, start_at: "2026-12-20T10:30:00.000Z", end_at: "2026-12-20T11:30:00.000Z" };
    expect(changed && sameCalendarEventInput(accepted, changed)).toBe(false);
  });

  it("keeps an existing event's immutable kind on update", () => {
    const draft = { ...emptyManualEventDraft("2026-12-20", "UTC", "10:00"), title: "Edited" };
    expect(manualEventInput(draft, { subject: "Owner", event_kind: "personal" })).toMatchObject({
      title: "Edited", subject: "Owner", event_kind: "personal",
    });
  });
});
