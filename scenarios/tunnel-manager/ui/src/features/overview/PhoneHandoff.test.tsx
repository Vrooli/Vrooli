import { setLocale } from "../../i18n";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { PhoneHandoff } from "./PhoneHandoff";
import { renderWithProviders } from "../../test-utils";
import { type Exposure, exposureClient } from "../../api/exposure";
import { configClient } from "../../api/config";

vi.mock("../../api/exposure", () => ({ exposureClient: { isExposed: vi.fn() } }));
vi.mock("../../api/config", () => ({ configClient: { getAuthenticationBinding: vi.fn() } }));
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it("checks the selected host before showing a code and clears it on selection change", async () => {
  await setLocale("en");
  vi.mocked(exposureClient.isExposed).mockResolvedValueOnce({ exposed:true,publicUrl:"https://console.example" } as never)
    .mockResolvedValueOnce({ exposed:true,publicUrl:"https://second.example/?token=secret" } as never);
  vi.mocked(configClient.getAuthenticationBinding).mockResolvedValue({binding:{teamDomain:"https://team.example",audience:"console"}} as never);
  renderWithProviders(<PhoneHandoff exposures={[{scenario:"console"},{scenario:"second"}] as Exposure[]} />);
  expect(exposureClient.isExposed).not.toHaveBeenCalled();
  const picker = screen.getByRole("combobox");
  fireEvent.change(picker,{target:{value:"console"}});
  expect(await screen.findByText("https://console.example")).toBeVisible();
  expect(configClient.getAuthenticationBinding).toHaveBeenCalledWith({scenario:"console",hostname:"console.example"},expect.anything());
  fireEvent.change(picker,{target:{value:"second"}});
  expect(await screen.findByText("Review app access")).toBeVisible();
  expect(screen.queryByText("https://console.example")).toBeNull();
  expect(configClient.getAuthenticationBinding).toHaveBeenCalledTimes(1);
});

it("checks the existing address before requesting any new credentials", async () => {
  await setLocale("en");
  vi.mocked(exposureClient.isExposed).mockResolvedValueOnce({exposed:true,publicUrl:"https://app.example"} as never);
  vi.mocked(configClient.getAuthenticationBinding).mockResolvedValueOnce({binding:{teamDomain:"https://team.example",audience:"app"}} as never);
  renderWithProviders(<PhoneHandoff target="app"><span>Enter credentials</span></PhoneHandoff>);
  expect(screen.queryByText("Enter credentials")).toBeNull();
  expect(await screen.findByText("https://app.example")).toBeVisible();
  expect(screen.queryByText("Enter credentials")).toBeNull();
  expect(screen.queryByText("Review app access")).toBeNull();
});
