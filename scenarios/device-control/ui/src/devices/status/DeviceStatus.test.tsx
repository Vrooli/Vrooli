import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { renderWithProviders } from "../../test-utils";
import { DeviceStatus } from "./DeviceStatus";
import type { Situation } from "./situation";

const wirelessOff: Situation = {
  id: "wirelessOff",
  tone: "attention",
  art: "wirelessOff",
  rungs: [{ id: "usb-debugging", status: "available", next_action: "Host accepted" }],
};

describe("DeviceStatus", () => {
  it("shows the plain-language guidance when open by default", () => {
    renderWithProviders(<DeviceStatus situation={wirelessOff} defaultOpen />);
    expect(screen.getByText(i18n.t(strings.status.wirelessOff.title))).toBeInTheDocument();
    expect(screen.getByText(i18n.t(strings.status.wirelessOff.step1))).toBeInTheDocument();
    // Host observations stay available behind the technical disclosure.
    expect(screen.getByText(i18n.t(strings.status.technical))).toBeInTheDocument();
    expect(screen.getByText(/usb-debugging/)).toBeInTheDocument();
  });

  it("keeps the panel tucked away until the icon is pressed", async () => {
    const user = userEvent.setup();
    renderWithProviders(<DeviceStatus situation={wirelessOff} subject="Pixel" />);
    expect(screen.queryByText(i18n.t(strings.status.wirelessOff.title))).not.toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /Pixel/ }));
    expect(screen.getByText(i18n.t(strings.status.wirelessOff.title))).toBeInTheDocument();
  });

  it("renders the wireless pairing form for the pair situation", () => {
    renderWithProviders(
      <DeviceStatus situation={{ id: "pair", tone: "attention", art: "phoneSetup", rungs: [] }} defaultOpen />,
    );
    expect(screen.getByText(i18n.t(strings.pair.title))).toBeInTheDocument();
    expect(screen.getByLabelText(i18n.t(strings.pair.code))).toBeInTheDocument();
  });

  it("offers the situation's action", async () => {
    const user = userEvent.setup();
    let checked = 0;
    renderWithProviders(
      <DeviceStatus
        situation={wirelessOff}
        defaultOpen
        onAction={() => {
          checked += 1;
        }}
      />,
    );
    await user.click(screen.getByRole("button", { name: i18n.t(strings.status.action.check) }));
    expect(checked).toBe(1);
  });
});
