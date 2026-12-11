import { cleanup, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { SettingsPage } from "./SettingsPage";

const mocks = vi.hoisted(() => ({ get: vi.fn(), update: vi.fn() }));
vi.mock("../api/drafts", () => ({ accountsClient: { getAccessSettings: mocks.get, updateAccessSettings: mocks.update } }));
vi.mock("../theme/ThemeProvider", () => ({ useTheme: () => ({ choice: "system", setTheme: vi.fn() }) }));
vi.mock("@vrooli/react-component-library/AppNotificationSettings/1", () => ({ AppNotificationSettings: () => null }));
beforeEach(async () => { await setLocale("en"); });
afterEach(() => { cleanup(); vi.resetAllMocks(); });

it("saves the chosen agent access using the loaded revision", async () => {
  mocks.get.mockResolvedValue({ revision: 4n, allowOwnerAgentsRead: false, allowOwnerAgentsDraft: false });
  mocks.update.mockResolvedValue({ revision: 5n, allowOwnerAgentsRead: true, allowOwnerAgentsDraft: false });
  const user = userEvent.setup();
  render(<SettingsPage />);
  const read = await screen.findByRole("checkbox", { name: en.pages.settings.agentRead });
  await screen.findByRole("button", { name: en.pages.settings.agentSave });
  await waitFor(() => expect(read).toBeEnabled());
  await user.click(read);
  await user.click(screen.getByRole("button", { name: en.pages.settings.agentSave }));
  expect(mocks.update).toHaveBeenCalledWith({ expectedRevision: 4n, allowOwnerAgentsRead: true, allowOwnerAgentsDraft: false });
});

it("reports a failed or conflicting save", async () => {
  mocks.get.mockResolvedValue({ revision: 1n, allowOwnerAgentsRead: false, allowOwnerAgentsDraft: false });
  mocks.update.mockRejectedValue(new Error("conflict"));
  const user = userEvent.setup();
  render(<SettingsPage />);
  const save = screen.getByRole("button", { name: en.pages.settings.agentSave });
  await waitFor(() => expect(save).toBeEnabled());
  await user.click(save);
  expect(await screen.findByRole("alert")).toHaveTextContent(en.pages.settings.agentError);
});
