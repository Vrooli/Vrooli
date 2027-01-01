import { expect, it } from "vitest";
import { instant, rezone, slotChoices } from "./clock";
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

it("offers each real fold occurrence and no imaginary gap", () => {
  expect(slotChoices({ d: "2027-11-07", t: "01:15" }, "America/New_York").map(x => x.offset)).toEqual(["-04:00", "-05:00"]);
  expect(slotChoices({ d: "2027-03-14", t: "02:15" }, "America/New_York")).toEqual([]);
  expect(slotChoices({ d: "2027-04-04", t: "01:45" }, "Australia/Lord_Howe").map(x => x.offset)).toEqual(["+11:00", "+10:30"]);
});
