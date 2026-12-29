import { setLocale } from "../../i18n";
import { create } from "@bufbuild/protobuf";
import { PermissionPolicySchema } from "@vrooli/proto-types/notification-hub/v1/permissions/permissions_pb";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";
import { getPermissionPolicy, setProtectionSuspension } from "../../api/permissions";
import { renderWithProviders } from "../../test-utils";
import { PermissionsPage } from "./PermissionsPage";

vi.mock("../session/useSession", () => ({
  useSession: () => ({ data: { signedIn: true, subject: "owner" } }),
}));
vi.mock("../../api/permissions", async (original) => ({
  ...await original<typeof import("../../api/permissions")>(),
  getPermissionPolicy: vi.fn(),
  setProtectionSuspension: vi.fn(),
}));

beforeEach(async () => { await setLocale("en"); });

it("uses the server ceiling even below the default hour", async () => {
  vi.mocked(getPermissionPolicy).mockResolvedValue(create(PermissionPolicySchema, { maxSuspensionSeconds: 600n }));
  renderWithProviders(<PermissionsPage />);
  expect(await screen.findByRole("combobox")).toHaveValue("600");
  expect(screen.getAllByRole("option")).toHaveLength(1);
  expect(screen.getByText(/allows up to 10 minutes/)).toBeVisible();
});

it("shows the effective suspension and flags an unsuccessful resume", async () => {
  const user = userEvent.setup();
  const policy = create(PermissionPolicySchema, { revision: 4n, maxSuspensionSeconds: 1209600n });
  const active = create(PermissionPolicySchema, {
    ...policy, revision: 5n, protectionsSuspendedUntil: new Date(Date.now() + 86400000).toISOString(),
    protectionsSuspendedBy: "host", protectionsSuspendedReason: "maintenance",
  });
  vi.mocked(getPermissionPolicy).mockResolvedValue(policy);
  vi.mocked(setProtectionSuspension).mockResolvedValue(active);
  renderWithProviders(<PermissionsPage />);
  await user.selectOptions(await screen.findByRole("combobox"), "2 weeks");
  const submit = screen.getByRole("button", { name: "Suspend protections" });
  expect(submit).toBeDisabled();
  await user.type(screen.getByPlaceholderText(/Why protections/), " repair ");
  await user.click(submit);
  expect(setProtectionSuspension).toHaveBeenCalledWith(4n, 1209600, "repair");
  expect(await screen.findByText(/suspended until .* by host/)).toBeVisible();
  expect(screen.getByText(/Reason: maintenance/)).toBeVisible();
  await user.click(screen.getByRole("button", { name: "Resume now" }));
  expect(setProtectionSuspension).toHaveBeenCalledWith(5n, 0, "");
  expect(await screen.findByText(/still reports an active suspension/)).toBeVisible();
  vi.mocked(setProtectionSuspension).mockResolvedValue(create(PermissionPolicySchema, { ...policy, revision: 6n }));
  await user.click(screen.getByRole("button", { name: "Resume now" }));
  expect(await screen.findByRole("combobox")).toBeVisible();
  expect(screen.queryByText(/still reports an active suspension/)).toBeNull();
});
