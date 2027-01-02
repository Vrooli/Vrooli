import { fireEvent, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { renderWithProviders } from "../../test-utils";
import { describe, expect, it, vi } from "vitest";

import { TemplateRenderer } from "./TemplateRenderer";
import { DEFAULT_TEMPLATE } from "./library";
import { node } from "./spec";
import { parseHtml } from "../studio/htmlImport";

describe("TemplateRenderer canvas interactions", () => {
  it("selects the clicked layer and ignores canvas whitespace", () => {
    const spec = node("page", "page", {}, [node("headline", "text", { text: "Select me" })]);
    const onSelect = vi.fn();
    const { container, getByText } = renderWithProviders(
      <TemplateRenderer
        template={DEFAULT_TEMPLATE}
        spec={spec}
        mode="canvas"
        onSelect={onSelect}
      />,
    );
    const canvas = container.querySelector<HTMLElement>(".tpl");

    fireEvent.click(getByText("Select me"));
    expect(onSelect).toHaveBeenCalledTimes(1);
    expect(onSelect).toHaveBeenLastCalledWith("headline");

    if (!canvas) throw new Error("Template canvas was not rendered.");
    fireEvent.click(canvas);
    expect(onSelect).toHaveBeenCalledTimes(1);
  });

  it("routes a safe workspace link from presentation preview", () => {
    const spec = node("page", "page", {}, [
      node("settings-link", "text", { text: "Open settings", href: "/settings" }),
    ]);
    const onNavigateRoute = vi.fn();
    const { getByRole } = renderWithProviders(
      <TemplateRenderer
        template={DEFAULT_TEMPLATE}
        spec={spec}
        mode="preview"
        onNavigateRoute={onNavigateRoute}
      />,
    );

    fireEvent.click(getByRole("link", { name: "Open settings" }));

    expect(onNavigateRoute).toHaveBeenCalledWith("/settings");
  });

  it("replays sanitized imported routes and controls in the editable preview", async () => {
    const imported = parseHtml(
      '<form action="https://payments.example.test/submit">' +
        '<a href="/settings?tab=billing#summary">Settings</a>' +
        '<label><input type="checkbox" checked>Product updates</label>' +
        '<label><input type="radio" name="plan" value="basic" checked>Basic</label>' +
        '<label><input type="radio" name="plan" value="team">Team</label>' +
        '<label for="country">Country</label><select id="country"><option>United States</option><option>Canada</option></select>' +
        '<label for="message">Message</label><textarea id="message" placeholder="Write a note">private note</textarea>' +
        '<button type="button" aria-pressed="false">Details</button>' +
        "</form><script>window.__importedPageScript = true</script>",
      undefined,
      [],
      "https://source.example.test/plans",
    );
    const spec = imported.regionSpec(null);
    const serializedSpec = JSON.stringify(spec);
    const onNavigateRoute = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(
      <TemplateRenderer
        template={DEFAULT_TEMPLATE}
        spec={spec}
        mode="preview"
        onNavigateRoute={onNavigateRoute}
      />,
    );

    expect(serializedSpec).not.toContain("payments.example.test");
    expect(serializedSpec).not.toContain("private note");
    expect(serializedSpec).not.toContain("__importedPageScript");

    await user.tab();
    expect(screen.getByRole("link", { name: "Settings" })).toHaveFocus();
    await user.keyboard("{Enter}");
    expect(onNavigateRoute).toHaveBeenCalledWith("/settings?tab=billing#summary");

    const checkbox = screen.getByRole("checkbox", { name: "Product updates" });
    const basic = screen.getByRole("radio", { name: "Basic" });
    const team = screen.getByRole("radio", { name: "Team" });
    expect(checkbox).not.toBeChecked();
    expect(basic).not.toBeChecked();
    expect(team).not.toBeChecked();
    checkbox.focus();
    await user.keyboard(" ");
    basic.focus();
    await user.keyboard(" ");
    await user.keyboard("{ArrowRight}");
    expect(checkbox).toBeChecked();
    expect(basic).not.toBeChecked();
    expect(team).toBeChecked();

    const country = screen.getByRole("button", { name: "Country" });
    fireEvent.click(country);
    fireEvent.click(screen.getByRole("option", { name: "Canada" }));
    expect(screen.getByRole("button", { name: "Country" })).toHaveTextContent("Canada");

    const message = screen.getByRole("textbox", { name: "Message" });
    expect(message).toHaveValue("");
    fireEvent.change(message, { target: { value: "local preview note" } });
    expect(message).toHaveValue("local preview note");

    const details = screen.getByRole("button", { name: "Details" });
    expect(details).toHaveAttribute("aria-pressed", "false");
    details.focus();
    await user.keyboard("{Enter}");
    expect(details).toHaveAttribute("aria-pressed", "true");
  });

  it("moves layers before or after a target and leaves unrelated pointer gestures untouched", () => {
    const spec = node("page", "page", {}, [
      node("source", "text", { text: "Move me" }),
      node("target", "text", { text: "Target layer" }),
    ]);
    const onMoveLayer = vi.fn();
    const onSelect = vi.fn();
    const { container, getByText } = renderWithProviders(
      <TemplateRenderer
        template={DEFAULT_TEMPLATE}
        spec={spec}
        mode="canvas"
        onSelect={onSelect}
        onMoveLayer={onMoveLayer}
      />,
    );
    const root = container.querySelector<HTMLElement>(".tpl");
    const source = container.querySelector<HTMLElement>('[data-node-id="source"]');
    const target = container.querySelector<HTMLElement>('[data-node-id="target"]');
    if (!root || !source || !target) throw new Error("Canvas drag targets were not rendered.");

    vi.spyOn(target, "getBoundingClientRect").mockReturnValue({
      x: 20,
      y: 20,
      top: 20,
      right: 120,
      bottom: 100,
      left: 20,
      width: 100,
      height: 80,
      toJSON: () => ({}),
    });
    const previousElementFromPoint = Object.getOwnPropertyDescriptor(document, "elementFromPoint");
    Object.defineProperty(document, "elementFromPoint", {
      configurable: true,
      value: () => target,
    });

    try {
      fireEvent.pointerDown(source, { button: 0, pointerId: 1, clientX: 2, clientY: 2 });
      fireEvent.pointerMove(root, { pointerId: 1, clientX: 50, clientY: 25 });
      fireEvent.pointerUp(root, { pointerId: 1 });
      expect(onMoveLayer).toHaveBeenLastCalledWith("source", "target", "before");

      fireEvent.pointerDown(source, { button: 0, pointerId: 2, clientX: 2, clientY: 2 });
      fireEvent.pointerMove(root, { pointerId: 2, clientX: 50, clientY: 95 });
      fireEvent.pointerUp(root, { pointerId: 2 });
      expect(onMoveLayer).toHaveBeenLastCalledWith("source", "target", "after");

      fireEvent.pointerDown(source, { button: 2, pointerId: 3, pointerType: "mouse" });
      fireEvent.pointerMove(root, { pointerId: 3, clientX: 50, clientY: 60 });
      fireEvent.pointerUp(root, { pointerId: 3 });
      expect(onMoveLayer).toHaveBeenCalledTimes(2);

      fireEvent.pointerDown(source, { button: 0, pointerId: 4, clientX: 2, clientY: 2 });
      fireEvent.pointerMove(root, { pointerId: 5, clientX: 50, clientY: 60 });
      fireEvent.pointerMove(root, { pointerId: 4, clientX: 4, clientY: 3 });
      fireEvent.pointerUp(root, { pointerId: 5 });
      expect(onMoveLayer).toHaveBeenCalledTimes(2);
      fireEvent.pointerCancel(root, { pointerId: 4 });
      expect(root).not.toHaveAttribute("data-layer-dragging");

      fireEvent.click(getByText("Move me"));
      expect(onSelect).toHaveBeenLastCalledWith("source");
    } finally {
      if (previousElementFromPoint) {
        Object.defineProperty(document, "elementFromPoint", previousElementFromPoint);
      } else {
        Reflect.deleteProperty(document, "elementFromPoint");
      }
    }
  });
});
