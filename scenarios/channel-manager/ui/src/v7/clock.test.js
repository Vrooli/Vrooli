import { expect, it } from "vitest";
import { instant, rezone } from "./clock";
it("preserves the handoff instant across zones without moving drafts or imported dates", () => {
  const posts = [
    { d: "2027-01-01", t: "01:00", st: "Scheduled" },
    { d: "2027-01-01", t: "09:00", st: "Draft" },
    { d: "2027-01-01", t: "", st: "Published" },
  ];
  const moved = rezone(posts, "UTC", "America/New_York");
  expect(moved).toEqual([
    { d: "2026-12-31", t: "20:00", st: "Scheduled" },
    ...posts.slice(1),
  ]);
  expect(instant(moved[0], "America/New_York")).toEqual(
    instant(posts[0], "UTC"),
  );
});
it("rejects a wall clock time skipped by daylight saving", () => {
  expect(
    instant({ d: "2027-03-14", t: "02:15" }, "America/New_York"),
  ).toBeNaN();
});
