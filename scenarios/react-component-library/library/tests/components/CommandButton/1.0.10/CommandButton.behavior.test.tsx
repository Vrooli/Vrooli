import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { CommandButton } from "@vrooli/react-component-library/CommandButton/1.0.10";

describe("CommandButton states", () => {
  it("announces a failed action and keeps the button reusable", async () => {
    render(<CommandButton action={() => Promise.reject(new Error("no"))}>Save</CommandButton>);
    const button = screen.getByRole("button", { name: /Save/ });
    fireEvent.click(button);
    await waitFor(() => expect(button).toHaveAttribute("data-rcl-command-state", "error"));
    expect(screen.getByRole("status")).toHaveTextContent("Try again");
    expect(button).not.toHaveAttribute("aria-busy");
  });

  it("announces success", async () => {
    render(<CommandButton action={() => Promise.resolve()}>Save</CommandButton>);
    fireEvent.click(screen.getByRole("button", { name: /Save/ }));
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Done"));
  });

  it("marks the button busy and ignores a second press while pending", () => {
    let runs = 0;
    render(<CommandButton action={() => { runs += 1; return new Promise(() => undefined); }}>Save</CommandButton>);
    const button = screen.getByRole("button", { name: /Save/ });
    fireEvent.click(button);
    fireEvent.click(button);
    expect(button).toHaveAttribute("aria-busy", "true");
    expect(runs).toBe(1);
  });

  it("lays no tone colour over the button fill, so every state label keeps the button's own contrast", () => {
    render(<CommandButton>Save</CommandButton>);
    const css = Array.from(document.querySelectorAll("style")).map((node) => node.textContent ?? "").join("\n");
    expect(css).toContain("data-rcl-command-button-labels");
    expect(css).not.toMatch(/data-rcl-command-button-label\]\[data-state="(success|error)"\][^}]*color:/);
  });
});
