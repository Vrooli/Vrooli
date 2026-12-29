import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import * as review from "../api/review";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../test-utils";
import { SettingsPage } from "./SettingsPage";
import { selectors } from "../consts/selectors";

describe("SettingsPage", () => {
  afterEach(() => { cleanup(); vi.restoreAllMocks(); });

  it("supports theme and locale choices", async () => {
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);
    const dark = screen.getByTestId(selectors.settingsPage.themeOption({ choice: "dark" }));
    await user.click(dark);
    expect(dark).toHaveAttribute("aria-checked", "true");
    await user.click(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ja" })));
    expect(screen.getByTestId(selectors.settingsPage.localeOption({ code: "ja" }))).toHaveAttribute("aria-checked", "true");
  });

  it("saves daily sessions independently of Hub reminders", async () => {
    await setLocale("en");
    const settings = { enabled: true, notifications: true, sessions: 1, minutesPerItem: 8, maxMinutes: 30 };
    const save = vi.spyOn(review, "reviewSettings").mockResolvedValue({
      settings, status: { state: "placed", pending: 3, minutes: 24, reminder: "planner" },
    });
    const user = userEvent.setup();
    renderWithProviders(<SettingsPage />);
    const sessions = await screen.findByLabelText(en.reviewSchedule.sessions);
    await user.clear(sessions);
    await user.type(sessions, "2");
    await user.click(screen.getByRole("checkbox", { name: /Notification Hub/ }));
    await user.click(screen.getByRole("button", { name: en.reviewSchedule.save }));
    expect(save).toHaveBeenLastCalledWith({ ...settings, notifications: false, sessions: 2 });
    expect(await screen.findByText(en.reviewSchedule.saved)).toBeVisible();
  });
});
