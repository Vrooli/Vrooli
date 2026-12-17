import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { BrowserControlOverlay } from "./BrowserControlOverlay";

it("moves the label from top center without releasing control and still accepts taps and keyboard clicks", () => {
  const release = vi.fn();
  render(<BrowserControlOverlay onRelease={release} />);
  const button = screen.getByRole("button", { name: "Release control" });
  expect(button.childElementCount).toBe(0);
  expect(button.parentElement).toHaveStyle({ left: "50%", top: "0%" });
  const pointer = { button: 0, pointerId: 1, clientX: 20, clientY: 20 };
  fireEvent.pointerDown(button, pointer);
  fireEvent.pointerMove(button, { ...pointer, clientX: -20, clientY: 100 });
  fireEvent.pointerUp(button, pointer);
  fireEvent.click(button, { detail: 1 });
  expect(button.parentElement).toHaveStyle({ left: "0%", top: "100%" });
  expect(release).not.toHaveBeenCalled();
  fireEvent.click(button, { detail: 0 });
  expect(release).toHaveBeenCalledTimes(1);
  fireEvent.pointerDown(button, pointer);
  fireEvent.pointerMove(button, { ...pointer, clientX: 22 });
  fireEvent.pointerUp(button, pointer);
  fireEvent.click(button, { detail: 1 });
  expect(release).toHaveBeenCalledTimes(2);
});
