import { act, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { expect, it, vi } from "vitest";
import { BrowserKeyboard } from "./BrowserKeyboard";

it("retains a toolbar draft while sending full keyboard keys and one-shot chords directly", () => {
  const send = vi.fn();
  const key = vi.fn();
  render(<BrowserKeyboard directKeys onSend={send} onKey={key} onInvalidShortcut={vi.fn()} />);
  const tap = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
  fireEvent.change(screen.getByRole("textbox"), { target: { value: "later" } });
  tap("Full");
  expect(screen.getByRole("group", { name: "Browser keyboard controls" })).toContainElement(screen.getByRole("button", { name: "Toolbar" }));
  expect(screen.queryByRole("button", { name: "Full" })).toBeNull();
  expect(screen.queryByRole("textbox")).toBeNull();
  tap("Ctrl");
  tap("a");
  tap("b");
  tap("#+=");
  tap("?");
  tap("Enter");
  expect(send.mock.calls).toEqual([["later", []], ["a", ["Control"]], ["b", []], ["?", []]]);
  expect(key).toHaveBeenCalledWith("Enter", []);
  tap("Toolbar");
  expect(screen.getByRole("textbox")).toHaveValue("later");
  expect(screen.getByRole("textbox")).toHaveFocus();
});

it("includes function keys and shifted punctuation on a wide keyboard", () => {
  const bounds = vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockReturnValue(new DOMRect(0, 0, 920, 40));
  try {
    const send = vi.fn();
    const key = vi.fn();
    render(<BrowserKeyboard directKeys onSend={send} onKey={key} onInvalidShortcut={vi.fn()} />);
    const tap = (name: string) => fireEvent.click(screen.getByRole("button", { name }));
    tap("Full");
    tap("F12");
    tap("Shift");
    tap("!");
    tap("Toolbar");
    expect(screen.getByRole("textbox")).toHaveFocus();
    expect(key.mock.calls).toEqual([["F12", []]]);
    expect(send).toHaveBeenCalledWith("!", ["Shift"]);
  } finally {
    bounds.mockRestore();
  }
});

it.each(["toolbar", "full"])("repeats Backspace only while held on the %s keyboard", (layout) => {
  const key = vi.fn();
  render(<BrowserKeyboard directKeys onSend={vi.fn()} onKey={key} onInvalidShortcut={vi.fn()} />);
  if (layout === "full") fireEvent.click(screen.getByRole("button", { name: "Full" }));
  const backspace = screen.getByRole("button", { name: "Backspace" });
  vi.useFakeTimers();
  try {
    fireEvent.pointerDown(backspace, { button: 0 });
    act(() => { vi.advanceTimersByTime(480); });
    expect(key).toHaveBeenCalledTimes(3);
    expect(key).toHaveBeenLastCalledWith("Backspace", [], true);
    fireEvent.pointerUp(backspace);
    vi.advanceTimersByTime(500);
    expect(key).toHaveBeenCalledTimes(3);
  } finally { vi.useRealTimers(); }
});

it("streams typed text and edits immediately to the remote surface", () => {
  const send = vi.fn();
  const key = vi.fn();
  render(<BrowserKeyboard directKeys onSend={send} onKey={key} onInvalidShortcut={vi.fn()} />);
  const field = screen.getByRole("textbox");
  fireEvent.change(field, { target: { value: "hello" } });
  expect(send).toHaveBeenLastCalledWith("hello", []);
  fireEvent.change(field, { target: { value: "hel" } });
  expect(key.mock.calls).toEqual([["Backspace", [], false], ["Backspace", [], false]]);
  fireEvent.change(field, { target: { value: "hel\n" } });
  expect(key).toHaveBeenLastCalledWith("Enter", [], false);
  fireEvent.keyDown(field, { key: "Enter" });
  expect(key.mock.calls.filter(([name]) => name === "Enter")).toHaveLength(2);
});
