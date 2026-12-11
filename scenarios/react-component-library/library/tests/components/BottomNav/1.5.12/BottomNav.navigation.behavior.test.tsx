import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { BottomNav } from "@vrooli/react-component-library/BottomNav/1";

afterEach(cleanup);

describe("BottomNav draft link activation", () => {
  it("routes plain anchor activations and leaves modified activations native", () => {
    const onItemSelect = vi.fn();
    render(
      <BottomNav
        label="Mobile navigation"
        onItemSelect={onItemSelect}
        items={[
          { id: "home", label: "Home", href: "/", active: true, testId: "home-tab" },
          { id: "settings", label: "Settings", href: "/settings", testId: "settings-tab" },
        ]}
      />,
    );
    const link = screen.getByTestId("home-tab");

    const plain = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    link.dispatchEvent(plain);
    expect(plain.defaultPrevented).toBe(true);
    expect(onItemSelect).toHaveBeenCalledOnce();

    for (const init of [
      { button: 0, ctrlKey: true },
      { button: 0, metaKey: true },
      { button: 0, shiftKey: true },
      { button: 0, altKey: true },
      { button: 1 },
    ]) {
      const event = new MouseEvent("click", { bubbles: true, cancelable: true, ...init });
      link.dispatchEvent(event);
      expect(event.defaultPrevented).toBe(false);
    }
    expect(onItemSelect).toHaveBeenCalledOnce();
  });

  it("keeps disabled destinations inert", () => {
    const onItemSelect = vi.fn();
    render(
      <BottomNav
        label="Mobile navigation"
        onItemSelect={onItemSelect}
        items={[{ id: "disabled", label: "Disabled", href: "/disabled", disabled: true }]}
      />,
    );
    const link = screen.getByRole("link", { name: "Disabled" });
    expect(link).not.toHaveAttribute("href");
    const event = new MouseEvent("click", { bubbles: true, cancelable: true, button: 0 });
    link.dispatchEvent(event);
    expect(event.defaultPrevented).toBe(true);
    expect(onItemSelect).not.toHaveBeenCalled();
  });
});
