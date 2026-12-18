import { describe, expect, it } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { Button, useButtonLabelFit } from "../../../../components/Button/versions/2.2.18-draft.1/Button";

describe("Button label wrapping", () => {
  it("keeps the compact default and wraps only when explicitly requested", () => {
    renderWithProviders(
      <>
        <Button>Save</Button>
        <Button wrapLabel>Review a long recovery action before retrying</Button>
      </>,
    );

    const compact = screen.getByRole("button", { name: "Save" });
    const wrapped = screen.getByRole("button", { name: "Review a long recovery action before retrying" });
    const compactLabel = compact.querySelector('[data-control-slot="label"]');
    const wrappedLabel = wrapped.querySelector('[data-control-slot="label"]');

    expect(compact).not.toHaveAttribute("data-rcl-button-wrap-label");
    expect(wrapped).toHaveAttribute("data-rcl-button-wrap-label");
    expect(compactLabel).not.toBeNull();
    expect(wrappedLabel).not.toBeNull();
    expect(getComputedStyle(compactLabel!).whiteSpace).toBe("nowrap");
    expect(getComputedStyle(wrappedLabel!).whiteSpace).toBe("normal");
    expect(getComputedStyle(wrapped).justifyContent).toBe("flex-start");
  });
});

it("reads the current label at activation even before a resize notification", () => {
  const decisions: boolean[] = [];
  function Fixture({ label }: { label: string }) {
    const fit = useButtonLabelFit(label);
    return <Button data-clipped={String(fit.clipped)} ref={fit.ref} onClick={() => decisions.push(fit.isClipped())}>
      {label}
    </Button>;
  }
  const { rerender } = render(<Fixture label="Keep" />);
  const button = screen.getByRole("button");
  const slot = screen.getByTestId("button-label");
  let width = 84;
  Object.defineProperties(slot, {
    clientWidth: { value: 90 },
    scrollWidth: { get: () => width },
  });
  fireEvent.click(button);
  width = 144;
  fireEvent.click(button);
  expect(decisions).toEqual([false, true]);
  rerender(<Fixture label="Keep the original copy" />);
  expect(button).toHaveAttribute("data-clipped", "true");
});
