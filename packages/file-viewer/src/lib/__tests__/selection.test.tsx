import { fireEvent, render, screen } from "@testing-library/react";
import { useRef } from "react";
import { describe, expect, it } from "vitest";

import { isTextEntryTarget, selectNodeContents, useSelectAllWithin } from "../selection.js";

function Harness() {
  const ref = useRef<HTMLDivElement>(null);
  useSelectAllWithin(ref);
  return (
    <div>
      <div ref={ref} data-testid="scope">
        <p data-testid="first">alpha</p>
        <p data-testid="second">beta</p>
      </div>
      <div data-testid="other">gamma</div>
      <input data-testid="field" defaultValue="typed" />
    </div>
  );
}

function caretInside(node: Node): void {
  const range = document.createRange();
  range.setStart(node, 0);
  range.collapse(true);
  const selection = window.getSelection();
  selection?.removeAllRanges();
  selection?.addRange(range);
}

describe("isTextEntryTarget", () => {
  it("recognizes fields and contenteditable, and not plain elements", () => {
    const input = document.createElement("input");
    const area = document.createElement("textarea");
    const editable = document.createElement("div");
    editable.setAttribute("contenteditable", "true");
    const plain = document.createElement("p");
    expect(isTextEntryTarget(input)).toBe(true);
    expect(isTextEntryTarget(area)).toBe(true);
    expect(isTextEntryTarget(editable)).toBe(true);
    expect(isTextEntryTarget(plain)).toBe(false);
    expect(isTextEntryTarget(null)).toBe(false);
  });
});

describe("selectNodeContents", () => {
  it("selects every child of a connected container", () => {
    const container = document.createElement("div");
    container.textContent = "hello world";
    document.body.append(container);
    expect(selectNodeContents(container)).toBe(true);
    expect(window.getSelection()?.toString()).toBe("hello world");
    container.remove();
  });

  it("does nothing for a detached or missing container", () => {
    expect(selectNodeContents(document.createElement("div"))).toBe(false);
    expect(selectNodeContents(null)).toBe(false);
  });
});

describe("useSelectAllWithin", () => {
  it("scopes Ctrl+A to the surface the reader's attention is in", () => {
    render(<Harness />);
    caretInside(screen.getByTestId("first").firstChild!);
    const handled = !fireEvent.keyDown(window, { key: "a", ctrlKey: true });
    expect(handled).toBe(true);
    expect(window.getSelection()?.toString()).toContain("alpha");
    expect(window.getSelection()?.toString()).toContain("beta");
  });

  it("leaves Ctrl+A in a text field to the browser", () => {
    render(<Harness />);
    const field = screen.getByTestId("field");
    field.focus();
    const handled = !fireEvent.keyDown(field, { key: "a", ctrlKey: true });
    expect(handled).toBe(false);
  });

  it("does not hijack Ctrl+A when attention is elsewhere", () => {
    render(<Harness />);
    caretInside(screen.getByTestId("other").firstChild!);
    const handled = !fireEvent.keyDown(window, { key: "a", ctrlKey: true });
    expect(handled).toBe(false);
  });
});
