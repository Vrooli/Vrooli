import { cleanup, render } from "@testing-library/react";
import { createRef, useImperativeHandle } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { Size } from "../api/surfaces";
import { usePresenter } from "./usePresenter";

function setup(hidden = false) {
  const controller = createRef<ReturnType<typeof usePresenter>>();
  function Target({ size }: { size?: Size }) {
    const presenter = usePresenter(size);
    useImperativeHandle(controller, () => presenter);
    return (
      <>
        <span className={hidden ? "hidden" : "ring"} ref={presenter.cursor} />
        <span ref={presenter.pulse} />
      </>
    );
  }
  const view = render(<Target size={{ width: 100, height: 50 }} />);
  const presenter = controller.current;
  const cursor = presenter?.cursor.current;
  const pulse = presenter?.pulse.current;
  if (!presenter || !cursor || !pulse) throw new Error("Missing presentation elements");
  const cancel = vi.fn();
  const animate = vi.fn((_frames: Keyframe[], _options: KeyframeAnimationOptions | number) => ({ cancel }));
  Object.defineProperty(pulse, "animate", { value: animate });
  return { ...presenter, cursor, pulse, animate, cancel, reset: () => view.rerender(<Target />) };
}

describe("Live presentation cursor", () => {
  afterEach(() => {
    cleanup();
    document.documentElement.removeAttribute("data-reduce-motion");
  });
  it("centers presses on logical pixels and anchors the click while the pointer moves away", () => {
    const { cursor, pulse, contact, animate, mark } = setup();
    mark({ x: 10, y: 24 }, "press");
    expect(cursor.style.left).toBe("10.5%");
    expect(cursor.style.top).toBe("49%");
    expect(cursor.dataset.state).toBe("press");
    expect(animate).not.toHaveBeenCalled();
    mark({ x: 10, y: 24 }, "click");
    mark({ x: 15, y: 24 });
    expect(cursor.dataset.state).toBe("hover");
    expect(cursor.style.left).toBe("15.5%");
    expect(pulse.style.left).toBe("10.5%");
    expect(contact.current).toMatchObject({ x: 0.105, y: 0.49, still: false });
    expect(animate).toHaveBeenCalledTimes(1);
  });
  it("shows a short stationary touch mark when motion is reduced and clears on a viewport change", () => {
    document.documentElement.setAttribute("data-reduce-motion", "");
    const { cursor, animate, mark, reset, cancel, position, contact } = setup();
    mark({ x: 2, y: 15 }, "tap");
    expect(cursor.dataset.state).toBeUndefined();
    expect(animate).toHaveBeenCalledWith([{ opacity: 1 }, { opacity: 1 }], 180);
    expect(position.current).toEqual({ x: 2, y: 15 });
    expect(contact.current).toMatchObject({ x: 0.025, y: 0.31, still: true });
    reset();
    expect(cancel).toHaveBeenCalledOnce();
    expect(position.current).toBeUndefined();
    expect(contact.current).toBeUndefined();
  });
  it("uses the system cursor on screen but keeps the trackpad target visible", () => {
    const { cursor, animate, mark } = setup(true);
    const point = { x: 31, y: 11 };
    mark(point, "click");
    expect(animate).not.toHaveBeenCalled();
    mark(point, "click", "pad");
    expect(cursor.dataset.input).toBe("pad");
    expect(animate).toHaveBeenCalledOnce();
    mark();
    expect(cursor.dataset.input).toBeUndefined();
    expect(cursor.dataset.state).toBeUndefined();
  });
});
