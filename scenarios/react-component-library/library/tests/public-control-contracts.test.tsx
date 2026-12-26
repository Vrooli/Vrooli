import { act, fireEvent, render, renderHook, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Slider } from "@vrooli/react-component-library/Slider/1";
import { Switch } from "@vrooli/react-component-library/Switch/1";
import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";

it("keeps the secondary action size and allows a square shape instead of the default pill", () => {
  render(<>
    <Button variant="secondary" size="lg">Delete</Button>
    <Button variant="secondary" size="lg" shape="square">Fix</Button>
  </>);
  const action = screen.getByRole("button", { name: "Delete" });
  expect(action).toHaveAttribute("data-control-size", "lg");
  expect(action).toHaveAttribute("data-control-variant", "secondary");
  expect(action).toHaveAttribute("data-control-shape", "pill");
  expect(screen.getByRole("button", { name: "Fix" })).toHaveAttribute("data-control-shape", "square");
});

function renderConfirm(props: Partial<Parameters<typeof AlertDialog>[0]> = {}) {
  const onCancel = vi.fn();
  const onConfirm = vi.fn();
  const result = render(
    <AlertDialog
      open
      title="Delete thing?"
      description="This cannot be undone."
      cancelLabel="Keep it"
      confirmLabel="Delete"
      onCancel={onCancel}
      onConfirm={onConfirm}
      testIdPrefix="test-confirm"
      {...props}
    />,
  );
  return { onCancel, onConfirm, ...result };
}

describe("AlertDialog consumer contract", () => {
  it("returns null when closed", () => {
    renderConfirm({ open: false });
    expect(screen.queryByTestId("test-confirm-dialog")).toBeNull();
  });

  it("renders alertdialog semantics with labelled title and described body", () => {
    renderConfirm();
    const panel = screen.getByRole("alertdialog");
    expect(panel.getAttribute("aria-modal")).toBe("true");
    const labelledBy = panel.getAttribute("aria-labelledby");
    const describedBy = panel.getAttribute("aria-describedby");
    expect(document.getElementById(labelledBy as string)?.textContent).toBe("Delete thing?");
    expect(document.getElementById(describedBy as string)?.textContent).toBe("This cannot be undone.");
  });

  it("auto-focuses the cancel button on open", async () => {
    renderConfirm();
    // The overlay substrate directs initial focus on the next animation frame
    // so the surface is laid out before anything is focused into it.
    await waitFor(() => {
      expect(document.activeElement).toBe(screen.getByTestId("test-confirm-cancel"));
    });
  });

  it("cancels on Escape", () => {
    const { onCancel, onConfirm } = renderConfirm();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(onConfirm).not.toHaveBeenCalled();
  });

  it("does not confirm or cancel from panel interaction", () => {
    const { onCancel } = renderConfirm();
    fireEvent.click(screen.getByRole("alertdialog"));
    expect(onCancel).not.toHaveBeenCalled();
    fireEvent.click(screen.getByTestId("test-confirm-dialog"));
    expect(onCancel).not.toHaveBeenCalled();
  });

  it("fires each button's handler", async () => {
    const { onCancel, onConfirm } = renderConfirm();
    fireEvent.click(screen.getByTestId("test-confirm-cancel"));
    expect(onCancel).toHaveBeenCalledTimes(1);
    await act(async () => { fireEvent.click(screen.getByTestId("test-confirm-confirm")); });
    expect(onConfirm).toHaveBeenCalledTimes(1);
  });

  it("marks the confirm action destructive only when requested", () => {
    const destructive = renderConfirm({ destructive: true });
    expect(screen.getByTestId("test-confirm-confirm")).toHaveAttribute("data-tone", "destructive");
    expect(screen.getByTestId("test-confirm-cancel")).toHaveAttribute("data-tone", "default");
    destructive.unmount();
    renderConfirm();
    expect(screen.getByTestId("test-confirm-confirm")).toHaveAttribute("data-tone", "default");
  });

  it("traps focus inside the card", () => {
    renderConfirm();
    const panel = screen.getByRole("alertdialog");
    const confirm = screen.getByTestId("test-confirm-confirm");
    confirm.focus();
    fireEvent.keyDown(panel, { key: "Tab" });
    expect(panel.contains(document.activeElement)).toBe(true);
    const cancel = screen.getByTestId("test-confirm-cancel");
    cancel.focus();
    fireEvent.keyDown(panel, { key: "Tab", shiftKey: true });
    expect(panel.contains(document.activeElement)).toBe(true);
  });

  it("renders on the alert z tier, above the drawer and menu tiers", () => {
    renderConfirm();
    const sheet = Array.from(document.head.querySelectorAll("style[data-rcl-sheet]"))
      .map((node) => node.textContent ?? "")
      .find((css) => css.includes("[data-rcl-alert-dialog-layer]"));
    expect(sheet).toBeTruthy();
    // A confirmation is the topmost interactive surface: it is raised from
    // inside drawers and menus, so sharing --layer-modal with them left it
    // winning only by DOM order, and losing outright to --layer-menu.
    expect(sheet).toContain("z-index: var(--layer-alert)");
    expect(sheet).not.toContain("z-index: var(--layer-modal");
  });
});

function injectedCss(): string {
  return Array.from(document.querySelectorAll("style"))
    .map((el) => el.textContent ?? "")
    .join("\n");
}

describe("switch and slider gesture contract", () => {
  it("gives the switch track sole ownership of a horizontal drag", () => {
    render(<Switch aria-label="Adaptive chrome" defaultChecked />);
    const css = injectedCss();

    // `pan-y` only asks the browser to *prefer* vertical panning; on a target
    // this small it takes every drag that drifts off-axis, and a drag ending
    // outside the switch gets cancelled rather than committed.
    expect(css).toMatch(/\[data-kind="switch"\][^{]*\[data-rcl-selection-indicator\][^{]*\{[^}]*touch-action:\s*none/s);
    expect(css).not.toMatch(/\[data-kind="switch"\][^{]*\[data-rcl-selection-indicator\][^{]*\{[^}]*touch-action:\s*pan-y/s);
  });

  it("renders no tick on a switch", () => {
    render(<Switch aria-label="Adaptive chrome" defaultChecked />);
    // The checked-state mark is the checkbox's. On a track it reads as a defect.
    expect(injectedCss()).toMatch(
      /\[data-kind="switch"\]\s*\[data-rcl-selection-indicator\]::after\s*\{\s*content:\s*none/,
    );
  });

  it("gives the slider sole ownership of a horizontal drag", () => {
    render(<Slider aria-label="Volume" defaultValue={40} />);
    // The area owns the gesture, not the native input: the input's own drag
    // only engages on the native thumb, a moving ~20px target, so grabbing the
    // thumb worked only some of the time.
    const css = injectedCss();
    expect(css).toMatch(/\[data-rcl-slider-area\]\s*\{[^}]*touch-action:\s*none/s);
    expect(css).toMatch(/\[data-rcl-slider-input\]\s*\{[^}]*pointer-events:\s*none/s);
  });

  it("centres the switch thumb on the axis rather than by a computed offset", () => {
    render(<Switch aria-label="Adaptive chrome" defaultChecked />);
    const css = injectedCss();
    // Positioning it by an inset requires knowing whether the declared track
    // height is a content or a border box; the host's reset decides that, and
    // under border-box the thumb sat low.
    expect(css).toMatch(
      /\[data-kind="switch"\]\s*\[data-rcl-selection-indicator\]::before\s*\{[^}]*inset-block-start:\s*50%/s,
    );
    expect(css).toMatch(
      /\[data-kind="switch"\]\s*\[data-rcl-selection-indicator\]\s*\{[^}]*box-sizing:\s*border-box/s,
    );
  });

  it("keeps the switch operable by tap after the drag handlers are attached", () => {
    render(<Switch aria-label="Adaptive chrome" />);
    const control = screen.getByRole("switch");
    expect(control).toHaveAttribute("aria-checked", "false");
    fireEvent.click(control);
    expect(control).toHaveAttribute("aria-checked", "true");
  });
});

describe("useMediaQuery", () => {
  afterEach(() => vi.unstubAllGlobals());
  it("tracks matchMedia changes and removes its listener", () => {
    let matches = false;
    let listener: (() => void) | undefined;
    const remove = vi.fn();
    vi.stubGlobal("matchMedia", vi.fn(() => ({
      get matches() { return matches; },
      addEventListener: (_: string, cb: () => void) => { listener = cb; },
      removeEventListener: remove,
    })));
    const { result, unmount } = renderHook(() => useMediaQuery("(min-width: 1px)"));
    expect(result.current).toBe(false);
    act(() => { matches = true; listener?.(); });
    expect(result.current).toBe(true);
    unmount();
    expect(remove).toHaveBeenCalledWith("change", listener);
  });
});
