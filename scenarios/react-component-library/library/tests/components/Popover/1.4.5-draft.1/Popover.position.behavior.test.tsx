import { act, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { Popover, PopoverParts } from "../../../../components/Popover/versions/1.4.5-draft.1/Popover";

const TRIGGER = { left: 300, top: 200, width: 100, height: 40 };

/** Frames run only when the test says so, as many as it says. */
let frames: Map<number, FrameRequestCallback>;
const runFrame = () => {
  const due = [...frames.values()];
  frames.clear();
  act(() => {
    due.forEach((frame) => frame(0));
  });
};

const left = () => screen.getByRole("dialog").style.getPropertyValue("--rcl-popover-left");
const top = () => screen.getByRole("dialog").style.getPropertyValue("--rcl-popover-top");

/** The content comes one step later than the trigger, as it does behind a portal. */
function Late({ ready }: { ready: boolean }) {
  return (
    <Popover open>
      <PopoverParts.Trigger>Launcher</PopoverParts.Trigger>
      {ready ? <PopoverParts.Content initialFocus="none">Details</PopoverParts.Content> : null}
    </Popover>
  );
}

describe("Popover position", () => {
  beforeEach(() => {
    frames = new Map();
    let id = 0;
    vi.stubGlobal("requestAnimationFrame", (frame: FrameRequestCallback) => {
      id += 1;
      frames.set(id, frame);
      return id;
    });
    vi.stubGlobal("cancelAnimationFrame", (frame: number) => {
      frames.delete(frame);
    });
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(function (
      this: HTMLElement,
    ) {
      if (this.hasAttribute("data-rcl-popover-trigger"))
        return new DOMRect(TRIGGER.left, TRIGGER.top, TRIGGER.width, TRIGGER.height);
      // Drawn where its own two values put it.
      const at = (name: string) => Number.parseFloat(this.style.getPropertyValue(name)) || 0;
      return new DOMRect(at("--rcl-popover-left"), at("--rcl-popover-top"), 200, 100);
    });
  });
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("finds its place when the page scrolls in the frame it opens", () => {
    const { rerender } = render(<Late ready={false} />);
    fireEvent.scroll(window);
    runFrame();
    rerender(<Late ready />);
    runFrame();
    expect(left()).toBe("300px");
    expect(top()).toBe("248px");
  });

  it("follows its content after such an opening", () => {
    const observed: Element[] = [];
    vi.stubGlobal(
      "ResizeObserver",
      class {
        observe(element: Element) {
          observed.push(element);
        }
        unobserve() {}
        disconnect() {}
      },
    );
    const { rerender } = render(<Late ready={false} />);
    fireEvent.scroll(window);
    runFrame();
    rerender(<Late ready />);
    runFrame();
    runFrame();
    expect(observed).toContain(screen.getByRole("dialog"));
    expect(observed).toContain(screen.getByRole("button", { name: "Launcher" }));
  });
});
