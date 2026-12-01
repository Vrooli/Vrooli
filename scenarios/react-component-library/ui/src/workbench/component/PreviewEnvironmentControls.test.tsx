import { cleanup, fireEvent, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it } from "vitest";

import { setLocale } from "../../i18n";
import { renderWithProviders, WithEnvironment } from "../../test-utils";
import { PreviewEnvironmentControls } from "./PreviewEnvironmentControls";
import type { PreviewEnvironment } from "./previewEnvironment";

let latest: PreviewEnvironment | undefined;

function renderControls() {
  renderWithProviders(
    <WithEnvironment>
      {(environment) => {
        latest = environment.value;
        return (
          <PreviewEnvironmentControls environment={environment} autoTheme="Auto means this." />
        );
      }}
    </WithEnvironment>,
  );
}

beforeEach(async () => {
  window.localStorage.clear();
  latest = undefined;
  await setLocale("en");
});

afterEach(() => {
  cleanup();
  window.localStorage.clear();
});

describe("PreviewEnvironmentControls", () => {
  it("exposes the pressed state of theme and the targets instrument", async () => {
    const user = userEvent.setup();
    renderControls();
    const theme = screen.getByRole("group", { name: "Theme" });
    expect(within(theme).getByRole("button", { name: "Auto" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    await user.click(within(theme).getByRole("button", { name: "Dark" }));
    expect(within(theme).getByRole("button", { name: "Dark" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(latest?.theme).toBe("dark");

    const targets = screen.getByRole("button", { name: "Targets" });
    expect(targets).toHaveAttribute("aria-pressed", "true");
    await user.click(targets);
    expect(targets).toHaveAttribute("aria-pressed", "false");
    expect(latest?.targets).toBe(false);
  });

  it("selects a vision simulation and defines the SVG filters it refers to", () => {
    renderControls();
    fireEvent.change(screen.getByRole("combobox", { name: "Vision simulation" }), {
      target: { value: "protanopia" },
    });
    expect(latest?.vision).toBe("protanopia");
    for (const id of ["grayscale", "protanopia", "deuteranopia", "tritanopia"]) {
      expect(document.getElementById(`rcl-vision-${id}`)).not.toBeNull();
    }
  });

  it("keeps blur, direction and motion in the Environment menu, and resets them", async () => {
    const user = userEvent.setup();
    renderControls();
    expect(screen.queryByRole("slider", { name: /Blur/ })).not.toBeInTheDocument();

    const trigger = screen.getByRole("button", { name: "Environment" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    await user.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    fireEvent.change(screen.getByRole("slider", { name: /Blur/ }), { target: { value: "6" } });
    await user.click(
      within(screen.getByRole("group", { name: "Direction" })).getByRole("button", { name: "RTL" }),
    );
    await user.click(
      within(screen.getByRole("group", { name: "Text size" })).getByRole("button", {
        name: "150%",
      }),
    );
    await user.click(screen.getByRole("button", { name: "Freeze animation" }));
    expect(latest).toMatchObject({
      blurPx: 6,
      direction: "rtl",
      textScale: 1.5,
      reduceMotion: true,
    });
    expect(screen.getByRole("button", { name: "Freeze animation" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );

    await user.click(screen.getByRole("button", { name: "Reset environment" }));
    expect(latest).toMatchObject({
      blurPx: 0,
      direction: "ltr",
      textScale: 1,
      reduceMotion: false,
    });
    expect(screen.getByRole("button", { name: "Reset environment" })).toBeDisabled();
  });

  it("moves focus into the panel on open, and closes when Tab leaves it", async () => {
    const user = userEvent.setup();
    renderControls();
    const trigger = screen.getByRole("button", { name: "Environment" });
    expect(trigger).not.toHaveAttribute("aria-haspopup");
    await user.click(trigger);
    const panel = screen.getByRole("group", { name: "Environment" });
    expect(trigger).toHaveAttribute("aria-controls", panel.id);
    expect(panel).toContainElement(document.activeElement as HTMLElement);
    expect(panel).toHaveTextContent("Auto means this.");

    await user.tab({ shift: true });
    await user.tab({ shift: true });
    expect(screen.queryByRole("group", { name: "Environment" })).not.toBeInTheDocument();
  });

  it("closes the menu on Escape and returns focus to its trigger", async () => {
    const user = userEvent.setup();
    renderControls();
    const trigger = screen.getByRole("button", { name: "Environment" });
    await user.click(trigger);
    await user.keyboard("{Escape}");
    expect(screen.queryByRole("slider", { name: /Blur/ })).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it("closes the menu when the pointer goes elsewhere", async () => {
    const user = userEvent.setup();
    renderControls();
    await user.click(screen.getByRole("button", { name: "Environment" }));
    await user.click(document.body);
    expect(screen.queryByRole("slider", { name: /Blur/ })).not.toBeInTheDocument();
  });

  it("slides the panel back on screen when the trigger sits where it would hang off the edge", async () => {
    const user = userEvent.setup();
    const offLeft = { left: -99, right: 200, top: 0, bottom: 0, width: 299, height: 0 } as DOMRect;
    // The panel is an HTMLElement: patch the nearest prototype, which wins over
    // a patch another test file left on Element.prototype in this shared thread.
    const original = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      "getBoundingClientRect",
    );
    Object.defineProperty(HTMLElement.prototype, "getBoundingClientRect", {
      configurable: true,
      value(this: Element) {
        return this.classList.contains("pe-panel") ? offLeft : ({} as DOMRect);
      },
    });
    try {
      renderControls();
      await user.click(screen.getByRole("button", { name: "Environment" }));
      const panel = screen.getByRole("group", { name: "Environment" });
      expect(panel.style.translate).toBe("107px");
    } finally {
      if (original) Object.defineProperty(HTMLElement.prototype, "getBoundingClientRect", original);
      else Reflect.deleteProperty(HTMLElement.prototype, "getBoundingClientRect");
    }
  });
});
