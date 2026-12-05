import { screen } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { Button } from "@vrooli/react-component-library/Button/2.2.14";

describe("Button", () => {
  it("renders children and applies primary variant by default", () => {
    renderWithProviders(<Button data-testid="b">Save</Button>);
    const el = screen.getByTestId("b");
    expect(el).toHaveTextContent("Save");
    expect(el).toHaveAttribute("data-control-variant", "primary");
  });

  it("merges custom className", () => {
    renderWithProviders(<Button data-testid="b" className="custom-x">Go</Button>);
    expect(screen.getByTestId("b").className).toMatch(/custom-x/);
  });

  it("applies the requested variant", () => {
    renderWithProviders(<Button data-testid="b" variant="danger">Delete</Button>);
    expect(screen.getByTestId("b")).toHaveAttribute("data-control-variant", "danger");
  });

  it("invokes onClick when activated", async () => {
    const onClick = vi.fn();
    renderWithProviders(<Button data-testid="b" onClick={onClick}>Run</Button>);
    await userEvent.click(screen.getByTestId("b"));
    expect(onClick).toHaveBeenCalledOnce();
  });

  it("disables and exposes aria-busy while pending", () => {
    renderWithProviders(<Button pending pendingLabel="Saving…" data-testid="b">Save</Button>);
    const el = screen.getByTestId("b");
    expect(el).toBeDisabled();
    expect(el).toHaveAttribute("aria-busy", "true");
  });

  it("forwards ref to the button element", () => {
    let captured: HTMLButtonElement | null = null;
    renderWithProviders(<Button ref={(el) => { captured = el; }}>x</Button>);
    expect(captured).toBeInstanceOf(HTMLButtonElement);
  });

});
