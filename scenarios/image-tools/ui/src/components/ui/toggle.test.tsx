import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import userEvent from "@testing-library/user-event";

import { Switch } from "@vrooli/react-component-library/Switch/1";

describe("Toggle", () => {
  it("exposes a switch role reflecting the checked state", () => {
    render(<Switch label="Lossless" checked onCheckedChange={vi.fn()} data-testid="t" />);
    const sw = screen.getByTestId("t");
    expect(sw).toHaveAttribute("role", "switch");
    expect(sw).toHaveAttribute("aria-checked", "true");
  });

  it("toggles the value on click", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    render(<Switch label="Lossless" checked={false} onCheckedChange={onChange} data-testid="t" />);
    await user.click(screen.getByTestId("t"));
    expect(onChange).toHaveBeenCalledWith(true);
  });
});
