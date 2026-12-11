import { beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { IntakeSchema, ScheduleSchema } from "@vrooli/proto-types/nutrition-planner/v1/supplement/supplement_pb";

const listSchedules = vi.hoisted(() => vi.fn());
const createSchedule = vi.hoisted(() => vi.fn());
const updateSchedule = vi.hoisted(() => vi.fn());
const listIntakes = vi.hoisted(() => vi.fn());
const recordIntake = vi.hoisted(() => vi.fn());
vi.mock("@connectrpc/connect", () => ({ createClient: () => ({ listSchedules, createSchedule, updateSchedule, listIntakes, recordIntake }) }));
vi.mock("./client", () => ({ transport: {} }));

import {
  createSupplementSchedule,
  listSupplementIntakes,
  listSupplementSchedules,
  recordSupplementIntake,
  scheduleAppliesOnLocalDate,
  updateSupplementSchedule,
  type SupplementSchedule,
} from "./supplement";

const schedule: SupplementSchedule = {
  id: "s1", revision: 1n, productRevisionId: "product:p:1", dose: "2", doseUnit: "capsule",
  localTimes: ["08:30", "20:00"], weekdays: [0], startDate: "2026-10-04", endDate: "2026-10-04", paused: false, confirmed: true, createdAt: "",
};

describe("supplement API", () => {
  beforeEach(() => vi.clearAllMocks());

  it("lists schedules with independent weekday and time arrays", async () => {
    const serverSchedule = create(ScheduleSchema, { ...schedule });
    listSchedules.mockResolvedValue({ schedules: [serverSchedule] });

    const listed = (await listSupplementSchedules("w1"))[0]!;
    expect(listSchedules).toHaveBeenCalledWith({ workspaceId: "w1" });
    expect(listed).toMatchObject(schedule);
    expect(listed.weekdays).not.toBe(serverSchedule.weekdays);
    expect(listed.localTimes).not.toBe(serverSchedule.localTimes);
  });

  it("creates a schedule with an open-ended default and local-time entries", async () => {
    const saved = create(ScheduleSchema, { ...schedule, endDate: "" });
    createSchedule.mockResolvedValue({ schedule: saved });

    await expect(createSupplementSchedule({
      workspaceId: "w1", productRevisionId: "product:p:1", dose: "2", doseUnit: "capsule",
      weekdays: [0, 2], startDate: "2026-10-04", confirmed: true, localTimes: ["08:30", "20:00"],
    })).resolves.toMatchObject({ id: "s1", localTimes: ["08:30", "20:00"] });
    expect(createSchedule).toHaveBeenCalledWith({
      workspaceId: "w1", productRevisionId: "product:p:1", dose: "2", doseUnit: "capsule",
      weekdays: [0, 2], startDate: "2026-10-04", endDate: "", confirmed: true, localTimes: ["08:30", "20:00"],
    });
  });

  it("keeps an existing schedule pin and times when an edit omits them", async () => {
    updateSchedule.mockResolvedValue({ schedule: create(ScheduleSchema, { ...schedule, revision: 2n, dose: "3" }) });

    await expect(updateSupplementSchedule({
      workspaceId: "w1", id: "s1", expectedRevision: 1n, dose: "3", doseUnit: "capsule",
      weekdays: [0], startDate: "2026-10-04", paused: false, confirmed: true,
    })).resolves.toMatchObject({ revision: 2n, dose: "3" });
    expect(updateSchedule).toHaveBeenCalledWith({
      workspaceId: "w1", id: "s1", expectedRevision: 1n, dose: "3", doseUnit: "capsule",
      weekdays: [0], startDate: "2026-10-04", endDate: "", paused: false, confirmed: true, times: undefined,
    });
  });

  it("updates the product pin and local times as explicit edit fields", async () => {
    updateSchedule.mockResolvedValue({ schedule: create(ScheduleSchema, { ...schedule, productRevisionId: "product:p:2", localTimes: ["09:00"] }) });

    await updateSupplementSchedule({
      workspaceId: "w1", id: "s1", expectedRevision: 1n, productRevisionId: "product:p:2", dose: "2", doseUnit: "capsule",
      weekdays: [0], startDate: "2026-10-04", paused: false, confirmed: true, localTimes: ["09:00"],
    });
    expect(updateSchedule).toHaveBeenCalledWith(expect.objectContaining({
      expectedRevision: 1n, productRevisionId: "product:p:2", times: { localTimes: ["09:00"] },
    }));
  });

  it("lists and records intake with the schedule revision and scheduled clock time", async () => {
    const intake = create(IntakeSchema, {
      id: "i1", date: "2026-10-04", productRevisionId: "product:p:1", quantity: "2", unit: "capsule",
      scheduleId: "s1", scheduleRevision: 3n, scheduledLocalTime: "08:30", recordedAt: "2026-10-04T12:30:00Z",
    });
    listIntakes.mockResolvedValue({ intakes: [intake] });
    recordIntake.mockResolvedValue({ intake });

    await expect(listSupplementIntakes("w1")).resolves.toEqual([intake]);
    expect(listIntakes).toHaveBeenCalledWith({ workspaceId: "w1" });
    await expect(recordSupplementIntake({
      workspaceId: "w1", id: "i1", date: "2026-10-04", productRevisionId: "product:p:1", quantity: "2", unit: "capsule",
      correctionOf: "", scheduleId: "s1", scheduleRevision: 3n, scheduledLocalTime: "08:30",
    })).resolves.toMatchObject({ scheduleId: "s1", scheduleRevision: 3n, scheduledLocalTime: "08:30" });
    expect(recordIntake).toHaveBeenCalledWith(expect.objectContaining({ scheduleId: "s1", scheduleRevision: 3n, scheduledLocalTime: "08:30" }));
  });

  it("rejects hollow schedule and intake mutation responses", async () => {
    createSchedule.mockResolvedValue({});
    updateSchedule.mockResolvedValue({});
    recordIntake.mockResolvedValue({});

    const createInput = { workspaceId: "w1", productRevisionId: "product:p:1", dose: "2", doseUnit: "capsule", weekdays: [0], startDate: "2026-10-04", confirmed: true };
    await expect(createSupplementSchedule(createInput)).rejects.toThrow("no supplement schedule");
    await expect(updateSupplementSchedule({ ...createInput, id: "s1", expectedRevision: 1n, paused: false })).rejects.toThrow("no updated supplement schedule");
    await expect(recordSupplementIntake({
      workspaceId: "w1", id: "i1", date: "2026-10-04", productRevisionId: "product:p:1", quantity: "2", unit: "capsule",
      correctionOf: "", scheduleId: "", scheduleRevision: 0n, scheduledLocalTime: "",
    })).rejects.toThrow("no supplement intake");
  });
});

describe("scheduleAppliesOnLocalDate", () => {
  it("uses the supplied calendar date and inclusive schedule bounds", () => {
    expect(scheduleAppliesOnLocalDate(schedule, "2026-10-04")).toBe(true);
    expect(scheduleAppliesOnLocalDate(schedule, "2026-10-05")).toBe(false);
    expect(scheduleAppliesOnLocalDate(schedule, "2026-10-03")).toBe(false);
  });

  it("excludes paused and unconfirmed schedules", () => {
    expect(scheduleAppliesOnLocalDate({ ...schedule, paused: true }, "2026-10-04")).toBe(false);
    expect(scheduleAppliesOnLocalDate({ ...schedule, confirmed: false }, "2026-10-04")).toBe(false);
  });
});
