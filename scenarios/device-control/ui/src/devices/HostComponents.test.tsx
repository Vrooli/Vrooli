import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { listComponents, runComponentAction, type ActionSpec, type ComponentReadiness } from "../api/deviceControl";
import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { HostComponents } from "./HostComponents";

vi.mock("../api/deviceControl", async (original) => ({
  ...(await original<typeof import("../api/deviceControl")>()),
  listComponents: vi.fn(),
  runComponentAction: vi.fn(),
}));

const guide: ActionSpec = {
  id: "install.android-sdk",
  title: "Install Android platform-tools",
  description: "Provide adb.",
  owner: "scenario",
  kind: "host-install",
  auto_runnable: false,
  instructions: "Install platform-tools and verify adb.",
  verification: "adb version succeeds.",
  verify_command: "adb version",
};
const repair: ActionSpec = {
  ...guide,
  id: "repair.adb",
  title: "Repair bundled adb",
  instructions: "Re-stage the bundled adb and verify the digest.",
};
const adb: ComponentReadiness = {
  name: "adb",
  title: "Android Platform-Tools (adb)",
  kind: "host-tool",
  reason: "Operate Android and TV devices",
  available: false,
  source: "missing",
  next_action: guide.instructions,
  action_id: guide.id,
  action_ids: { install: guide.id, repair: "repair.adb", verify: "verify.adb" },
  required_by: [{ strategy_id: "android-adb", required: true }],
};
const ready: ComponentReadiness = {
  ...adb,
  available: true,
  source: "bundled",
  path: "/app/resources/host-tools/adb",
  required_by: [{ strategy_id: "android-adb", required: true }],
};

beforeEach(async () => {
  await setLocale("en");
  vi.mocked(listComponents).mockResolvedValue({ components: [adb], actions: [guide] });
  vi.mocked(runComponentAction).mockResolvedValue({
    component: "adb",
    action_id: guide.id,
    status: "installed",
    message: "verified and installed",
  });
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});

it("shows missing host tools from the declared action catalog", async () => {
  renderWithProviders(<HostComponents />);
  expect(await screen.findByText("Android Platform-Tools (adb)")).toBeVisible();
  expect(screen.getByText(i18n.t(strings.checks.missing))).toBeVisible();
  expect(screen.getByText(guide.instructions)).toBeInTheDocument();
  expect(screen.getByText(/android-adb/)).toBeInTheDocument();
});

it("verifies resolved tools and shows repair guidance for a failed probe", async () => {
  vi.mocked(listComponents)
    .mockResolvedValueOnce({ components: [ready], actions: [guide] })
    .mockResolvedValueOnce({
      components: [
        {
          ...ready,
          health: {
            status: "failed",
            observed_at: "2026-12-22T00:00:00Z",
            detail: "version failed",
          },
        },
      ],
      actions: [guide, repair],
    });
  const user = userEvent.setup();
  renderWithProviders(<HostComponents compact />);
  expect(await screen.findByText("/app/resources/host-tools/adb")).toBeVisible();
  await user.click(screen.getByRole("button", { name: i18n.t(strings.checks.checkTools) }));
  expect(await screen.findByText(/version failed/)).toBeVisible();
  expect(listComponents).toHaveBeenLastCalledWith(true);
  expect(screen.getByText(repair.title)).toBeVisible();
  expect(screen.getByText(repair.instructions)).toBeInTheDocument();
});

it("runs the managed install action when a reviewed artifact is installable", async () => {
  vi.mocked(listComponents).mockResolvedValue({
    components: [{ ...adb, installable: true }],
    actions: [guide],
  });
  const user = userEvent.setup();
  renderWithProviders(<HostComponents />);
  const install = await screen.findByRole("button", { name: guide.title });
  await user.click(install);
  expect(runComponentAction).toHaveBeenCalledWith("adb", guide.id);
  expect(await screen.findByText("verified and installed")).toBeVisible();
});
