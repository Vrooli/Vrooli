import { fireEvent, render } from "@testing-library/react";
import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { useOverlaySurface } from "@vrooli/react-component-library/useOverlaySurface/1";

function BackdropHarness({ onBubbledClick }: { onBubbledClick: () => void }) {
  const [open, setOpen] = useState(true);
  const overlay = useOverlaySurface({
    open,
    onOpenChange: setOpen,
    kind: "menu",
    dismiss: { backdrop: true },
  });
  if (!overlay.present) return null;
  return (
    <div {...overlay.rootProps} onClick={onBubbledClick}>
      <output data-testid="state">{overlay.open ? "open" : "closed"}</output>
      <button type="button" data-testid="backdrop" {...overlay.backdropProps}>
        Backdrop
      </button>
      <div ref={overlay.surfaceRef} data-testid="surface" />
    </div>
  );
}

describe("useOverlaySurface backdrop dismissal", () => {
  it("dismisses on the completed click, not the press that precedes it", () => {
    const onBubbledClick = vi.fn();
    const { getByTestId } = render(<BackdropHarness onBubbledClick={onBubbledClick} />);
    const backdrop = getByTestId("backdrop");

    // The press alone must leave the overlay open. If it dismissed here, the
    // rest of the tap (mouseup/click) would land on the control underneath and
    // activate it — a terminal-link menu reopening on its own backdrop.
    fireEvent.pointerDown(backdrop);
    expect(getByTestId("state")).toHaveTextContent("open");

    fireEvent.click(backdrop);
    expect(getByTestId("state")).toHaveTextContent("closed");
    expect(onBubbledClick).not.toHaveBeenCalled();
  });
});
