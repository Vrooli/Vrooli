import { it, expect } from "vitest";
import { questionDeadline } from "./questionDeadline";
it("retains the store calendar day and marks expired questions", () => {
  const due = "2027-01-12";
  expect(questionDeadline(due, new Date("2027-01-11T23:59:59Z"))).toBe(
    "Answer by January 12, 2027",
  );
  expect(questionDeadline(due, new Date("2027-01-12T00:00:00Z"))).toBe(
    "Due today",
  );
  expect(questionDeadline(due, new Date("2027-01-13T00:00:00Z"))).toBe(
    "Overdue since January 12, 2027",
  );
});
