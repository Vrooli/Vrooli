/**
 * The step model is the part of this surface that must not drift: the order of
 * the steps, which device each happens on, and how a live status maps onto
 * done / to do / blocked. These tests pin the model itself, so the rendered
 * flow can be rewritten without silently reordering someone's setup.
 */
import { describe, expect, it } from "vitest";

import { makeChannelSetupStatus, makeChannelSetupStep } from "./mocks/setupStatus";
import {
  CHANNEL_PATHS,
  CHANNEL_PATHS_BY_ID,
  CHANNEL_PATH_IDS,
  groupStepsByDevice,
  resolveProgress,
  resolveStepState,
  statusPlatformFor,
} from "./steps";

describe("channel path catalog", () => {
  it("lists the recommended path first and only one recommendation", () => {
    expect(CHANNEL_PATHS[0]?.id).toBe("ios");
    expect(CHANNEL_PATHS[0]?.recommended).toBe(true);
    expect(CHANNEL_PATHS.filter((path) => path.recommended)).toHaveLength(1);
  });

  it("addresses every path id exactly once", () => {
    for (const id of CHANNEL_PATH_IDS) {
      expect(CHANNEL_PATHS_BY_ID[id].id).toBe(id);
    }
    expect(Object.keys(CHANNEL_PATHS_BY_ID).sort()).toEqual([...CHANNEL_PATH_IDS].sort());
  });

  it("queries both iPhone paths as the ios platform", () => {
    expect(statusPlatformFor(CHANNEL_PATHS_BY_ID.ios)).toBe("ios");
    expect(statusPlatformFor(CHANNEL_PATHS_BY_ID.ios_only)).toBe("ios");
    expect(statusPlatformFor(CHANNEL_PATHS_BY_ID.android)).toBe("android");
  });

  it("orders the recommended iPhone path Mac-first, then the phone, then the test", () => {
    expect(CHANNEL_PATHS_BY_ID.ios.steps.map((step) => step.id)).toEqual([
      "mac_signed_in",
      "full_disk_access",
      "forwarding",
      "forwarding_code",
      "code_received",
    ]);
  });

  it("keeps the iPhone-only and Android paths to the fewest steps that work", () => {
    expect(CHANNEL_PATHS_BY_ID.ios_only.steps.map((step) => step.id)).toEqual([
      "shortcuts_automation",
      "shortcuts_webhook",
      "code_received",
    ]);
    expect(CHANNEL_PATHS_BY_ID.android.steps.map((step) => step.id)).toEqual([
      "kde_connect_pair",
      "sms_access",
      "code_received",
    ]);
  });

  it("ends every path with the end-to-end proof", () => {
    for (const path of CHANNEL_PATHS) {
      expect(path.steps.at(-1)?.id).toBe("code_received");
    }
  });

  it("gives every step a title and a reason", () => {
    for (const path of CHANNEL_PATHS) {
      for (const step of path.steps) {
        expect(step.titleKey.length).toBeGreaterThan(0);
        expect(step.whyKey.length).toBeGreaterThan(0);
      }
    }
  });
});

describe("step state", () => {
  it("prefers what the service reports for a step", () => {
    const status = makeChannelSetupStatus({
      steps: [makeChannelSetupStep({ id: "forwarding", status: "blocked", detail: "iPhone is offline" })],
    });
    expect(resolveStepState(CHANNEL_PATHS_BY_ID.ios.steps[2]!, status)).toEqual({
      state: "blocked",
      detail: "iPhone is offline",
    });
  });

  it("falls back to the step's own signal when the service is silent", () => {
    const status = makeChannelSetupStatus({ messages_signed_in: true, fda_granted: true });
    const steps = CHANNEL_PATHS_BY_ID.ios.steps;
    expect(resolveStepState(steps[0]!, status).state).toBe("done");
    expect(resolveStepState(steps[1]!, status).state).toBe("done");
    expect(resolveStepState(steps[2]!, status).state).toBe("todo");
  });

  it("treats a step with no signal as to-do until the service says otherwise", () => {
    const steps = CHANNEL_PATHS_BY_ID.ios_only.steps;
    expect(resolveStepState(steps[0]!, makeChannelSetupStatus()).state).toBe("todo");
  });

  it("treats a received message as the end-to-end proof", () => {
    const step = CHANNEL_PATHS_BY_ID.android.steps.at(-1)!;
    expect(resolveStepState(step, makeChannelSetupStatus()).state).toBe("todo");
    expect(
      resolveStepState(step, makeChannelSetupStatus({ last_message_at: "2026-12-31T10:00:00Z" })).state,
    ).toBe("done");
  });

  it("reports nothing as done while the service is unreachable", () => {
    const progress = resolveProgress(CHANNEL_PATHS_BY_ID.ios.steps, undefined);
    expect(progress.done).toBe(0);
    expect(progress.total).toBe(5);
    expect(progress.currentIndex).toBe(0);
    expect(progress.blockedIndex).toBe(-1);
  });
});

describe("progress", () => {
  it("points at the first step that is not done", () => {
    const status = makeChannelSetupStatus({ messages_signed_in: true });
    expect(resolveProgress(CHANNEL_PATHS_BY_ID.ios.steps, status).currentIndex).toBe(1);
  });

  it("reports no current step once the path is complete", () => {
    const status = makeChannelSetupStatus({
      messages_signed_in: true,
      fda_granted: true,
      forwarding_enabled: true,
      last_message_at: "2026-12-31T10:00:00Z",
      ready: true,
    });
    const progress = resolveProgress(CHANNEL_PATHS_BY_ID.ios.steps, status);
    expect(progress.done).toBe(progress.total);
    expect(progress.currentIndex).toBe(-1);
  });

  it("surfaces a blocked step rather than skipping past it", () => {
    const status = makeChannelSetupStatus({
      messages_signed_in: true,
      steps: [makeChannelSetupStep({ id: "full_disk_access", status: "blocked" })],
    });
    const progress = resolveProgress(CHANNEL_PATHS_BY_ID.ios.steps, status);
    expect(progress.blockedIndex).toBe(1);
    expect(progress.currentIndex).toBe(1);
  });
});

describe("device grouping", () => {
  it("groups consecutive steps by device and numbers them across groups", () => {
    const groups = groupStepsByDevice(CHANNEL_PATHS_BY_ID.ios.steps);
    expect(groups.map((group) => group.device)).toEqual(["mac", "iphone"]);
    expect(groups[0]?.firstNumber).toBe(1);
    expect(groups[1]?.firstNumber).toBe(3);
    expect(groups[1]?.steps).toHaveLength(3);
  });

  it("keeps a single-device path in one group", () => {
    const groups = groupStepsByDevice(CHANNEL_PATHS_BY_ID.android.steps);
    expect(groups).toHaveLength(1);
    expect(groups[0]?.firstNumber).toBe(1);
  });
});
