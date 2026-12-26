import { cleanup, screen } from "@testing-library/react";
import { expectNoA11yViolations } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import App from "./App";
import { renderWithProviders } from "./test-utils";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

it("offers accessible import choices on the first home visit", async () => {
  vi.stubGlobal("fetch", (input: RequestInfo | URL) => {
    const path = new URL(input instanceof Request ? input.url : input, location.href).pathname;
    if (path.endsWith("/access")) return Promise.resolve(Response.json({ mode: "personal_local", guest: false }));
    if (path.endsWith("/library/libraries")) return Promise.resolve(Response.json({ libraries: [] }));
    throw new Error("Unexpected first-run request " + path);
  });
  const { container } = renderWithProviders(<App />, { withRouter: false });
  await screen.findByRole("heading", { name: "Your photos, at home" });
  expect(screen.getByRole("main")).toContainElement(screen.getByRole("button", { name: /My phone/ }));
  await expectNoA11yViolations(container);
});

it("announces an inaccessible library and names the recovery action", async () => {
  vi.stubGlobal("fetch", () => Promise.resolve(Response.json({ message: "Locked" }, { status: 401 })));
  const { container } = renderWithProviders(<App />, { withRouter: false });
  expect(await screen.findByRole("alert")).toHaveTextContent("Locked");
  expect(screen.getByRole("button", { name: "Try again" })).toBeEnabled();
  await expectNoA11yViolations(container);
});
