import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { setLocale } from "../i18n";
import { FocusStartGuidance } from "./FocusStartGuidance";

beforeEach(async () => { await setLocale("en"); });
afterEach(cleanup);

describe("FocusStartGuidance", () => {
  it.each([
    ["countdown", "Countdown", "Choose a target and stop when the window ends."],
    ["pomodoro", "Pomodoro", "Alternate work and breaks. Resume work when you are ready."],
    ["open", "Open timer", "Stop when the work stops."],
    ["untimed", "Untimed", "Set aside a focus session and report time only if you choose."],
  ] as const)("explains the selected %s mode", (mode, label, detail) => {
    renderWithProviders(<FocusStartGuidance mobile={false} mode={mode} />);
    expect(screen.getByText(label)).toBeInTheDocument();
    expect(screen.getByText(detail)).toBeInTheDocument();
  });

  it("keeps mobile guidance synchronized with the selected timer mode", () => {
    const { rerender } = renderWithProviders(<FocusStartGuidance mobile mode="countdown" />);
    expect(screen.getByText("Choose a target and stop when the window ends.")).toBeInTheDocument();
    rerender(<FocusStartGuidance mobile mode="open" />);
    expect(screen.getByText("Stop when the work stops.")).toBeInTheDocument();
    expect(screen.queryByText("Choose a target and stop when the window ends.")).not.toBeInTheDocument();
  });
});
