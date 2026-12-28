import { afterEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { DeviceCheckPage, DeviceChecks } from "./DeviceCheck";
import { request } from "./shops";

vi.mock("./shops", () => ({ request: vi.fn() }));
const scope = { app: "notes", shop: "play", profile: "profile-2" };
const check = {
  ...scope,
  id: "check-5",
  can_report: false,
  version: "2",
  digest: "a".repeat(64),
  channel: "play_test",
  created_at: "2026-12-26T12:00:00Z",
};
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
  window.history.replaceState(null, "", "/");
});
function visit() {
  renderWithProviders(
    <DeviceCheckPage id={check.id} scope={scope} name="Notes" back={vi.fn()} />,
  );
}
it("shares only the scoped check link, never a token, fragment or build details", async () => {
  window.history.replaceState(null, "", "/workspace/?token=private#draft");
  vi.mocked(request).mockResolvedValueOnce([check]);
  visit();
  const link = await screen.findByRole("link", { name: "View check" });
  expect(link.getAttribute("href")).toBe(
    location.origin +
      "/workspace/?page=device-check&app=notes&shop=play&profile=profile-2&check=check-5",
  );
  expect(
    screen.queryByRole("button", { name: "Save my observations" }),
  ).toBeNull();
});
it("does not present a report form for an unrelated profile", async () => {
  vi.mocked(request).mockResolvedValueOnce([
    { ...check, profile: "other", can_report: true },
  ]);
  visit();
  expect(await screen.findByText(/This check is unavailable/)).toBeVisible();
  expect(screen.queryByLabelText("Your display name")).toBeNull();
});
it("preserves an untested update and a failed launch in the named report", async () => {
  const answers = {
    name: "Rosa",
    system: "Android 15",
    install: "passed",
    launch: "failed",
    access: "unchecked",
    update: "unchecked",
    retained: "unchecked",
    previous_version: "",
  };
  vi.mocked(request)
    .mockResolvedValueOnce([{ ...check, can_report: true }])
    .mockResolvedValueOnce({
      ...check,
      report: { ...answers, reported_at: check.created_at },
    });
  visit();
  fireEvent.change(await screen.findByLabelText("Your display name"), {
    target: { value: answers.name },
  });
  fireEvent.change(screen.getByLabelText("Phone OS version"), {
    target: { value: answers.system },
  });
  fireEvent.change(screen.getByLabelText(/Installed from/), {
    target: { value: "passed" },
  });
  fireEvent.change(screen.getByLabelText(/Opened the app/), {
    target: { value: "failed" },
  });
  expect(screen.queryByLabelText(/Version before/)).toBeNull();
  fireEvent.click(screen.getByText("Save my observations"));
  expect(await screen.findByText("Checked by Rosa")).toBeVisible();
  expect(screen.getByText("Failed")).toBeVisible();
  expect(request).toHaveBeenLastCalledWith("shopper/device-checks/report", {
    ...scope,
    id: check.id,
    ...answers,
  });
  expect(screen.queryByText("Save my observations")).toBeNull();
});
it("loads Google Play checks only on demand and scopes creation to the profile", async () => {
  vi.mocked(request).mockResolvedValueOnce([]).mockResolvedValueOnce(check);
  renderWithProviders(
    <DeviceChecks {...scope} version="2" digest={"sha256:" + check.digest} />,
  );
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText("Check on an Android phone"));
  const create = await screen.findByText("Create check link");
  await waitFor(() => expect(create).toBeEnabled());
  expect(screen.queryByText("TestFlight")).toBeNull();
  fireEvent.click(create);
  expect(await screen.findByText("View check")).toBeVisible();
  expect(request).toHaveBeenLastCalledWith("shopper/device-checks", {
    ...scope,
    version: "2",
    digest: check.digest,
    channel: "play_test",
  });
});

it("requires the imported archive before sharing a Mac build", async () => {
  vi.mocked(request).mockResolvedValueOnce([]);
  renderWithProviders(<DeviceChecks {...scope} shop="mac" />);
  fireEvent.click(screen.getByText("Check on a Mac"));
  expect(
    await screen.findByText(/Import a completed desktop package/),
  ).toBeVisible();
  expect(screen.queryByText("Create check link")).toBeNull();
});
it("pins the Windows check to the imported MSIX and Store channel", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce([])
    .mockResolvedValueOnce({
      ...check,
      shop: "win",
      channel: "microsoft_store",
    });
  renderWithProviders(
    <DeviceChecks {...scope} shop="win" version="2" digest={check.digest} />,
  );
  fireEvent.click(screen.getByText("Check on a Windows PC"));
  expect(await screen.findByLabelText("Build version")).toHaveAttribute(
    "readonly",
  );
  expect(screen.getByLabelText("Build SHA-256")).toHaveAttribute("readonly");
  const create = screen.getByText("Create check link");
  await waitFor(() => expect(create).toBeEnabled());
  fireEvent.click(create);
  expect(await screen.findByText("View check")).toBeVisible();
  expect(request).toHaveBeenLastCalledWith("shopper/device-checks", {
    ...scope,
    shop: "win",
    version: "2",
    digest: check.digest,
    channel: "microsoft_store",
  });
});

it.each([true, false])(
  "checks the latest MSIX for the exact reported Windows version before offering a link (matching %s)",
  async (matching) => {
    const old = {
      ...check,
      version: "2.0.0",
      shop: "win",
      channel: "microsoft_store",
    };
    vi.mocked(request).mockImplementation(async (path) =>
      path.startsWith("shops/win/packages")
        ? {
            ...old,
            status: "local_only",
            sha256: matching ? old.digest : "b".repeat(64),
          }
        : [old],
    );
    renderWithProviders(
      <DeviceChecks
        {...scope}
        shop="win"
        publicRelease
        version={old.version}
        digest={old.digest}
      />,
    );
    fireEvent.click(screen.getByText("Check on a Windows PC"));
    expect(await screen.findByText("View check")).toBeVisible();
    expect(request).toHaveBeenCalledWith(
      "shops/win/packages?app=notes&version=2.0.0",
    );
    if (matching) {
      expect(await screen.findByText("Create check link")).toBeEnabled();
      expect(screen.getByLabelText("Build SHA-256")).toHaveValue(old.digest);
    } else {
      expect(await screen.findByText(/latest MSIX for 2.0.0/)).toBeVisible();
      expect(screen.queryByText("Create check link")).toBeNull();
    }
  },
);

it("groups repeated failures by build, source and update path with links to the original reports", async () => {
  const report = {
    name: "Rosa",
    system: "Android 15",
    launch: "failed",
    update: "failed",
    previous_version: "1",
  };
  const first = { ...check, report };
  vi.mocked(request).mockResolvedValueOnce([
    first,
    { ...first, id: "second", report: { ...report, previous_version: "1.1" } },
    { ...first, id: "rebuild", digest: "b".repeat(64) },
    { ...first, id: "store", channel: "google_play" },
    { ...first, id: "other", version: "3" },
    { ...check, id: "waiting" },
  ]);
  renderWithProviders(<DeviceChecks {...scope} />);
  fireEvent.click(screen.getByText("Check on an Android phone"));
  const group = await screen.findByText(/App didn’t open · 2 reports/);
  fireEvent.click(group);
  expect(screen.queryByText(/Update failed/)).toBeNull();
  expect(
    screen
      .getByRole("link", { name: /Rosa · Android 15 · from 1.1/ })
      .getAttribute("href"),
  ).toContain("check=second");
});

it("shows how the new build did on the original failed steps, including anything skipped", async () => {
  const report = {
    name: "Jo",
    system: "Android 15",
    launch: "failed",
    install: "passed",
    access: "failed",
  };
  vi.mocked(request)
    .mockResolvedValueOnce([
      {
        ...check,
        recheck_of: "original",
        report: { ...report, launch: "passed", access: "unchecked" },
      },
    ])
    .mockResolvedValueOnce([
      { ...check, id: "original", version: "1", report },
    ]);
  visit();
  expect(await screen.findByText("Failed → Worked")).toBeVisible();
  expect(screen.getByText("Failed → Not checked")).toBeVisible();
  expect(
    screen.getByRole("link", { name: /Original report/ }).getAttribute("href"),
  ).toContain("check=original");
});
