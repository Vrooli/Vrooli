import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";

import type { DeviceUnlock, Surface } from "../api/surfaces";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { Cover } from "../devices/Cover";
import { availability } from "../devices/identity";
import { renderWithProviders } from "../test-utils";
import { LockScreen } from "./LockScreen";
import { extend } from "./pattern";

const phone = (over: Partial<Surface> = {}): Surface => ({
  id: "android-phone",
  kind: "device",
  name: "Phone",
  availability: "ready",
  driver: "idle",
  capabilities: ["history"],
  screen_state: "off",
  lock_state: "locked",
  device: { kind: "physical", strategy_id: "android-adb", transport_kind: "adb" } as Surface["device"],
  ...over,
});
const open = phone({ screen_state: "on", lock_state: "unlocked", capabilities: ["frame", "input"] });
const methods: DeviceUnlock["methods"] = [
  { id: "swipe", secret: "none" },
  { id: "pin", secret: "digits", min_length: 4, max_length: 16 },
  { id: "password", secret: "text", min_length: 4, max_length: 16 },
  { id: "pattern", secret: "pattern", min_length: 4, max_length: 9 },
];

// A stand-in API for one phone. `needs` is the code its lock screen takes.
function api(needs?: { method: string; secret: string }) {
  const calls: string[] = [];
  let saved: { method: string; secret: string } | undefined;
  const refuse = (code: string) => Response.json({ code, message: code }, { status: 409 });
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit = {}) => {
      const path = new URL(url, "http://localhost").pathname.replace("/api/v1/surfaces/android-phone", "");
      const method = init.method ?? "GET";
      calls.push(`${method} ${path}${typeof init.body === "string" ? " " + init.body : ""}`);
      if (path === "/unlock" && method === "POST") saved = JSON.parse(init.body as string) as typeof saved;
      if (path === "/unlock") return Promise.resolve(Response.json({ method: saved?.method ?? "swipe", methods }));
      if (path === "/ready") {
        if (!needs) return Promise.resolve(Response.json(open));
        if (!saved) return Promise.resolve(refuse("unlock_required"));
        return Promise.resolve(
          saved.method === needs.method && saved.secret === needs.secret ? Response.json(open) : refuse("unlock_rejected"),
        );
      }
      return Promise.resolve(Response.json(phone({ can_prepare: true })));
    }),
  );
  return calls;
}

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

// [REQ:DVC-P0-034]
describe("a connected device that is asleep or locked", () => {
  it("says why there is no picture instead of reading as remote only", () => {
    expect(availability(phone())).toBe(strings.inventory.locked);
    expect(availability(phone({ lock_state: "unlocked" }))).toBe(strings.inventory.asleep);
    expect(availability(phone({ lock_state: "unlocked", screen_state: "on" }))).toBe(strings.inventory.remote);
  });

  it("puts its state and the unlock button on the screen of the drawn device", async () => {
    const calls = api();
    const { container } = renderWithProviders(
      <Cover kind="device" id="android-phone">
        <LockScreen surface={phone({ can_prepare: true })} />
      </Cover>,
    );
    const button = screen.getByTestId(selectors.pages.wake);
    expect(button.closest(".phone-illustration")).toBeTruthy();
    expect(button.closest("[aria-hidden=true]")).toBeNull();
    expect(container.querySelector(".artwork")?.getAttribute("aria-hidden")).not.toBe("true");
    expect(screen.getByRole("status").textContent).toBe(strings.inventory.locked);
    expect(button.textContent).toBe(strings.live.unlock);
    await userEvent.click(button);
    await waitFor(() => expect(calls).toContain("POST /ready"));
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("offers to wake a screen that is only asleep, with no unlock method to set on a TV", () => {
    renderWithProviders(
      <LockScreen surface={phone({ kind: "tv", lock_state: "unlocked", can_prepare: true, device: undefined })} />,
    );
    expect(screen.getByRole("status").textContent).toBe(strings.inventory.asleep);
    expect(screen.getByTestId(selectors.pages.wake).textContent).toBe(strings.live.wake);
    expect(screen.queryByTestId(selectors.pages.unlockMethod)).toBeNull();
  });

  it("offers no button it cannot honor, and stays out of the way otherwise", () => {
    const { unmount } = renderWithProviders(<LockScreen surface={phone()} />);
    expect(screen.queryByTestId(selectors.pages.wake)).toBeNull();
    expect(screen.getByText(strings.live.unlockHint)).toBeTruthy();
    unmount();
    for (const surface of [open, phone({ availability: "offline" }), phone({ driver: "agent", can_prepare: true })]) {
      const view = renderWithProviders(<LockScreen surface={surface} />);
      expect(screen.queryByRole("status")).toBeNull();
      view.unmount();
    }
  });
});

// [REQ:DVC-P0-035]
describe("choosing how a device unlocks", () => {
  it("asks for the method when a swipe does not open it, then saves and unlocks in one step", async () => {
    const calls = api({ method: "pin", secret: "2580" });
    renderWithProviders(<LockScreen surface={phone({ can_prepare: true })} />);
    await userEvent.click(screen.getByTestId(selectors.pages.wake));
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).toContain(strings.unlock.required);
    expect(screen.queryByRole("alert")).toBeNull();
    // Every method the API lists is offered, and swipe needs no code.
    expect(screen.getAllByRole("radio")).toHaveLength(methods.length);
    const save = screen.getByTestId(selectors.pages.unlockSave);
    expect(save.textContent).toBe(strings.unlock.saveUnlock);
    await userEvent.click(screen.getByRole("radio", { name: new RegExp(strings.unlock.methods.pin.name) }));
    expect(save).toHaveProperty("disabled", true);
    const code = dialog.querySelector<HTMLInputElement>("input.unlock-code")!;
    expect(code.type).toBe("password");
    await userEvent.type(code, "25a80");
    expect(code.value).toBe("2580");
    await userEvent.click(save);
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    const saved = calls.indexOf('POST /unlock {"method":"pin","secret":"2580"}');
    expect(saved).toBeGreaterThan(0);
    expect(calls.indexOf("POST /ready", saved)).toBe(saved + 1);
  });

  it("says when the device refused the saved code and keeps the form open and empty", async () => {
    api({ method: "password", secret: "open sesame" });
    renderWithProviders(<LockScreen surface={phone({ can_prepare: true })} />);
    await userEvent.click(screen.getByTestId(selectors.pages.unlockMethod));
    const dialog = await screen.findByRole("dialog");
    expect(dialog.textContent).toContain(strings.unlock.intro);
    await userEvent.click(await screen.findByRole("radio", { name: new RegExp(strings.unlock.methods.password.name) }));
    const code = dialog.querySelector<HTMLInputElement>("input.unlock-code")!;
    await userEvent.type(code, "wrong one");
    await userEvent.click(screen.getByTestId(selectors.pages.unlockSave));
    expect((await screen.findByRole("alert")).textContent).toContain(strings.unlock.rejected);
    expect(code.value).toBe("");
    await userEvent.type(code, "open sesame");
    await userEvent.click(screen.getByTestId(selectors.pages.unlockSave));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });

  it("takes a pattern drawn with the keyboard or one stroke, filling in a dot the stroke crosses", async () => {
    const calls = api({ method: "pattern", secret: "12369" });
    expect(extend("1", 3)).toBe("123");
    expect(extend("12", 3)).toBe("123");
    expect(extend("1", 9)).toBe("159");
    expect(extend("1", 6)).toBe("16");
    expect(extend("123", 2)).toBe("123");
    renderWithProviders(<LockScreen surface={phone({ can_prepare: true })} />);
    await userEvent.click(screen.getByTestId(selectors.pages.unlockMethod));
    await userEvent.click(await screen.findByRole("radio", { name: new RegExp(strings.unlock.methods.pattern.name) }));
    const save = screen.getByTestId(selectors.pages.unlockSave);
    for (const dot of [1, 3, 9]) {
      expect(save).toHaveProperty("disabled", true);
      fireEvent.click(document.querySelector(`[data-dot="${String(dot)}"]`)!, { detail: 0 });
    }
    expect(screen.getAllByRole("button", { pressed: true })).toHaveLength(5);
    await userEvent.click(save);
    await waitFor(() => expect(calls).toContain('POST /unlock {"method":"pattern","secret":"12369"}'));
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
  });
});
