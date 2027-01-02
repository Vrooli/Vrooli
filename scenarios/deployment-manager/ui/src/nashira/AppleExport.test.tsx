import { afterEach, it, expect, vi } from "vitest";
import { cleanup, screen, fireEvent } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { AppleExport } from "./AppleExport";
import { request } from "./shops";

vi.mock("./shops", () => ({ request: vi.fn() }));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
function show() {
  const props = {
    app: "clock",
    profile: "p",
    name: "Clock",
    onReview: vi.fn(),
    onAgent: vi.fn(),
  };
  renderWithProviders(<AppleExport {...props} />);
  return props;
}
const path = "shops/ios/export?app=clock&profile=p";

it("communicates missing owner evidence and makes no signing request", async () => {
  vi.mocked(request).mockResolvedValue({
    missing: ["Connect a Mac with Xcode."],
  });
  const props = show();
  await screen.findByText("Connect a Mac with Xcode.");
  expect(screen.queryByText("Review export")).toBeNull();
  fireEvent.click(screen.getByText("Ask an agent"));
  expect(props.onAgent).toHaveBeenCalledWith([
    "App Store · Connect a Mac with Xcode.",
  ]);
  expect(request).toHaveBeenCalledTimes(1);
  expect(request).toHaveBeenCalledWith(path);
});

it("requires an explicit approval of the reviewed team, certificate and bundle", async () => {
  const identity = {
    team_id: "TEAM000001",
    bundle_id: "org.test.clock",
    app_name: "Clock",
    version_name: "1.2.3",
    version_code: "7",
  };
  const plan = {
    ...identity,
    source_sha256: "c".repeat(64),
    icon_sha256: "b".repeat(64),
    fingerprint: "f".repeat(64),
  };
  const latest = {
    plan,
    state: "verified",
    receipt: {
      created_at: "2026-12-29T00:00:00Z",
      path: "/export/App.ipa",
      sha256: "a".repeat(64),
      bytes: 120,
    },
  };
  vi.mocked(request)
    .mockResolvedValueOnce({ missing: [] })
    .mockResolvedValueOnce({ plan, review_id: "review1" })
    .mockResolvedValueOnce(latest)
    .mockResolvedValue({ missing: [], latest });
  const props = show();
  await screen.findByText("App Store identity");
  for (const [label, value] of [
    ["Apple team ID", identity.team_id],
    ["Registered bundle ID", identity.bundle_id],
    ["Version", identity.version_name],
    ["Build number", identity.version_code],
  ] as const) {
    fireEvent.change(screen.getByLabelText(label), { target: { value } });
  }
  fireEvent.click(screen.getByText("Review export"));
  await screen.findByText(plan.fingerprint);
  expect(request).toHaveBeenCalledWith(path, { action: "review", identity });
  expect(screen.getByText("Sign and export IPA")).toBeDisabled();
  expect(request).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Sign and export IPA"));
  await screen.findByText("/export/App.ipa");
  expect(request).toHaveBeenCalledWith(path, {
    action: "export",
    review_id: "review1",
    confirm_signing: true,
  });
  expect(screen.getByText(latest.receipt.sha256)).toBeInTheDocument();
  fireEvent.click(screen.getByText("Review submission"));
  expect(props.onReview).toHaveBeenCalledWith({
    version: identity.version_name,
    sha256: latest.receipt.sha256,
  });
});
