import { act, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { readStoredSettings } from "../features/settings/useSettings";
import { setLocale } from "../i18n";
import { SettingsPage } from "./SettingsPage";
import type { OwnerSettings } from "./data";

vi.mock("../api/license", () => ({ useLicense: () => ({ data: { enabled: false } }) }));
const settings: OwnerSettings = { adult: false, away: "ask", sell: false, monthly_usd: 0, apps: {} };
const saved: OwnerSettings[] = [];
beforeEach(() => {
  vi.stubGlobal(
    "fetch",
    vi.fn((_url: string, init: RequestInit) => {
      if (init.method === "PUT" && typeof init.body === "string") saved.push(JSON.parse(init.body) as OwnerSettings);
      return Promise.resolve(Response.json(saved.at(-1) ?? settings));
    }),
  );
});
afterEach(async () => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  saved.length = 0;
  await act(async () => {
    await setLocale("en");
  });
  localStorage.clear();
});

it("keeps sensitive changes behind confirmation and persists independent settings", async () => {
  vi.mocked(fetch).mockResolvedValueOnce(new Response("Offline", { status: 503 }));
  const { click, user } = page(<SettingsPage />, "/settings", { libraryId: "" });
  await click(/^Try again$/);
  await click(/^On$/);
  await click(/^Close$/);
  expect(saved).toHaveLength(0);
  await click(/^On$/);
  await click(/I am an adult/);
  await screen.findByText(/^On\. Other apps/);
  expect(saved.at(-1)).toEqual({ ...settings, adult: true });
  await click(/^Off$/);
  await screen.findByText(/^Off\. Only/);
  await user.click(within(screen.getByRole("group", { name: /I sell/ })).getByRole("button", { name: /Yes/ }));
  await screen.findByText(/^The rules check whether/);
  await user.click(
    within(screen.getByRole("group", { name: /Send a photo/ })).getByRole("button", { name: /Never/ }),
  );
  await waitFor(() => expect(saved.at(-1)).toEqual({ ...settings, sell: true, away: "no" }));
  expect(screen.getByRole("link", { name: /See every rule/ })).toHaveAttribute("href", "/rules");
});

it("edits an app, prevents accidental replacement and removes only that profile", async () => {
  const { click, user } = page(<SettingsPage />, "/settings", { libraryId: "" });
  await click(/^Add an app$/);
  expect(screen.getByRole("button", { name: /Apply/ })).toBeDisabled();
  await user.type(screen.getByRole("textbox"), " cups ");
  await click(/^Apply$/);
  await screen.findByText(/^Personal use$/);
  await click(/^Add an app$/);
  await user.type(screen.getByRole("textbox"), "cups");
  expect(screen.getByRole("button", { name: /Apply/ })).toBeDisabled();
  await click(/^Close$/);
  await click(/^What it may do$/);
  const dialog = screen.getByRole("dialog");
  expect(within(dialog).getByRole("link")).toHaveAttribute("href", "/rules?app=cups");
  for (const toggle of within(dialog).getAllByRole("switch")) await user.click(toggle);
  await click(/^Apply$/);
  await screen.findByText(/Selling · Publishing · Hosting · Adult pictures/);
  expect(saved.at(-1)?.apps).toEqual({ cups: { adult: true, public: true, host: true, sell: true } });
  await click(/^What it may do$/);
  await click(/^Remove profile$/);
  await waitFor(() => expect(screen.queryByText(/^cups$/)).toBeNull());
  expect(saved.at(-1)).toEqual(settings);
});

it("shares display preferences with the app and delegates Guest entry and phone imports", async () => {
  const { click, user, workspace } = page(<SettingsPage />, "/settings", { libraryId: "" });
  await click(/Start Guest/);
  await click(/Bring in photos/);
  await user.click(screen.getByRole("switch", { name: /Expert names/ }));
  expect(workspace.setExpert).toHaveBeenCalledWith(true);
  expect(workspace.changeGuest).toHaveBeenCalledOnce();
  expect(workspace.bringIn).toHaveBeenCalledOnce();
  for (const name of [/^Night$/, /^Larger$/, /^Always$/, /^Right to left$/, /^Left$/]) await click(name);
  expect(screen.getByRole("button", { name: /Night/ })).toHaveAttribute("aria-pressed", "true");
  expect(readStoredSettings()).toMatchObject({
    fontScale: "xlarge",
    reducedMotion: "always",
    textDirection: "rtl",
    handedness: "left",
  });
  await click(/日本語/);
  expect(document.documentElement.dir).toBe("rtl");
  expect(saved).toHaveLength(0);
});
