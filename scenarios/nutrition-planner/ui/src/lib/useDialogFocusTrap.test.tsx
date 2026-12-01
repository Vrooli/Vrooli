import { useLayoutEffect, useRef, useState } from "react";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders, requireValue } from "../test-utils";
import { describe, expect, it, vi } from "vitest";

import { useDialogFocusTrap } from "./useDialogFocusTrap";

function EmptyDialog({ selector = "[role=dialog]" }: { selector?: string }) {
  const [open] = useState(true);
  const onClose = vi.fn();
  useDialogFocusTrap(open, onClose, selector);
  return <div role="dialog"><p>No focusable controls</p></div>;
}


function FocusableDialog({ onClose }: { onClose: () => void }) {
  const previousSvg = useRef<SVGSVGElement>(null);
  useLayoutEffect(() => previousSvg.current?.focus(), []);
  useDialogFocusTrap(true, onClose);
  return <><svg ref={previousSvg} tabIndex={0} aria-label="previous focus" /><div role="dialog"><button type="button">First action</button><button type="button">Last action</button></div></>;
}

function PreferredInitialFocusDialog() {
  useDialogFocusTrap(true, vi.fn());
  return <div role="dialog"><button type="button">Dismiss</button><button type="button" data-dialog-initial-focus>First task</button></div>;
}

function UpdatingDialog() {
  const [open, setOpen] = useState(false);
  const [confirmed, setConfirmed] = useState(false);
  useDialogFocusTrap(open, () => setOpen(false));
  return <>
    <button type="button" onClick={() => setOpen(true)}>Open review</button>
    {open && <div role="dialog">
      {!confirmed && <button type="button" onClick={() => setConfirmed(true)}>Review changes</button>}
      <details><summary>Details</summary><button type="button">Hidden action</button></details>
      <button type="button" hidden>Hidden after last</button>
    </div>}
  </>;
}

const missingDialogText = "Dialog has not mounted";

function MissingDialog() {
  useDialogFocusTrap(true, vi.fn(), "#missing-dialog");
  return <p>{missingDialogText}</p>;
}

describe("useDialogFocusTrap", () => {
  it("prevents Tab from leaving an open dialog with no focusable controls", () => {
    renderWithProviders(<EmptyDialog />);
    const dialog = screen.getByRole("dialog");
    const event = new KeyboardEvent("keydown", { key: "Tab", bubbles: true, cancelable: true });
    fireEvent(dialog, event);
    expect(event.defaultPrevented).toBe(true);
  });

  it("[REQ:UX-002] wraps Tab focus at both ends of a dialog and closes on Escape", () => {
    const onClose = vi.fn();
    renderWithProviders(<FocusableDialog onClose={onClose} />);
    const first = screen.getByRole("button", { name: "First action" });
    const last = screen.getByRole("button", { name: "Last action" });
    expect(first).toHaveFocus();
    first.focus();
    fireEvent.keyDown(first, { key: "Tab", shiftKey: true });
    expect(last).toHaveFocus();
    last.focus();
    fireEvent.keyDown(last, { key: "Tab" });
    expect(first).toHaveFocus();
    fireEvent.keyDown(screen.getByRole("dialog"), { key: "Escape" });
    expect(onClose).toHaveBeenCalledOnce();
  });

  it("focuses a marked task control before a secondary dialog close action", () => {
    renderWithProviders(<PreferredInitialFocusDialog />);
    expect(screen.getByRole("button", { name: "First task" })).toHaveFocus();
  });

  it("contains focus and restores the opener after the focused control disappears", async () => {
    renderWithProviders(<UpdatingDialog />);
    const opener = screen.getByRole("button", { name: "Open review" });
    opener.focus();
    fireEvent.click(opener);
    const review = screen.getByRole("button", { name: "Review changes" });
    expect(review).toHaveFocus();

    fireEvent.click(review);
    const details = requireValue(screen.getByRole("dialog").querySelector("summary"), "dialog summary");
    await waitFor(() => expect(details).toHaveFocus());
    fireEvent.keyDown(details, { key: "Tab" });
    expect(details).toHaveFocus();
    fireEvent.keyDown(details, { key: "Escape" });
    expect(opener).toHaveFocus();
  });

  it("tolerates an open state before its dialog element is mounted", () => {
    renderWithProviders(<MissingDialog />);
    expect(screen.getByText(missingDialogText)).toBeInTheDocument();
  });
});
