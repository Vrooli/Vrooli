import { beforeEach, describe, expect, it } from "vitest";

import {
  expectConsoleOutput,
  isExpectedConsoleOutput,
  missingRequiredConsoleOutput,
  resetExpectedConsoleOutput,
} from "./test-console-policy";

describe("expected console output", () => {
  beforeEach(() => {
    expectConsoleOutput(/^\[advisory\]/);
  });

  it("lets a test declare a warning it provokes on purpose, and nothing else", () => {
    expect(isExpectedConsoleOutput(["[advisory] five actions; maximum is four"])).toBe(true);
    expect(isExpectedConsoleOutput(["Warning: Each child in a list needs a key"])).toBe(false);
  });

  it("matches the formatted text of every argument", () => {
    expect(isExpectedConsoleOutput(["[advisory]", { id: 1 }])).toBe(true);
  });

  it("always allows jsdom's stylesheet parse diagnostic, and only that", () => {
    resetExpectedConsoleOutput();
    expect(isExpectedConsoleOutput(["Error: Could not parse CSS stylesheet"])).toBe(true);
    expect(isExpectedConsoleOutput(["[advisory] now unexpected"])).toBe(false);
  });

  it("is not carried into the next test", () => {
    // The beforeEach registers it again; a fresh test starts with exactly that
    // one declaration, not an accumulation from the previous tests.
    expect(isExpectedConsoleOutput(["[advisory] declared once"])).toBe(true);
  });

  it("reports a required declaration that never matched, and only that one", () => {
    expectConsoleOutput(/must-appear/, { required: true });
    expectConsoleOutput(/optional/);
    expect(missingRequiredConsoleOutput()).toEqual(["/must-appear/"]);
    isExpectedConsoleOutput(["must-appear after all"]);
    expect(missingRequiredConsoleOutput()).toEqual([]);
  });
});
