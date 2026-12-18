import { describe, expect, it, beforeEach } from "vitest";
import { create } from "@bufbuild/protobuf";
import { CookingSessionSchema, TimerSchema } from "@vrooli/proto-types/nutrition-planner/v1/cooking/cooking_pb";
import { claimCookExpiry, cookExpiryIdentity } from "./cookTimerIntents";

describe("cooking timer expiry claims", () => {
  beforeEach(() => localStorage.clear());

  it("[REQ:COOK-004] allows only one tab to announce the same persisted expiry", async () => {
    const session = create(CookingSessionSchema, {
      workspaceId: "workspace-1", id: "cook-1", startedAt: "2026-12-08T12:00:00Z",
    });
    const timer = create(TimerSchema, {
      id: "timer-1", stepId: "simmer", startedAt: "2026-12-08T12:00:00Z",
      durationSeconds: 60n, expiredAt: "2026-12-08T12:01:00Z",
    });
    const identity = cookExpiryIdentity(session, timer);

    const claims = await Promise.all([
      claimCookExpiry(identity),
      claimCookExpiry(identity),
      claimCookExpiry(identity),
    ]);

    expect(claims.filter(Boolean)).toHaveLength(1);
    expect(localStorage.getItem(`nooch.cook-timer-expiry.v1:${identity}`)).toBe("announced");
  });

  it("treats a reset timer generation as a separate expiry", async () => {
    const session = create(CookingSessionSchema, {
      workspaceId: "workspace-1", id: "cook-1", startedAt: "2026-12-08T12:00:00Z",
    });
    const expired = create(TimerSchema, {
      id: "timer-1", stepId: "simmer", startedAt: "2026-12-08T12:00:00Z",
      durationSeconds: 60n, expiredAt: "2026-12-08T12:01:00Z",
    });
    const resetAndExpired = { ...expired, startedAt: "2026-12-08T13:00:00Z", expiredAt: "2026-12-08T13:01:00Z" };

    expect(await claimCookExpiry(cookExpiryIdentity(session, expired))).toBe(true);
    expect(await claimCookExpiry(cookExpiryIdentity(session, resetAndExpired))).toBe(true);
  });
});
