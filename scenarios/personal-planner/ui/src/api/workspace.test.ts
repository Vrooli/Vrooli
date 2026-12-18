import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  GetProfileResponseSchema,
  ListAvailabilityResponseSchema,
  PlanningProfileSchema,
  ReplaceAvailabilityResponseSchema,
  UpdateProfileResponseSchema,
  WorkspaceService,
} from "@vrooli/proto-types/personal-planner/v1/workspace/workspace_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  getProfile: vi.fn<Client<typeof WorkspaceService>["getProfile"]>(),
  updateProfile: vi.fn<Client<typeof WorkspaceService>["updateProfile"]>(),
  listAvailability: vi.fn<Client<typeof WorkspaceService>["listAvailability"]>(),
  replaceAvailability: vi.fn<Client<typeof WorkspaceService>["replaceAvailability"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { fetchAvailability, fetchPlanningProfile, replaceAvailability, updatePlanningProfile } from "./workspace";

afterEach(() => vi.clearAllMocks());

describe("workspace API transport", () => {
  it("reads and revision-protects the planning profile", async () => {
    const profile = create(PlanningProfileSchema, { id: "default", revision: 2n, timezone: "UTC" });
    client.getProfile.mockResolvedValue(create(GetProfileResponseSchema, { profile }));
    client.updateProfile.mockResolvedValue(create(UpdateProfileResponseSchema, { profile }));

    expect(await fetchPlanningProfile()).toBe(profile);
    expect(await updatePlanningProfile(profile, { timezone: "America/New_York", weekStart: "monday", dailyCapacityMinutes: 420, reserveMinutes: 60, focusSessionMinutes: 45 })).toBe(profile);
    expect(client.updateProfile).toHaveBeenCalledWith({ timezone: "America/New_York", weekStart: "monday", dailyCapacityMinutes: 420, reserveMinutes: 60, focusSessionMinutes: 45, expectedRevision: 2n });
  });

  it("rejects malformed profile responses", async () => {
    client.getProfile.mockResolvedValue(create(GetProfileResponseSchema));
    await expect(fetchPlanningProfile()).rejects.toThrow("no planning profile");
    client.updateProfile.mockResolvedValue(create(UpdateProfileResponseSchema));
    await expect(updatePlanningProfile(create(PlanningProfileSchema, { revision: 1n }), { timezone: "UTC", weekStart: "monday", dailyCapacityMinutes: 480, reserveMinutes: 60, focusSessionMinutes: 45 })).rejects.toThrow("no planning profile");
  });

  it("reads and replaces availability with the workspace revision", async () => {
    const response = create(ListAvailabilityResponseSchema, { windows: [], exceptions: [], revision: 4n });
    client.listAvailability.mockResolvedValueOnce(response);
    const replaced = create(ReplaceAvailabilityResponseSchema, { revision: 4n });
    client.replaceAvailability.mockResolvedValueOnce(replaced);
    const availability = { windows: [], exceptions: [], revision: 4n };
    expect(await fetchAvailability()).toEqual(availability);
    expect(await replaceAvailability({ windows: [], exceptions: [], expectedRevision: 4n })).toEqual(availability);
    expect(client.listAvailability).toHaveBeenCalledWith({});
    expect(client.replaceAvailability).toHaveBeenCalledWith({ windows: [], exceptions: [], expectedRevision: 4n });
  });
});
