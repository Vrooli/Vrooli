import { screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { ScheduleMealLink } from "./ScheduleMealLink";
import { mealBlockURL, mealCalendarTargetFromConfig, prepHandoffURL } from "./mealCalendar";
import { renderWithProviders, requireValue } from "../../test-utils";
import { strings } from "../../consts/strings";

const meal = {
  workspaceId: "test-workspace", date: "2026-11-05", slot: "dinner & prep",
  kind: "cook" as const, title: "Squash & lentils", revision: 4n, recipeId: "pinned-tofu", recipeRevision: 2, methodId: "skillet", timezone: "Asia/Kathmandu", minutes: 19.2,
};

describe("ScheduleMealLink", () => {
  it("accepts only a string calendar destination from runtime configuration", () => {
    expect(mealCalendarTargetFromConfig({ url: "https://planner.example.test" })).toBe("https://planner.example.test");
    expect(mealCalendarTargetFromConfig({ url: 12 })).toBe("");
    expect(mealCalendarTargetFromConfig({})).toBe("");
    expect(mealCalendarTargetFromConfig(null)).toBe("");
    expect(mealCalendarTargetFromConfig(["https://planner.example.test"])).toBe("");
  });

  it("opens an explicit handoff and keeps meal details in the browser fragment", () => {
    renderWithProviders(<ScheduleMealLink calendarURL="https://planner.example.test/nested/" {...meal} />);
    const link = screen.getByRole("link", { name: strings.mealCalendar.scheduleCooking });
    expect(link).toHaveAttribute("rel", "noreferrer");
    const url = new URL(requireValue(link.getAttribute("href"), "schedule link href"));
    expect(url.pathname).toBe("/nested/plan/meal-block");
    expect(url.search).toBe("");
    const proposal = new URLSearchParams(url.hash.slice(1));
    expect(proposal.get("title")).toBe("Cook Squash & lentils");
    expect(proposal.get("revision")).toBe("4");
    expect(proposal.get("slot")).toBe("dinner & prep");
    expect(proposal.get("recipe")).toBe("pinned-tofu");
    expect(proposal.get("recipeRevision")).toBe("2");
    expect(proposal.get("method")).toBe("skillet");
    expect(proposal.get("timezone")).toBe("Asia/Kathmandu");
    expect(proposal.get("minutes")).toBe("20");
  });

  it("omits a duration without timing evidence and rejects unsafe base URLs", () => {
    const pending = mealBlockURL("http://localhost:1234", { ...meal, minutes: undefined });
    expect(new URLSearchParams(new URL(requireValue(pending, "safe pending meal URL")).hash.slice(1)).has("minutes")).toBe(false);
    expect(mealBlockURL("javascript:alert(1)", meal)).toBeUndefined();
    expect(mealBlockURL("https://user:pass@planner.example.test", meal)).toBeUndefined();
  });

  it("offers the prep handoff when a calendar destination is available", () => {
    renderWithProviders(<ScheduleMealLink calendarURL="https://planner.example.test" {...meal} kind="prep" />);
    const link = screen.getByRole("link", { name: strings.mealCalendar.schedulePrep });
    expect(new URL(requireValue(link.getAttribute("href"), "prep schedule link href")).hash).toContain("kind=prep");
  });

  it("replays the same active prep delivery from a browser in another timezone", () => {
    const slot = { date: meal.date, slotName: "dinner", objectId: "saved-prep", activeMinutes: 10 };
    const snapshot = {
      revision: "plan-1", sequence: 1, validatedAt: "2026-11-04T00:00:00Z",
      validUntil: "2026-11-14T00:00:00Z", meals: [slot],
    };
    const settings = new Intl.DateTimeFormat().resolvedOptions();
    const timezone = vi.spyOn(Intl.DateTimeFormat.prototype, "resolvedOptions");
    try {
      timezone.mockReturnValue({ ...settings, timeZone: "America/Los_Angeles" });
      const first = requireValue(prepHandoffURL("https://planner.example.test", snapshot, slot), "active prep link");
      timezone.mockReturnValue({ ...settings, timeZone: "Asia/Tokyo" });
      expect(prepHandoffURL("https://planner.example.test", snapshot, slot)).toBe(first);
      const delivery = new URLSearchParams(new URL(first).hash.slice(1)).get("source-intent");
      expect(JSON.parse(requireValue(delivery, "active prep delivery")).intent.timing).toEqual({ preferredLocalDate: meal.date });
    } finally {
      timezone.mockRestore();
    }
  });
});
