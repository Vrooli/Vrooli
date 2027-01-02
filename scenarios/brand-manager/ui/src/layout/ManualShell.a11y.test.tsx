import { it, expect } from "vitest";
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { ManualShell } from "./ManualShell";
import { selectors } from "../consts/selectors";

it("exposes both navigation landmarks, the active destination and its activity count", async () => {
  const root = document.createElement("div");
  document.body.append(root);
  const update = ManualShell(root);
  try {
    update("library", 0, () => '<svg aria-hidden="true"></svg>');
    expect(root.querySelectorAll("[aria-current=page]")).toHaveLength(2);
    const button = root.querySelector<HTMLButtonElement>(
      '[data-a="go:activity"]',
    );
    button?.focus();
    update("result", 3, () => "");
    expect(document.activeElement).toBe(button);
    expect(button?.textContent).toBe("Activity3");
    expect(
      root.querySelectorAll('[data-a="go:checks"][aria-current=page]'),
    ).toHaveLength(2);
    expect(selectors.app.main).toBeDefined();
    await expectNoA11yViolations(root);
    update("settings", 0, () => "");
    expect(
      root.querySelectorAll('[data-a="go:settings"][aria-current=page]'),
    ).toHaveLength(2);
    update("new", 0, () => "");
    expect(root.querySelector(".bot [aria-current=page]")?.textContent).toBe(
      "New",
    );
  } finally {
    root.remove();
  }
});
