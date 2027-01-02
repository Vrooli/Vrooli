import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { request } from "./shops";
import { operatorApi } from "../api/operator";
import { DesktopInstaller } from "./DesktopInstaller";

vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../api/operator", () => ({
  operatorApi: {
    releases: vi.fn(),
    lpbsConfig: vi.fn(),
    saveLpbsConfig: vi.fn(),
  },
}));
afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.resetAllMocks();
});

function show(app = "web-console") {
  const icon = vi.fn();
  renderWithProviders(
    <DesktopInstaller
      app={app}
      candidate={
        app === "landing-page-business-suite"
          ? { format: "appimage" }
          : undefined
      }
      profile="my build"
      shop="website"
      canBuild
      icon={icon}
    />,
  );
  return icon;
}
const result = {
  state: "completed",
  id: "run-1",
  file: "Aquila.AppImage",
  target: "linux-amd64",
  sha256: "a".repeat(64),
  bytes: 1048576,
};
it("starts one private Linux build, follows the builder and downloads only that job", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ state: "none" })
    .mockResolvedValueOnce({ state: "working" })
    .mockResolvedValueOnce({
      state: "running",
      id: "run-1",
      stages: [{ id: "bundle", state: "running" }],
    })
    .mockResolvedValueOnce(result);
  show();
  fireEvent.click(
    await screen.findByRole("button", { name: "Build installer" }),
  );
  await screen.findByRole("heading", {
    name: /Packing the app and services/,
  });
  expect(screen.queryByRole("button", { name: "Build installer" })).toBeNull();
  expect(request).toHaveBeenCalledWith("shops/website/pack", {
    app: "web-console",
    profile: "my build",
    platform: "linux",
    key: expect.any(String) as unknown,
  });
  fireEvent.click(screen.getByRole("button", { name: "Check again" }));
  const link = await screen.findByRole("link", { name: "Download" });
  expect(link).toHaveAttribute("download", result.file);
  const url = new URL((link as HTMLAnchorElement).href);
  expect(url.searchParams.get("sha256")).toEqual(result.sha256);
  expect(url.searchParams.get("download")).toBe(result.id);
  expect(
    screen.getByRole("link", { name: "Release readiness" }),
  ).toHaveAttribute("href", "?page=checks&app=web-console&profile=my+build");
});
it("keeps a rejected rebuild visible after checking the previous installer again", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(result)
    .mockRejectedValueOnce(new Error("Builder offline"))
    .mockResolvedValue(result);
  show();
  fireEvent.click(await screen.findByRole("button", { name: "Build again" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Builder offline");
  fireEvent.click(screen.getByRole("button", { name: "Check again" }));
  await waitFor(() => expect(request).toHaveBeenCalledTimes(4));
  expect(
    await screen.findByRole("button", { name: "Check again" }),
  ).toBeEnabled();
  expect(screen.getByRole("alert")).toHaveTextContent("Builder offline");
  expect(
    screen.getByRole("heading", { name: "Build not confirmed" }),
  ).toBeVisible();
  expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
  const old = screen.getByRole<HTMLAnchorElement>("link", {
    name: "Download previous installer",
  });
  const url = new URL(old.href);
  expect(url.searchParams.get("download")).toBe(result.id);
  expect(url.searchParams.get("sha256")).toBe(result.sha256);
});
it("recovers a lost rebuild reply when the builder reports a new job", async () => {
  const replacement = { ...result, id: "run-2", sha256: "b".repeat(64) };
  vi.mocked(request)
    .mockResolvedValueOnce(result)
    .mockRejectedValueOnce(new Error("Reply lost"))
    .mockResolvedValueOnce({ state: "running", id: replacement.id })
    .mockResolvedValueOnce(replacement);
  show();
  fireEvent.click(await screen.findByRole("button", { name: "Build again" }));
  await screen.findByRole("heading", { name: "Making your installer" });
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.queryByRole("link", { name: /download/i })).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Check again" }));
  const link = await screen.findByRole<HTMLAnchorElement>("link", {
    name: "Download",
  });
  const url = new URL(link.href);
  expect(url.searchParams.get("download")).toBe(replacement.id);
  expect(url.searchParams.get("sha256")).toBe(replacement.sha256);
  expect(screen.queryByRole("alert")).toBeNull();
  expect(request).toHaveBeenCalledTimes(4);
});
it.each(["refused", "not_sure"])(
  "labels the previous installer after a %s receipt until the job changes",
  async (state) => {
    vi.mocked(request)
      .mockResolvedValueOnce(result)
      .mockResolvedValueOnce({ state, message: "Check the builder." })
      .mockResolvedValueOnce(result)
      .mockResolvedValueOnce({ state: "running", id: "run-2" });
    show();
    fireEvent.click(await screen.findByRole("button", { name: "Build again" }));
    await screen.findByRole("link", { name: "Download previous installer" });
    expect(screen.getByRole("alert")).toHaveTextContent("Check the builder.");
    expect(screen.queryByText("Your installer is ready")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    await screen.findByRole("heading", { name: "Making your installer" });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(screen.queryByRole("link", { name: /download/i })).toBeNull();
  },
);
it("does not offer a duplicate build while the accepted job is missing from history", async () => {
  vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
  vi.mocked(request)
    .mockResolvedValueOnce(result)
    .mockResolvedValueOnce({ state: "working" })
    .mockResolvedValueOnce(result)
    .mockResolvedValueOnce({ state: "running", id: "run-2" });
  show();
  fireEvent.click(await screen.findByRole("button", { name: "Build again" }));
  await screen.findByRole("heading", { name: "Waiting for the builder" });
  expect(screen.getByRole("status")).toHaveTextContent("Request accepted");
  expect(screen.queryByRole("button", { name: "Build again" })).toBeNull();
  expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
  await vi.advanceTimersByTimeAsync(3000);
  await screen.findByRole("heading", { name: "Making your installer" });
  expect(screen.queryByRole("link", { name: /download/i })).toBeNull();
  expect(request).toHaveBeenCalledTimes(4);
});
it("distinguishes failures, pending checks and skipped services", async () => {
  vi.mocked(request).mockResolvedValue({
    ...result,
    unavailable: ["agent-manager--api"],
    starting: ["device-control--api"],
    deferred: ["resource:cloudflared"],
  });
  show();
  await screen.findByRole("link", { name: "Download" });
  expect(screen.getByText(/Optional services unavailable/)).toHaveTextContent(
    "Agent Manager",
  );
  expect(screen.getByText(/Still starting when/)).toHaveTextContent(
    "Device Control",
  );
  expect(screen.getByText(/Skipped at startup/)).toHaveTextContent(
    "Phone Access",
  );
});
it("does not treat a missing digest or a failed lookup as a fresh profile", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ ...result, sha256: "" })
    .mockRejectedValueOnce(new Error("Builder offline"));
  show();
  expect(await screen.findByRole("alert")).toHaveTextContent("incomplete");
  fireEvent.click(screen.getByRole("button", { name: "Check again" }));
  await screen.findByText("Builder offline");
  expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
  expect(screen.queryByRole("button", { name: /build/i })).toBeNull();
});
it("restores a failed job with its repair and an explicit retry", async () => {
  vi.mocked(request).mockResolvedValue({
    state: "failed",
    id: "run-2",
    issue: "icon",
    remedy: "Choose an icon.",
  });
  const icon = show();
  fireEvent.click(await screen.findByRole("button", { name: "Edit icon" }));
  expect(icon).toHaveBeenCalledOnce();
  expect(
    screen.getByRole("button", { name: "Start a new build" }),
  ).toBeVisible();
  expect(screen.getByRole("alert")).toHaveTextContent("Choose an icon.");
  expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
});
it("checks a first website, rejects credential-bearing addresses and saves without publishing", async () => {
  vi.mocked(request).mockResolvedValue({ state: "none" });
  const empty = { profile_id: "my build", default_channel: "stable" };
  const history = {
    releases: [
      {
        id: "release/1",
        profile_id: "my build",
        status: "published",
        release_version: "1.2.3",
        channel: "stable",
        destination_revision: { kind: "lpbs", destination_id: "landing-site" },
      },
    ],
  };
  vi.mocked(operatorApi.releases).mockResolvedValue(history);
  vi.mocked(operatorApi.lpbsConfig).mockResolvedValue(empty);
  vi.mocked(operatorApi.saveLpbsConfig).mockImplementation(
    async (_, config) => ({ ...empty, ...(config as object) }),
  );
  show("landing-page-business-suite");
  fireEvent.click(await screen.findByText("Website for releases"));
  const domain = await screen.findByLabelText("Public website");
  fireEvent.change(domain, { target: { value: "https://x@y.test" } });
  fireEvent.change(screen.getByLabelText("Remote profile name"), {
    target: { value: "landing-site" },
  });
  fireEvent.click(screen.getByRole("button", { name: "Save website" }));
  expect(screen.getByRole("alert")).toHaveTextContent("HTTPS");
  expect(operatorApi.saveLpbsConfig).not.toHaveBeenCalled();
  fireEvent.change(domain, { target: { value: "example.com" } });
  fireEvent.click(screen.getByRole("button", { name: "Save website" }));
  await waitFor(() =>
    expect(operatorApi.saveLpbsConfig).toHaveBeenCalledWith("my build", {
      lpbs_domain: "https://example.com",
      lpbs_remote_profile: "landing-site",
      lpbs_app_key: "landing-page-business-suite",
      default_channel: "stable",
      update_url: "",
    }),
  );
  expect(
    await screen.findByRole("link", { name: "Prepare an update from 1.2.3" }),
  ).toHaveAttribute("href", "/releases/release%2F1?prepare=1");
  expect(screen.getByRole("status")).toHaveTextContent("Saved.");
  expect(request).toHaveBeenCalledOnce();
});

it("keeps a Windows private installer and its digest on the selected platform", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce({ state: "none" })
    .mockResolvedValueOnce({ state: "working" })
    .mockResolvedValue({
      ...result,
      target: "windows-amd64",
      file: "Field Notes Setup.exe",
    });
  renderWithProviders(
    <DesktopInstaller
      app="field-notes"
      profile="notes-win"
      shop="website"
      platform="windows"
      candidate={{ platform: "windows", format: "nsis", target_id: "win-x64" }}
      canBuild
      icon={vi.fn()}
    />,
  );
  expect(await screen.findByText(/unsigned Windows installer/)).toBeVisible();
  expect(screen.queryByText(/Linux/)).toBeNull();
  fireEvent.click(screen.getByRole("button", { name: "Build installer" }));
  const download = await screen.findByRole("link", { name: "Download" });
  const url = new URL((download as HTMLAnchorElement).href);
  expect(url.searchParams.get("platform")).toEqual("windows");
  expect(url.searchParams.get("download")).toEqual("run-1");
  expect(url.searchParams.get("sha256")).toEqual(result.sha256);
  expect(download).toHaveAttribute("download", "Field Notes Setup.exe");
  expect(request).toHaveBeenCalledWith(
    "shops/website/pack",
    expect.objectContaining({ platform: "windows", profile: "notes-win" }),
  );
});

it.each([
  { target: "linux-amd64", file: "Other.exe" },
  { target: "windows-arm64", file: "Other.exe" },
  { target: "windows-amd64", file: "Other.AppImage" },
  { target: "windows-amd64", file: "Other.exe", bytes: -1 },
])("does not offer mismatched Windows bytes $target $file", async (changed) => {
  vi.mocked(request).mockResolvedValue({ ...result, ...changed });
  renderWithProviders(
    <DesktopInstaller
      app="field-notes"
      profile="notes-win"
      shop="website"
      platform="windows"
      canBuild
      icon={vi.fn()}
    />,
  );
  await screen.findByRole("heading", { name: /Couldn’t check the build/ });
  expect(screen.queryByRole("link", { name: "Download" })).toBeNull();
});
