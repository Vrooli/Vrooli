import { describe, expect, it } from "vitest";

import { decidePassiveArm, type PassiveArmInput } from "./passiveArmDecision";

const base: PassiveArmInput = {
  voiceEnabled: true,
  wakeWordEnabled: true,
  wakeWordConfigured: true,
  voiceState: "idle",
  listenerActive: false,
  startBlocked: false,
  documentVisible: true,
};

describe("package-owned passive wake-word lifecycle", () => {
  it("enters only when enabled, configured, visible, and idle", () => {
    expect(decidePassiveArm(base)).toBe("enter");
    expect(decidePassiveArm({ ...base, wakeWordConfigured: false })).toBe("none");
    expect(decidePassiveArm({ ...base, documentVisible: false })).toBe("none");
    for (const voiceState of ["preparing", "recording", "listening", "transcribing"] as const) {
      expect(decidePassiveArm({ ...base, voiceState })).toBe("none");
    }
  });

  it("holds active listeners and exits when ownership is disabled", () => {
    expect(decidePassiveArm({ ...base, listenerActive: true })).toBe("none");
    expect(decidePassiveArm({ ...base, listenerActive: true, wakeWordEnabled: false })).toBe("exit");
    expect(decidePassiveArm({ ...base, listenerActive: true, voiceEnabled: false })).toBe("exit");
    expect(decidePassiveArm({ ...base, startBlocked: true })).toBe("none");
  });

  it("clears stale passive state and makes an idle disabled flow a no-op", () => {
    for (const disabled of [{ voiceEnabled: false }, { wakeWordEnabled: false }]) {
      expect(decidePassiveArm({ ...base, ...disabled, voiceState: "passive" })).toBe("exit");
      expect(decidePassiveArm({ ...base, ...disabled })).toBe("none");
    }
  });
});
