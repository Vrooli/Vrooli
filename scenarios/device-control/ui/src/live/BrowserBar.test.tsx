import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { Surface } from "../api/surfaces";
import { setLocale } from "../i18n";
import { renderWithProviders } from "../test-utils";
import { BrowserBar } from "./BrowserBar";

const target: Surface = {
  id: "retained",
  name: "Research",
  kind: "browser",
  availability: "ready",
  driver: "idle",
  capabilities: ["navigate", "viewport"],
  restore_failed: true,
};

function setup(mine: boolean, surface = target) {
  const user = userEvent.setup();
  const navigate = vi.fn();
  const control = { enabled: mine, mine, navigate, resize: vi.fn() };
  renderWithProviders(<BrowserBar surface={surface} control={control} />);
  return { user, navigate, field: screen.getByRole("textbox", { name: "Web address" }) };
}

describe("retained browser navigation", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(cleanup);

  it.each(["agent", "human"] as const)("shows just the origin while another %s controller navigates", (driver) => {
    const { field } = setup(false, {
      ...target, driver, restore_failed: false, url: "https://example.invalid",
    });
    expect(field).toHaveAttribute("readonly");
    expect(field).toHaveValue("https://example.invalid");
    expect(screen.queryByRole("button", { name: "Back" })).toBeNull();
    expect(screen.getByRole("button", { name: "Extensions" })).toBeInTheDocument();
  });
  it("explains the failed page in a read-only session", () => {
    const { field } = setup(false);
    expect(field).toHaveAttribute("readonly");
    expect(field).toHaveAccessibleDescription(/Take control to enter another address/);
    expect(screen.queryByRole("button", { name: "Enter another address" })).toBeNull();
  });
  it("focuses the field without navigating, rejects credentials and accepts a fresh page", async () => {
    const { user, field, navigate } = setup(true);
    const next = screen.getByRole("button", { name: "Enter another address" });
    next.focus();
    await user.keyboard("{Enter}");
    expect(field).toHaveFocus();
    await user.keyboard("https://guest:secret@example.invalid/{Enter}");
    expect(field).toHaveAccessibleDescription(/without credentials/);
    expect(navigate).not.toHaveBeenCalled();
    await user.clear(field);
    await user.keyboard("example.invalid/new");
    await user.click(screen.getByRole("button", { name: "Go" }));
    expect(navigate).toHaveBeenCalledTimes(1);
    expect(navigate).toHaveBeenCalledWith({ url: "https://example.invalid/new" });
  });
  it("never substitutes an unedited origin for the current page", async () => {
    const { user, field, navigate } = setup(true, {
      ...target,
      restore_failed: false,
      url: "https://example.invalid",
    });
    await user.click(field);
    await user.keyboard("{Enter}");
    expect(navigate).not.toHaveBeenCalled();
  });
  it("discards sensitive input after tabbing past Go", async () => {
    const { user, field, navigate } = setup(true);
    await user.type(field, "example.invalid/private");
    await user.tab();
    expect(screen.getByRole("button", { name: "Go" })).toHaveFocus();
    await user.tab();
    expect(field).toHaveValue("");
    expect(navigate).not.toHaveBeenCalled();
  });
});
