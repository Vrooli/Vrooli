// [REQ:PLAN-P1-012] [REQ:PLAN-P0-006]
import { act, cleanup, screen } from "@testing-library/react";
import { initSpatialNav } from "@vrooli/iframe-bridge/spatial";
import { afterEach, describe, expect, it, vi } from "vitest";

import App from "./App";
import { Providers } from "./app/providers";
import { strings } from "./consts/strings";
import { SkySegment } from "./observatory/shell/Chrome";
import { renderWithShell } from "./observatory/testing/rig";

afterEach(cleanup);

describe("App", () => {
  it("composes the workspace gate and router inside the shared providers", () => {
    expect(App().type).toBe(Providers);
  });

  // The shell stays usable from a TV remote or gamepad with the built-in controller.
  it("changes the sky when the focused choice receives gamepad Select", () => {
    vi.useFakeTimers({ toFake: ["requestAnimationFrame", "cancelAnimationFrame"] });
    let pressed = false;
    const controller = initSpatialNav({
      isVisible: () => true,
      getGamepads: () => [{
        id: "test-controller", index: 0, connected: true, timestamp: 0, mapping: "standard", axes: [0, 0],
        vibrationActuator: { playEffect: () => Promise.resolve("complete"), reset: () => Promise.resolve("complete") },
        buttons: [{ pressed, touched: pressed, value: pressed ? 1 : 0 }],
      } satisfies Gamepad],
    });
    const view = renderWithShell(<SkySegment />, { sky: "day" });
    try {
      const night = screen.getByRole("radio", { name: strings.observatory.sky.nightTip });
      expect(night).toHaveAttribute("aria-checked", "false");
      night.focus();
      act(() => {
        window.dispatchEvent(new Event("gamepadconnected"));
        vi.advanceTimersToNextFrame();
        pressed = true;
        vi.advanceTimersToNextFrame();
      });
      expect(night).toHaveAttribute("aria-checked", "true");
      expect(document.body).toHaveClass("night");
    } finally {
      view.unmount();
      controller.dispose();
      vi.useRealTimers();
    }
  });
});
