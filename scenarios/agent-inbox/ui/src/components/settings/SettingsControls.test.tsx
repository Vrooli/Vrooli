import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

import { SettingsSwitchRow } from "./SettingsControls";

describe("SettingsSwitchRow", () => {
  it("keeps the controlled value and accessible name on the released switch", () => {
    const onCheckedChange = vi.fn();
    render(
      <SettingsSwitchRow
        title="Show completed runs"
        checked={false}
        onCheckedChange={onCheckedChange}
      />,
    );

    const toggle = screen.getByRole("switch", { name: "Show completed runs" });
    expect(toggle).toHaveAttribute("aria-checked", "false");
    fireEvent.click(toggle);
    expect(onCheckedChange).toHaveBeenCalledWith(true);
  });
});
