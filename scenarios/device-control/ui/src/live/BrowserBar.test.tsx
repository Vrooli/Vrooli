import { cleanup, fireEvent, screen } from "@testing-library/react";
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
  const history = vi.fn(async () => ({
    currentIndex: 2,
    entries: ["First", "Second", "Here", "Next"].map((title, index) => ({
      id: String(index), title, url: "https://example.invalid",
    })),
  }));
  const control = { openPopup: vi.fn(), history, enabled: mine, mine, busy: undefined, navigate, resize: vi.fn() };
  renderWithProviders(<BrowserBar surface={surface} control={control} />);
  return { user, history, navigate, field: screen.getByRole("textbox", { name: "Web address" }) };
}

describe("retained browser navigation", () => {
  beforeEach(async () => {
    await setLocale("en");
  });
  afterEach(cleanup);

  it("shows nearest entries first and traverses by entry ID even for duplicate URLs", async () => {
    const { user, history, navigate } = setup(true);
    const back = screen.getByRole("button", { name: "Back" });
    expect(fireEvent.contextMenu(back)).toBe(false);
    const items = await screen.findAllByRole("menuitem");
    expect(items.map(item => item.textContent)).toEqual(["Second", "First"]);
    expect(items[0]).toHaveFocus();
    await user.keyboard("{ArrowDown}{Enter}");
    expect(navigate).toHaveBeenCalledWith({ operation: "traverse", entryId: "0" });
    expect(screen.queryByRole("menu")).toBeNull();
    const forward = screen.getByRole("button", { name: "Forward" });
    fireEvent.contextMenu(forward);
    expect(await screen.findByRole("menuitem")).toHaveTextContent("Next");
    await user.keyboard("{Escape}");
    expect(forward).toHaveFocus();
    expect(history).toHaveBeenCalledTimes(2);
    expect(navigate).toHaveBeenCalledTimes(1);
  });

  it("reports an empty direction or a failed read without navigating", async () => {
    const { history, navigate } = setup(true);
    const forward = screen.getByRole("button", { name: "Forward" });
    history.mockResolvedValueOnce({ entries: [{ id: "1", title: "Only", url: "about:blank" }], currentIndex: 0 });
    fireEvent.contextMenu(forward);
    await screen.findByText("No pages in this direction.");
    history.mockRejectedValueOnce(new Error("No lease"));
    fireEvent.contextMenu(forward);
    await screen.findByText("Could not load page history.");
    expect(navigate).not.toHaveBeenCalled();
  });

  it("does not navigate on release after a touch hold", async () => {
    const { navigate, user } = setup(true);
    const back = screen.getByRole("button", { name: "Back" });
    await user.pointer({ keys: "[TouchA>]", target: back });
    await screen.findByRole("menu");
    await user.pointer({ keys: "[/TouchA]", target: back });
    expect(navigate).not.toHaveBeenCalled();
    await user.click(document.body);
    expect(screen.queryByRole("menu")).toBeNull();
    await user.click(back);
    expect(navigate).toHaveBeenCalledWith({ operation: "go-back" });
  });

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
