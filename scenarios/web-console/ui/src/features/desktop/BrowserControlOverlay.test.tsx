import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { expect, it, vi } from "vitest";
import { setLocale } from "../../i18n";
import { BrowserControlOverlay } from "./BrowserControlOverlay";

it.each([
  ["en", "Release control"],
  ["ja", "操作権を解放"],
  ["ar", "تحرير التحكم"],
] as const)("keeps the release action clear of zoom, draggable and keyboard accessible in %s", async (locale, label) => {
  await setLocale(locale);
  const release = vi.fn();
  render(<BrowserControlOverlay onRelease={release} />);
  const button = screen.getByRole("button", { name: label });
  expect(button.childElementCount).toBe(0);
  expect(button.parentElement).toHaveStyle({ left: "100%", top: "100%" });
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
