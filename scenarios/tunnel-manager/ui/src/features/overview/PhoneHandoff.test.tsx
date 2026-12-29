import { create } from "@bufbuild/protobuf";
import { accessClient } from "../../api/access";
import {
  AuditAccessResponseSchema,
  SignInState,
} from "@vrooli/proto-types/tunnel-manager/v1/access/access_pb";

function confirmProtection(hostname: string) {
  const state = SignInState.ASKS;
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
    create(AuditAccessResponseSchema, {
      findings: [
        {
          hostname,
          state,
          published: true,
          setup: { state },
          outside: { state },
        },
      ],
    }),
  );
}
import en from "../../i18n/locales/en.json";
import { setLocale } from "../../i18n";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { PhoneHandoff } from "./PhoneHandoff";
import { renderWithProviders } from "../../test-utils";
import { type Exposure, exposureClient } from "../../api/exposure";
import { configClient } from "../../api/config";

vi.mock("../../api/exposure", () => ({
  exposureClient: { isExposed: vi.fn() },
}));
vi.mock("../../api/config", () => ({
  configClient: { getAuthenticationBinding: vi.fn() },
}));
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  vi.resetAllMocks();
});

it("checks the selected host before showing a code and clears it on selection change", async () => {
  confirmProtection("console.example");
  const consoleUrl = "https://console.example";
  await setLocale("en");
  vi.mocked(exposureClient.isExposed)
    .mockResolvedValueOnce({ exposed: true, publicUrl: consoleUrl } as never)
    .mockResolvedValueOnce({
      exposed: true,
      publicUrl: "https://second.example/?token=secret",
    } as never);
  vi.mocked(configClient.getAuthenticationBinding).mockResolvedValue({
    binding: { teamDomain: "https://team.example", audience: "console" },
  } as never);
  renderWithProviders(
    <PhoneHandoff
      exposures={
        [{ scenario: "console" }, { scenario: "second" }] as Exposure[]
      }
    />,
  );
  expect(exposureClient.isExposed).not.toHaveBeenCalled();
  const picker = screen.getByRole("combobox");
  fireEvent.change(picker, { target: { value: "console" } });
  expect(await screen.findByText(consoleUrl)).toBeVisible();
  expect(configClient.getAuthenticationBinding).toHaveBeenCalledWith(
    { scenario: "console", hostname: "console.example" },
    expect.anything(),
  );
  fireEvent.change(picker, { target: { value: "second" } });
  expect(await screen.findByText(en.overview.quickSetup.review)).toBeVisible();
  expect(screen.queryByText(consoleUrl)).toBeNull();
  expect(configClient.getAuthenticationBinding).toHaveBeenCalledTimes(1);
});

it("checks the existing address before requesting any new credentials", async () => {
  await setLocale("en");
  confirmProtection("app.example");
  const appUrl = "https://app.example";
  const credentialPrompt = "Enter credentials";
  vi.mocked(exposureClient.isExposed).mockResolvedValueOnce({
    exposed: true,
    publicUrl: appUrl,
  } as never);
  vi.mocked(configClient.getAuthenticationBinding).mockResolvedValueOnce({
    binding: { teamDomain: "https://team.example", audience: "app" },
  } as never);
  renderWithProviders(
    <PhoneHandoff target="app">
      <span>{credentialPrompt}</span>
    </PhoneHandoff>,
  );
  expect(screen.queryByText(credentialPrompt)).toBeNull();
  expect(await screen.findByText(appUrl)).toBeVisible();
  expect(screen.queryByText(credentialPrompt)).toBeNull();
  expect(screen.queryByText(en.overview.quickSetup.review)).toBeNull();
});

it("withholds the phone link if a binding exists without a verified outside sign-in", async () => {
  await setLocale("en");
  const publicUrl = "https://app.example";
  vi.mocked(exposureClient.isExposed).mockResolvedValue({
    exposed: true,
    publicUrl,
  } as never);
  vi.mocked(configClient.getAuthenticationBinding).mockResolvedValue({
    binding: { teamDomain: "https://team.example", audience: "app" },
  } as never);
  vi.spyOn(accessClient, "auditAccess").mockResolvedValue(
    create(AuditAccessResponseSchema),
  );
  renderWithProviders(<PhoneHandoff target="app" />);
  expect(
    await screen.findByText(en.overview.quickSetup.unavailable),
  ).toBeVisible();
  expect(screen.queryByText(publicUrl)).toBeNull();
  expect(screen.queryByTitle(en.overview.quickSetup.scan)).toBeNull();
});
