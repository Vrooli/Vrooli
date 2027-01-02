import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { BottomNav } from "@vrooli/react-component-library/BottomNav/1";

afterEach(cleanup);

describe("BottomNav shared link renderer", () => {
  it("delegates link rendering while preserving tab attributes and disabled semantics", () => {
    const onItemSelect = vi.fn();
    render(
      <BottomNav
        label="Mobile navigation"
        onItemSelect={onItemSelect}
        renderLink={(_item, props) => (
          <a {...props} data-shared-link-renderer="true" />
        )}
        items={[
          {
            id: "home",
            label: "Home",
            href: "/",
            active: true,
            testId: "home-tab",
          },
          {
            id: "disabled",
            label: "Disabled",
            href: "/disabled",
            disabled: true,
            testId: "disabled-tab",
          },
        ]}
      />,
    );

    const home = screen.getByTestId("home-tab");
    expect(home).toHaveAttribute("data-shared-link-renderer", "true");
    expect(home).toHaveAttribute("href", "/");
    expect(home).toHaveAttribute("aria-current", "page");

    const disabled = screen.getByTestId("disabled-tab");
    expect(disabled).toHaveAttribute("aria-disabled", "true");
    expect(disabled).not.toHaveAttribute("href");

    const activation = new MouseEvent("click", {
      bubbles: true,
      cancelable: true,
      button: 0,
    });
    disabled.dispatchEvent(activation);
    expect(activation.defaultPrevented).toBe(true);
    expect(onItemSelect).not.toHaveBeenCalled();
  });
});
