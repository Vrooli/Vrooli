/**
 * Unit tests for the Textarea primitive.
 *
 * Mirrors `input.test.tsx`: the contract is identical (forwardRef, cn
 * merge, prop pass-through, value-on-type). Kept as a separate file so
 * a regression in either primitive has a single locus and the failure
 * message names the primitive that broke.
 */
import { useRef } from "react";
import { describe, expect, it } from "vitest";
import { screen } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import userEvent from "@testing-library/user-event";

import { Textarea } from "./Textarea";

describe("Textarea", () => {
  it("emits the base className chunk so the cn() merge contract holds", () => {
    renderWithProviders(<Textarea data-testid="t" />);
    const el = screen.getByTestId("t");
    expect(el).toHaveAttribute("data-rcl-textarea", "true");

    const styles = [...document.querySelectorAll("style")].map((style) => style.textContent ?? "").join("\n");
    expect(styles).toContain("border: var(--border-hairline) solid var(--color-border)");
    expect(styles).toContain("background: var(--color-field)");
    expect(styles).toContain("[data-rcl-textarea]:focus-visible");
    expect(styles).toContain("var(--color-focus)");
  });

  it("merges a custom className with the base classes via cn()", () => {
    renderWithProviders(<Textarea data-testid="t" className="image-tools-textarea custom-extra" />);
    const el = screen.getByTestId("t");
    expect(el.className).toMatch(/image-tools-textarea/);
    expect(el.className).toMatch(/custom-extra/);
    expect(el).toHaveAttribute("data-rcl-textarea", "true");
  });

  it("passes through caller attributes", () => {
    renderWithProviders(<Textarea data-testid="t" aria-label="Review rationale" disabled />);
    const el = screen.getByTestId<HTMLTextAreaElement>("t");
    expect(el).toHaveAttribute("aria-label", "Review rationale");
    expect(el).toBeDisabled();
  });

  it("forwards ref to the underlying HTMLTextAreaElement", () => {
    const Capture = () => {
      const ref = useRef<HTMLTextAreaElement | null>(null);
      return (
        <>
          <Textarea ref={ref} data-testid="t" />
          <button
            type="button"
            data-testid="probe"
            onClick={() => {
              if (ref.current instanceof HTMLTextAreaElement) {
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
    expect(screen.getByTestId("t")).toHaveAttribute("data-ref-ok", "true");
  });

  it("registers user typing through the native textarea value", async () => {
    const user = userEvent.setup();
    renderWithProviders(<Textarea data-testid="t" />);
    const el = screen.getByTestId<HTMLTextAreaElement>("t");

    await user.type(el, "hello\nworld");

    expect(el.value).toBe("hello\nworld");
  });
});
