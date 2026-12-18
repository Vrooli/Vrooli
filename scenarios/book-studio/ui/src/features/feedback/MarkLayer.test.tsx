import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { MarkLayer } from "./MarkLayer";

afterEach(() => { vi.restoreAllMocks(); });

/** jsdom has no PointerEvent, so a pointer event is sent as a mouse event carrying its position. */
function pointer(element: HTMLElement, type: "pointerdown" | "pointermove" | "pointerup", clientX: number, clientY: number) {
  fireEvent(element, new MouseEvent(type, { bubbles: true, cancelable: true, clientX, clientY, button: 0 }));
}

/** Give the layer a 400 by 200 box at the page origin, as a laid-out page image would. */
function layer(marking: boolean, onDraw = vi.fn()) {
  render(<MarkLayer pending={[]} shown={null} marking={marking} label="page" onDraw={onDraw} />);
  const element = marking ? screen.getByRole("img", { name: "page" }) : document.querySelector<HTMLElement>(".mark-layer");
  if (!element) throw new Error("layer not rendered");
  vi.spyOn(element, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 400, 200));
  return { element, onDraw };
}

it("draws a box from a drag, as fractions of the page", () => {
  const { element, onDraw } = layer(true);
  pointer(element, "pointerdown", 40, 20);
  pointer(element, "pointermove", 200, 120);
  pointer(element, "pointerup", 240, 140);
  expect(onDraw).toHaveBeenCalledTimes(1);
  expect(onDraw).toHaveBeenCalledWith({ region: { x: 0.1, y: 0.1, width: 0.5, height: 0.6 } });
});

it("drops a pin from a press", () => {
  const { element, onDraw } = layer(true);
  pointer(element, "pointerdown", 100, 50);
  pointer(element, "pointerup", 100, 50);
  expect(onDraw).toHaveBeenCalledTimes(1);
  expect(onDraw).toHaveBeenCalledWith({ point: { x: 0.25, y: 0.25 } });
});

it("leaves the page alone when mark mode is off", () => {
  const { element, onDraw } = layer(false);
  pointer(element, "pointerdown", 40, 20);
  pointer(element, "pointerup", 240, 140);
  expect(onDraw).not.toHaveBeenCalled();
});

it("shows marks that are not sent yet with their number, and a saved mark that was asked for", () => {
  render(
    <MarkLayer
      pending={[{ number: 2, mark: { key: "k", leafId: "spread-1", thumb: null, mark: { type: "spread", spread: 1, region: { x: 0.2, y: 0.2, width: 0.3, height: 0.3 } } } }]}
      shown={{ type: "spread", spread: 1, point: { x: 0.5, y: 0.5 } }}
      marking={false}
      label="page"
      onDraw={vi.fn()}
    />,
  );
  expect(document.querySelector('.mark-box[data-tone="pending"]')).toHaveTextContent("2");
  expect(document.querySelector('.mark-pin[data-tone="shown"]')).toBeInTheDocument();
});
