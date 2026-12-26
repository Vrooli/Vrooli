import { Code, ConnectError } from "@connectrpc/connect";
import { describe, expect, it } from "vitest";
import { strings } from "../../consts/strings";
import { isOwnerSentence, reasonOf } from "./rpcErrors";

const copy = strings.observatory.errors;
const rpc = (code: Code, message: string) => new ConnectError(message, code);

describe("reasonOf", () => {
  it("shows the server's sentence for codes Planner words for the owner", () => {
    expect(reasonOf(rpc(Code.Aborted, "planning profile changed; reload before updating"))).toBe("planning profile changed; reload before updating");
    expect(reasonOf(rpc(Code.FailedPrecondition, "this interval overlaps recorded activity; choose session replacement, duplicate, or nonexclusive")))
      .toBe("this interval overlaps recorded activity; choose session replacement, duplicate, or nonexclusive");
    expect(reasonOf(rpc(Code.InvalidArgument, "Choose a weekday from Monday to Sunday."))).toBe("Choose a weekday from Monday to Sunday.");
  });

  it("falls back to the code's own wording when the server text is not a plain sentence", () => {
    expect(reasonOf(rpc(Code.Aborted, 'goal "g-17" changed; reload before updating'))).toBe(copy.conflict);
    expect(reasonOf(rpc(Code.InvalidArgument, "bufferMinutes: must be between 0 and 240"))).toBe(copy.invalid);
    expect(reasonOf(rpc(Code.AlreadyExists, 'idempotency key "k-1" was already used for a different event'))).toBe(copy.duplicate);
    expect(reasonOf(rpc(Code.FailedPrecondition, "x".repeat(201)))).toBe(copy.precondition);
    expect(reasonOf(rpc(Code.InvalidArgument, "line one\nline two"))).toBe(copy.invalid);
  });

  it("never shows server text for internal, unavailable, unknown or network failures", () => {
    expect(reasonOf(rpc(Code.Internal, "calendar: sqlite: database is locked"))).toBe(copy.generic);
    expect(reasonOf(rpc(Code.Unknown, "Planner exploded"))).toBe(copy.generic);
    expect(reasonOf(rpc(Code.Unavailable, "dial tcp 127.0.0.1:17699: connect: connection refused"))).toBe(copy.unreachable);
    expect(reasonOf(rpc(Code.NotFound, "work item w-1 not found"))).toBe(copy.notFound);
    expect(reasonOf(new TypeError("Failed to fetch"))).toBe(copy.generic);
    expect(reasonOf(new Error("Reminder preferences could not be saved"))).toBe(copy.generic);
  });
});

describe("isOwnerSentence", () => {
  it("accepts one plain line and rejects identifiers, field prefixes and structured text", () => {
    expect(isOwnerSentence("Your week ends today.")).toBe(true);
    expect(isOwnerSentence("Shares can’t outlive 90 days.")).toBe(true);
    expect(isOwnerSentence("")).toBe(false);
    expect(isOwnerSentence('allocation "a1" is locked')).toBe(false);
    expect(isOwnerSentence("goal.title: required")).toBe(false);
    expect(isOwnerSentence('{"error":"x"}')).toBe(false);
  });
});
