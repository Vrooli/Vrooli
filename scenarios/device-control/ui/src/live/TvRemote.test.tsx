import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, expect, it } from "vitest";

import { i18n, setLocale } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { TvRemote } from "./TvRemote";

const surface = {
  id: "tv-1",
  name: "SmartTV 4K",
  kind: "tv",
  availability: "ready",
  driver: "idle",
  capabilities: ["key"],
};
const control = {
  enabled: true,
  send: () => undefined,
  launch: () => Promise.resolve(),
};

beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => cleanup());

it("offers only Google TV and Apple TV and remembers the choice", async () => {
  const user = userEvent.setup();
  renderWithProviders(<TvRemote surface={surface as never} control={control as never} />);
  const style = await screen.findByLabelText(i18n.t(strings.remote.remoteStyle));
  expect(Array.from(style.querySelectorAll("option")).map((option) => option.textContent)).toEqual([
    i18n.t(strings.remote.googleRemote),
    i18n.t(strings.remote.appleRemote),
  ]);
  expect(style).toHaveValue("google");
  await user.selectOptions(style, "apple");
  await waitFor(() => expect(style).toHaveValue("apple"));
  expect(JSON.parse(localStorage.getItem("device-control.settings.v1") ?? "{}").tvRemoteStyle).toBe("apple");
  expect(document.querySelector(".tv-remote-apple")).toBeInTheDocument();
});
