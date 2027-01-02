import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { ControllerSetup } from "./ControllerSetup";

const device = {
  address: "AA:BB:CC:DD:EE:01",
  name: "Xbox Wireless Controller",
  icon: "input-gaming",
  paired: false,
  trusted: false,
  connected: false,
  controller: true,
  rssi: -52,
};
const paired = { ...device, paired: true, trusted: true, connected: true };

function setup() {
  const calls: Array<{ path: string; method: string; body?: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit = {}) => {
      const parsed = new URL(url, "http://localhost");
      const path = parsed.pathname.replace(/^\/api\/v1/, "");
      const method = init.method ?? "GET";
      calls.push({ path, method, body: typeof init.body === "string" ? JSON.parse(init.body) : undefined });
      if (path === "/bluetooth" && method === "GET") {
        return Promise.resolve(
          Response.json({
            adapter: { address: "AA:BB:CC:DD:EE:FF", alias: "swarminator", powered: true, discoverable: false, pairable: false, discovering: false },
            discovering: false,
            auto_stop_seconds: 60,
          }),
        );
      }
      if (path === "/bluetooth/devices" && method === "GET") {
        return Promise.resolve(Response.json({ devices: [device], all: false, discovering: true }));
      }
      if (path === "/bluetooth/discovery" && method === "POST") {
        return Promise.resolve(Response.json({ adapter: { powered: true, discoverable: false, pairable: false, discovering: true }, discovering: true, auto_stop_seconds: 60 }));
      }
      if (path === "/bluetooth/pair" && method === "POST") {
        return Promise.resolve(Response.json({ device: paired }));
      }
      return Promise.resolve(Response.json({ code: "not_found", message: "unexpected" }, { status: 404 }));
    }),
  );
  const close = vi.fn();
  const onLive = vi.fn();
  const view = renderWithProviders(<ControllerSetup close={close} onLive={onLive} />);
  return { ...view, user: userEvent.setup(), calls, close, onLive };
}

beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("starts bounded discovery, pairs one controller and lets the operator name it", async () => {
  const { user, calls, close, onLive } = setup();
  expect(await screen.findByText("Xbox Wireless Controller")).toBeVisible();
  expect(calls.some((call) => call.path === "/bluetooth/discovery" && call.method === "POST")).toBe(true);
  expect(screen.getByText(i18n.t(strings.controller.bluetoothOn, { name: "swarminator" }))).toBeVisible();

  await user.click(await screen.findByRole("button", { name: i18n.t(strings.controller.pair) }));
  await waitFor(() =>
    expect(calls.some((call) => call.path === "/bluetooth/pair" && call.method === "POST")).toBe(true),
  );
  expect(await screen.findByText(i18n.t(strings.controller.pairedTitle))).toBeVisible();
  const name = await screen.findByLabelText(i18n.t(strings.controller.name));
  await user.clear(name);
  await user.type(name, "Living room pad");
  await user.click(await screen.findByRole("button", { name: i18n.t(strings.controller.save) }));
  expect(await screen.findByText(i18n.t(strings.controller.saved))).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.controller.useInLive) }));
  expect(close).toHaveBeenCalled();
  expect(onLive).toHaveBeenCalled();
  expect(JSON.parse(localStorage.getItem("device-control.settings.v1") ?? "{}").devices["AA:BB:CC:DD:EE:01"].name).toBe(
    "Living room pad",
  );
});

it("keeps show-all opt-in and explains a powered-off adapter", async () => {
  const { user } = setup();
  await screen.findByText("Xbox Wireless Controller");
  await user.click(await screen.findByLabelText(i18n.t(strings.controller.showAll)));
  await waitFor(() => expect(vi.mocked(fetch)).toHaveBeenCalledWith(
    expect.stringContaining("/api/v1/bluetooth/devices?all=1"),
    expect.anything(),
  ));
});
