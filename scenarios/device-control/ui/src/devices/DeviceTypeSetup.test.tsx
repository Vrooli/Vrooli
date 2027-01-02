import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { DeviceTypeSetup } from "./DeviceTypeSetup";

beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("collects a device description and reviewed grant, then navigates to the setup task", async () => {
  const calls: Array<{ path: string; method: string; body?: unknown }> = [];
  vi.stubGlobal(
    "fetch",
    vi.fn((url: string, init: RequestInit = {}) => {
      const path = new URL(url, "http://localhost").pathname.replace(/^\/api\/v1/, "");
      const method = init.method ?? "GET";
      const body = typeof init.body === "string" ? JSON.parse(init.body) : undefined;
      calls.push({ path, method, body });
      if (path === "/device-types/setup" && method === "POST") {
        return Promise.resolve(
          Response.json({
            task: {
              id: "setup-1", name: "Pixel speaker", maker: "Divoom", status: "running",
              phases: [], created_at: new Date().toISOString(), updated_at: new Date().toISOString(),
            },
          }, { status: 201 }),
        );
      }
      return Promise.resolve(Response.json({ code: "not_found", message: "unexpected" }, { status: 404 }));
    }),
  );
  const user = userEvent.setup();
  const close = vi.fn();
  renderWithProviders(
    <MemoryRouter initialEntries={["/"]} future={{ v7_startTransition: true, v7_relativeSplatPath: true }}>
      <Routes>
        <Route path="/" element={<DeviceTypeSetup close={close} />} />
        <Route path="/sessions" element={<div>{i18n.t(strings.pages.sessions.title)}</div>} />
      </Routes>
    </MemoryRouter>,
    { withoutRouter: true },
  );
  await user.type(screen.getByLabelText(i18n.t(strings.setup.name)), "Pixel speaker");
  await user.type(screen.getByLabelText(i18n.t(strings.setup.maker)), "Divoom");
  await user.click(screen.getByRole("button", { name: i18n.t(strings.setup.reviewAccess) }));
  const never = await screen.findByLabelText(i18n.t(strings.setup.physical.never));
  await user.click(never);
  await user.click(screen.getByRole("button", { name: i18n.t(strings.setup.approve) }));
  await waitFor(() => expect(calls.some((call) => call.path === "/device-types/setup" && call.method === "POST")).toBe(true));
  const post = calls.find((call) => call.path === "/device-types/setup" && call.method === "POST");
  expect((post?.body as { name: string }).name).toBe("Pixel speaker");
  expect((post?.body as { grants: { physical_policy: string; investigation: boolean } }).grants).toMatchObject({
    physical_policy: "never",
    investigation: true,
  });
  expect(await screen.findByText(i18n.t(strings.pages.sessions.title))).toBeVisible();
  expect(close).toHaveBeenCalled();
});
