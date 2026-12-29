import en from "../../i18n/locales/en.json";
import { afterEach, beforeEach, describe, it, expect, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import { ThemeProvider } from "../../theme/ThemeProvider";
import { Settings } from "./index";

function mount(path: string, from = "/training/example/train") {
  return renderWithProviders(
    <MemoryRouter
      future={{ v7_startTransition: true, v7_relativeSplatPath: true }}
      initialEntries={[{ pathname: path, state: { from } }]}
    >
      <ThemeProvider>
        <Settings />
      </ThemeProvider>
    </MemoryRouter>,
    { withoutRouter: true },
  );
}
const defaults = {
  voice: "",
  situation: "",
  revision: 4,
  trainingTarget: "local",
  trainingReview: "manual",
};
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  localStorage.clear();
});
describe("Studio settings", () => {
  it("preserves the return route, device size and unrelated schedule fields", async () => {
    const fetcher = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation((input, init) => {
        const path =
          typeof input === "string"
            ? input
            : input instanceof URL
              ? input.href
              : input.url;
        if (path.endsWith("/defaults"))
          return Promise.resolve(Response.json(defaults));
        if (path.endsWith("/review/settings"))
          return Promise.resolve(
            Response.json({
              settings: {
                enabled: true,
                sessions: init?.method === "PUT" ? 3 : 1,
                notifications: true,
                maxMinutes: 70,
                minutesPerItem: 8,
              },
              status: { state: "active" },
            }),
          );
        return Promise.resolve(Response.json([]));
      });
    mount("/settings/writing");
    fireEvent.change(await screen.findByLabelText(/Draft reviews per day/), {
      target: { value: "3" },
    });
    fireEvent.change(screen.getByLabelText(/Manuscript size/), {
      target: { value: "2" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: en.studioSettings.savePreferences }),
    );
    await waitFor(() =>
      expect(localStorage.getItem("prose.manuscriptSize")).toBe("2"),
    );
    const update = fetcher.mock.calls.find(
      ([, init]) => init?.method === "PUT",
    );
    expect(JSON.parse(update?.[1]?.body as string)).toEqual({
      enabled: true,
      sessions: 3,
      notifications: true,
      maxMinutes: 70,
      minutesPerItem: 8,
    });
    fireEvent.change(screen.getByLabelText(en.studioSettings.settingsSection), {
      target: { value: "training" },
    });
    expect(
      await screen.findByText(en.studioSettings.saveDefaults),
    ).toBeVisible();
    expect(screen.getByText(/Return to training/)).toHaveAttribute(
      "href",
      "/training/example/train",
    );
  });
  it("never reuses another account’s figures on a failed refresh", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const path =
        typeof input === "string"
          ? input
          : input instanceof URL
            ? input.href
            : input.url;
      if (path.endsWith("/accounts"))
        return Promise.resolve(
          Response.json({
            accounts: [
              { id: "a", display_name: "First" },
              { id: "b", display_name: "Second" },
            ],
          }),
        );
      if (path.endsWith("=b"))
        return Promise.resolve(
          Response.json({ error: "Account unavailable" }, { status: 503 }),
        );
      return Promise.resolve(
        Response.json({
          business_account_id: "a",
          remaining: { ai_credits: 823 },
        }),
      );
    });
    mount("/settings/credits");
    await screen.findByText("823");
    fireEvent.change(screen.getByLabelText(en.studioSettings.billingAccount), {
      target: { value: "b" },
    });
    expect(screen.queryByText("823")).toBeNull();
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Account unavailable",
    );
    expect(screen.queryByText("823")).toBeNull();
  });
});

it("keeps restore unavailable when the installation rejects a reference", async () => {
  const copy = new File(["{}"], "personal.json", { type: "application/json" });
  const sent: string[] = [];
  vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
    const url = input instanceof Request ? input.url : input.toString();
    if (url.endsWith("/restore-preview") || url.endsWith("/restore")) {
      sent.push(url);
      return Promise.resolve(
        Response.json({ error: "Broken version link" }, { status: 400 }),
      );
    }
    return Promise.resolve(Response.json(defaults));
  });
  mount("/settings/backup");
  const labels = en.studioSettings;
  const picker = await screen.findByLabelText(labels.chooseAJSONBackup);
  fireEvent.change(picker, { target: { files: [copy] } });
  expect(sent).toHaveLength(0);
  fireEvent.click(screen.getByRole("button", { name: labels.reviewRestore }));
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Broken version link",
  );
  expect(
    screen.queryByRole("button", { name: labels.addCopiesToLibrary }),
  ).toBeNull();
  expect(sent).toHaveLength(1);
  expect(sent[0]).toMatch(/restore-preview$/);
});

it("opens old privacy links, preserving the writer's return route across tools", async () => {
  const c = en.studioSettings;
  vi.spyOn(globalThis, "fetch").mockResolvedValueOnce(Response.json([]));
  mount("/settings/privacy", "/work/short-story");
  expect(screen.getByRole("heading", { name: c.privacyBackup })).toBeVisible();
  fireEvent.change(screen.getByLabelText(c.settingsSection), {
    target: { value: "formats" },
  });
  await screen.findByRole("heading", { name: c.situations });
  expect(screen.getByRole("link", { name: c.backWork })).toHaveAttribute(
    "href",
    "/work/short-story",
  );
  expect(
    screen.getByRole("navigation").querySelector('[aria-current="page"]'),
  ).toHaveTextContent(c.writingSpace);
});

it.each(["/settings", "/settings/missing"])(
  "opens the writing preferences for %s without linking to an external return address",
  (route) => {
    const c = en.studioSettings;
    vi.spyOn(globalThis, "fetch").mockImplementation(() =>
      Promise.resolve(Response.json({}, { status: 503 })),
    );
    mount(route, "//outside.example");
    expect(screen.getByRole("heading", { name: c.writingSpace })).toBeVisible();
    expect(screen.queryByRole("link", { name: c.backWork })).toBeNull();
  },
);

it("distinguishes an overdrawn finite plan from unlimited and invalidates the previous grant on refresh", async () => {
  const labels = en.studioSettings;
  let refreshed = false;
  let checks = 0;
  vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
    const path =
      typeof input === "string"
        ? input
        : input instanceof URL
          ? input.href
          : input.url;
    if (path.endsWith("/accounts"))
      return Promise.resolve(
        Response.json({
          accounts: [{ id: "shared", display_name: "Team", role: "member" }],
        }),
      );
    if (path.includes("/entitlement?")) {
      checks++;
      return Promise.resolve(
        Response.json({
          business_account_id: "shared",
          minutesLimit: 831,
          expiresAt: new Date(Date.now() + 60000).toISOString(),
        }),
      );
    }
    if (path.includes("/usage?"))
      return Promise.resolve(
        Response.json({
          business_account_id: "shared",
          remaining: { ai_credits: -1 },
          limits: { ai_credits: refreshed ? -1 : 20 },
          usage: { ai_credits: null },
          wallet: { livemode: false, available: 922, on_hold: 91 },
        }),
      );
    return Promise.resolve(Response.json({}));
  });
  mount("/settings/credits");
  expect(await screen.findByText("-1")).toBeVisible();
  expect(screen.queryByText(labels.unlimited)).toBeNull();
  expect(screen.queryByText(/922/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: labels.verifyGrant }));
  expect(await screen.findByText(/831/)).toBeVisible();
  refreshed = true;
  fireEvent.click(screen.getByRole("button", { name: labels.refreshAccount }));
  expect(await screen.findByText(labels.unlimited)).toBeVisible();
  expect(screen.queryByText(/831/)).toBeNull();
  expect(checks).toBe(1);
});
