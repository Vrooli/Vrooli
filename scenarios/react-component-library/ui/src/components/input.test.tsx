/**
 * Unit tests for the Input primitive.
 *
 * What these tests pin:
 *   - The tokenized base styling marker (`data-rcl-input`) is always emitted.
 *   - Custom className remains a caller-owned extension seam.
 *   - The forwardRef contract holds: useRef(null) populates with the
 *     real HTMLInputElement.
 *   - Arbitrary props pass through (placeholder, type, disabled).
 *   - Typing produces the expected value (smoke check on the
 *     controlled-input contract).
 *
 * No dedicated mock seam needed; the primitive is a leaf wrapper. When
 * a scenario adds form-validation behaviour, tests grow alongside.
 */
import { useRef } from "react";
import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import userEvent from "@testing-library/user-event";

import { Input } from "./Input";

describe("Input", () => {
  it("emits the base className chunk so the cn() merge contract holds", () => {
    renderWithProviders(<Input data-testid="i" />);
    const el = screen.getByTestId("i");
    expect(el).toHaveAttribute("data-rcl-input", "true");
    expect(el.className).toContain("shadow-[var(--elev-raised)]");

    const styles = [...document.querySelectorAll("style")].map((style) => style.textContent ?? "").join("\n");
    expect(styles).toContain("border: var(--border-hairline) solid var(--color-border)");
    expect(styles).toContain("background: var(--color-field)");
    expect(styles).toContain("[data-rcl-input]:focus-visible");
    expect(styles).toContain("border-color: var(--color-focus)");
  });

  it("merges a custom className with the base classes via cn()", () => {
    renderWithProviders(<Input data-testid="i" className="custom-extra px-6" />);
    const el = screen.getByTestId("i");
    expect(el.className).toMatch(/custom-extra/);
    expect(el.className).toContain("px-6");
    expect(el.className).toContain("shadow-[var(--elev-raised)]");
    expect(el).toHaveAttribute("data-rcl-input", "true");
  });

  it("forwards ref to the underlying HTMLInputElement", () => {
    const Capture = () => {
      const ref = useRef<HTMLInputElement | null>(null);
      return (
        <>
          <Input ref={ref} data-testid="i" />
          <button
            type="button"
            data-testid="probe"
            onClick={() => {
              if (ref.current instanceof HTMLInputElement) {
                ref.current.setAttribute("data-ref-ok", "true");
              }
            }}
          >
            probe
          </button>
        </>
      );
    };
    renderWithProviders(<Capture />);
    screen.getByTestId("probe").click();
    expect(screen.getByTestId("i")).toHaveAttribute("data-ref-ok", "true");
  });

  it("passes through arbitrary input attributes (type, placeholder, disabled)", () => {
    renderWithProviders(<Input data-testid="i" type="email" placeholder="email-ph" disabled />);
    const el = screen.getByTestId<HTMLInputElement>("i");
    expect(el.type).toBe("email");
    expect(el.placeholder).toBe("email-ph");
    expect(el.disabled).toBe(true);
  });

  it("registers user typing through the native input value", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Input data-testid="i" />);
    const el = screen.getByTestId<HTMLInputElement>("i");

    await user.type(el, "abc");

    expect(el.value).toBe("abc");
  });
});
