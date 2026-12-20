import { describe, expect, it } from "vitest";
import {
  closeDayMinute, groupCategories, hasLead, leadOptions, modeOf, setAppOn, setChoice, unseenReminders, withMode,
  type ReminderCategory, type ReminderSettings,
} from "./reminders";

const category = (key: string, group: ReminderCategory["group"], timing: ReminderCategory["timing"], leadChoices: number[] = []): ReminderCategory =>
  ({ key, group, timing, name: key, summary: "", workingHours: false, leadChoices });
const choice = { on: true, phone: false, leadMinutes: 10, minute: 1020, weekday: 0 };
const settings: ReminderSettings = { enabled: true, quietStartMinute: 1320, quietEndMinute: 420, choices: { "daily-review": choice }, mutedApps: [] };

describe("reminder categories", () => {
  it("groups in the fixed group order, keeps table order inside a group and drops empty groups", () => {
    const grouped = groupCategories([category("weekly", "reviews", "weekly"), category("events", "calendar", "lead"), category("daily", "reviews", "daily")]);
    expect(grouped.map((g) => [g.group, g.categories.map((c) => c.key)])).toEqual([["calendar", ["events"]], ["reviews", ["weekly", "daily"]]]);
  });

  it("offers a lead disclosure only for lead-timed categories, keeping an off-list saved lead", () => {
    expect(hasLead(category("a", "work", "lead", [0, 5, 10]))).toBe(true);
    expect(hasLead(category("b", "goals", "day"))).toBe(false);
    expect(leadOptions(category("a", "work", "lead", [0, 5, 10]), 20)).toEqual([0, 5, 10, 20]);
    expect(leadOptions(category("a", "work", "lead", [0, 5, 10]), 5)).toEqual([0, 5, 10]);
  });
});

describe("reminder choices", () => {
  it("maps Off / In Planner / Phone onto on and phone", () => {
    expect(modeOf(withMode(choice, "phone"))).toBe("phone");
    expect(withMode(choice, "off")).toMatchObject({ on: false, phone: false, leadMinutes: 10 });
    expect(withMode({ ...choice, phone: true }, "app")).toMatchObject({ on: true, phone: false });
  });

  it("edits one category without touching the rest", () => {
    const next = setChoice(settings, "weekly-review", { ...choice, weekday: 2 });
    expect(next.choices["daily-review"]).toBe(choice);
    expect(next.choices["weekly-review"]?.weekday).toBe(2);
  });

  it("mutes and unmutes an app once", () => {
    const muted = setAppOn(setAppOn(settings, "nutrition-planner", false), "nutrition-planner", false);
    expect(muted.mutedApps).toEqual(["nutrition-planner"]);
    expect(setAppOn(muted, "nutrition-planner", true).mutedApps).toEqual([]);
  });

  it("gives Today the close-the-day time only while it would fire", () => {
    expect(closeDayMinute(settings)).toBe(1020);
    expect(closeDayMinute({ ...settings, enabled: false })).toBeUndefined();
    expect(closeDayMinute(setChoice(settings, "daily-review", { ...choice, on: false }))).toBeUndefined();
  });
});

describe("due reminders in the open app", () => {
  const due = (id: string, expiresAt: number) => ({ id, category: "calendar-events", title: id, body: "", openPath: "/calendar", expiresAt });

  it("shows each reminder once and forgets ids once they expire", () => {
    const first = unseenReminders([due("a", 200), due("b", 300)], {}, 100);
    expect(first.fresh.map((r) => r.id)).toEqual(["a", "b"]);
    const again = unseenReminders([due("a", 200), due("b", 300), due("c", 400)], first.seen, 150);
    expect(again.fresh.map((r) => r.id)).toEqual(["c"]);
    expect(unseenReminders([], again.seen, 250).seen).toEqual({ b: 300, c: 400 });
  });

  it("skips a reminder that has already expired", () => {
    expect(unseenReminders([due("a", 100)], {}, 100).fresh).toEqual([]);
  });
});
