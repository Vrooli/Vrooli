import { describe, expect, it } from "vitest";
import { PHONE_KINDS, phoneOn, setKind, setPhone } from "./reminders";

describe("reminder delivery", () => {
  it("turns every everyday notice on or off together and keeps opt-in kinds as chosen", () => {
    expect(setPhone(["activity_finished"], true)).toEqual([...PHONE_KINDS, "activity_finished"]);
    expect(setPhone([...PHONE_KINDS, "weekly_review"], false)).toEqual(["weekly_review"]);
  });

  it("reads the phone switch from everyday notices only", () => {
    expect(phoneOn(["weekly_review", "activity_finished"])).toBe(false);
    expect(phoneOn(["review"])).toBe(true);
  });

  it("adds or removes one kind without duplicates", () => {
    expect(setKind(["review"], "activity_finished", true)).toEqual(["review", "activity_finished"]);
    expect(setKind(["review", "activity_finished"], "activity_finished", true)).toEqual(["review", "activity_finished"]);
    expect(setKind(["review", "activity_finished"], "activity_finished", false)).toEqual(["review"]);
  });
});
