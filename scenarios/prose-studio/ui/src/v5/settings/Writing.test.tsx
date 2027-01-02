import { requestURL, respondToRequests, requestPayload } from "../fetchFixture";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import { setLocale } from "../../i18n";
import { ThemeProvider } from "../../theme/ThemeProvider";
import en from "../../i18n/locales/en.json";
import { Training, Writing } from "./Writing";

const c = en.studioSettings;
const choose = (name: string, value: string) =>
  fireEvent.change(screen.getByLabelText(name), { target: { value } });
const click = (name: string) =>
  fireEvent.click(screen.getByRole("button", { name }));
const openMore = () => fireEvent.click(screen.getByText(c.moreOptions));
const defaults = {
  revision: 3,
  voice: "Notes",
  situation: "guide",
  trainingTarget: "local",
  trainingReview: "manual",
};
const denied = () =>
  Response.json(
    { error: "Preferences changed", message: "Preferences changed" },
    { status: 409 },
  );
beforeEach(async () => {
  await setLocale("en");
});
afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
  localStorage.clear();
  delete document.documentElement.dataset.manuscriptSize;
});

it("reloads conflicting training defaults and keeps other writing preferences while saving", async () => {
  const fetcher = vi
    .spyOn(globalThis, "fetch")
    .mockResolvedValueOnce(denied())
    .mockResolvedValueOnce(Response.json(defaults))
    .mockResolvedValueOnce(denied())
    .mockResolvedValueOnce(Response.json({ ...defaults, revision: 4 }))
    .mockResolvedValueOnce(
      Response.json({
        ...defaults,
        revision: 5,
        trainingTarget: "ask",
        trainingReview: "after-build",
      }),
    );
  renderWithProviders(<Training />);
  await screen.findByRole("alert");
  click(c.retry);
  await screen.findByLabelText(c.computer);
  choose(c.computer, "ask");
  choose(c.afterPreparingADataset, "after-build");
  click(c.saveDefaults);
  await screen.findByRole("alert");
  click(c.reload);
  await waitFor(() => expect(fetcher).toHaveBeenCalledTimes(4));
  await waitFor(() =>
    expect(screen.getByLabelText(c.computer)).toHaveValue("local"),
  );
  choose(c.computer, "ask");
  choose(c.afterPreparingADataset, "after-build");
  click(c.saveDefaults);
  await screen.findByText(c.defaultsSaved);
  expect(requestPayload(fetcher.mock.calls[4]?.[1]?.body)).toEqual({
    ...defaults,
    revision: 4,
    trainingTarget: "ask",
    trainingReview: "after-build",
  });
  expect(screen.getByRole("link", { name: c.openTraining })).toHaveAttribute(
    "href",
    "/training",
  );
});

it("recovers an unavailable schedule and saves writing defaults even when the browser refuses size storage", async () => {
  let offline = true;
  const fetcher = respondToRequests((input, init) => {
    const path = input;
    if (path.endsWith("/review/settings")) {
      if (offline) return denied();
      return Response.json({
        settings: { enabled: true, notifications: true, sessions: 2 },
        status: { state: "active" },
      });
    }
    if (path.endsWith("/voices")) return Response.json([{ key: "Notes" }]);
    if (path.endsWith("/situations"))
      return Response.json([{ id: "guide", title: "Guide" }]);
    return Response.json(
      init?.method === "PUT" ? requestPayload(init.body) : defaults,
    );
  });
  vi.spyOn(Storage.prototype, "getItem").mockImplementation(() => {
    throw Error("Blocked");
  });
  vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => {
    throw Error("Blocked");
  });
  renderWithProviders(
    <ThemeProvider initialChoice="light">
      <Writing />
    </ThemeProvider>,
  );
  await screen.findByText(c.reviewScheduleUnavailable);
  offline = false;
  click(c.retry);
  await screen.findByLabelText(c.reminders);
  choose(c.reminders, "0");
  choose(c.draftReviewsPerDay, "0");
  choose(c.manuscriptSize, "1");
  click(c.savePreferences);
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "blocked display storage",
  );
  expect(
    fetcher.mock.calls.some(
      ([path, init]) =>
        requestURL(path).endsWith("/review/settings") && init?.method === "PUT",
    ),
  ).toBe(false);
  await screen.findByRole("option", { name: "Guide" });
  const more = screen.getByText(c.moreOptions).closest("details");
  expect(more).not.toHaveAttribute("open");
  openMore();
  expect(more).toHaveAttribute("open");
  choose(c.voice, "");
  choose(c.situation, "");
  click(c.saveDefaults);
  await screen.findByText(c.defaultsSaved);
  const save = fetcher.mock.calls.find(
    ([path, init]) =>
      requestURL(path).endsWith("/defaults") && init?.method === "PUT",
  );
  expect(requestPayload(save?.[1]?.body)).toEqual({
    ...defaults,
    voice: "",
    situation: "",
  });
});
