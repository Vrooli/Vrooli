import { act, fireEvent, renderHook, screen, within } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { Route, Routes } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { StudioHome } from "./StudioHome";
import { StudioJobPage } from "./StudioJobPage";
import { StudioSetup } from "./StudioSetup";
import { StudioShell } from "./StudioShell";
import { CONFIG_KEY, DEFAULT_CONFIG, readConfig, useStudioConfig } from "./studioState";

const { common, setup, shell, home } = strings.studio;
const button = (name: string) => screen.getByRole("button", { name });
const link = (name: string) => screen.getByRole("link", { name });

function open(path = "/") {
  return render(
    <Routes>
      <Route element={<StudioShell />}>
        <Route path="/" element={<StudioHome />} />
        <Route path="/studio/:job" element={<StudioJobPage />} />
      </Route>
      <Route path="/setup" element={<StudioSetup />} />
    </Routes>, { initialEntries: [path] },
  );
}

afterEach(() => { vi.unstubAllGlobals(); });

it("offers each job before setup, closes advanced navigation on Escape and enters the speech editor", () => {
  open();
  expect(link(common.skipToContent)).toHaveAttribute("href", "#studio-main");
  expect(screen.getByRole("main")).toHaveAttribute("id", "studio-main");
  expect(link(home.bannerCta)).toHaveAttribute("href", "/setup");
  for (const job of ["dictate", "transcribe", "speak", "direct", "clone", "converse"] as const) {
    const labels = strings.studio.jobs[job];
    expect(link(labels.name + ": " + labels.desc)).toHaveAttribute("href", "/studio/" + job);
  }
  const menu = screen.getByText(shell.more);
  fireEvent.click(menu);
  const nav = within(screen.getByRole("navigation"));
  expect(nav.getByRole("link", { name: shell.voiceMapping })).toHaveAttribute("href", "/voices");
  fireEvent.keyDown(window, { key: "Enter" });
  expect(menu.closest("details")).toHaveAttribute("open");
  fireEvent.keyDown(window, { key: "Escape" });
  expect(menu.closest("details")).not.toHaveAttribute("open");
  fireEvent.click(screen.getByTestId("job-card-speak"));
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent(strings.studio.jobMeta.speak.name);
  expect(screen.getByRole("textbox")).toHaveValue("");
});

it("keeps setup optional and retries microphone permission only after an explicit action", async () => {
  const stopInput = vi.fn();
  const stopMonitor = vi.fn();
  const getUserMedia = vi.fn()
    .mockRejectedValueOnce(new Error("denied"))
    .mockResolvedValueOnce({ getTracks: () => [{ stop: stopInput }, { stop: stopMonitor }] });
  vi.stubGlobal("navigator", { mediaDevices: { getUserMedia } });
  open();
  fireEvent.click(link(home.bannerCta));
  expect(screen.getByRole("heading")).toHaveFocus();
  expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "33");
  fireEvent.click(screen.getByTestId("setup-usecase-creating"));
  fireEvent.click(button(setup.continue));
  expect(screen.getByRole("heading")).toHaveTextContent(setup.headingMic);
  expect(screen.getByRole("heading")).toHaveFocus();
  expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "67");
  expect(getUserMedia).not.toHaveBeenCalled();
  fireEvent.click(button(setup.testMic));
  expect(button(setup.checking)).toBeDisabled();
  await screen.findByText(setup.micWarn);
  expect(button(setup.finish)).toBeEnabled();
  fireEvent.click(button(setup.testMic));
  await screen.findByText(setup.micOk);
  expect(getUserMedia).toHaveBeenCalledTimes(2);
  expect(getUserMedia).toHaveBeenCalledWith({ audio: true });
  expect(stopInput).toHaveBeenCalledOnce();
  expect(stopMonitor).toHaveBeenCalledOnce();
  fireEvent.click(button(setup.finish));
  expect(screen.getByRole("heading")).toHaveTextContent(setup.doneHeading);
  expect(screen.getByTestId("setup-summary")).toHaveTextContent(setup.micChecked);
  expect(link(setup.tryDictation)).toHaveAttribute("href", "/studio/dictate");
  expect(readConfig()).toMatchObject({
    completed: true, useCase: "creating", micChecked: true, durationMs: expect.any(Number), completedAt: expect.any(String),
  });
  fireEvent.click(link(setup.openStudio));
  expect(screen.getByTestId("setup-complete-chip")).toHaveTextContent(setup.usecases.creating.title);
  fireEvent.click(link(home.adjust));
  expect(screen.getByText(setup.adjustEyebrow)).toBeVisible();
  fireEvent.click(button(setup.continue));
  expect(screen.getByRole("status")).toHaveTextContent(setup.micAlready);
  fireEvent.click(button(setup.back));
  fireEvent.click(button(setup.skipDefaults));
  expect(readConfig()).toMatchObject({ useCase: "everyday", completed: true, micChecked: false });
  expect(screen.getByTestId("setup-summary")).toHaveTextContent(setup.micLater);
  expect(getUserMedia).toHaveBeenCalledTimes(2);
});

it.each([undefined, {}])("completes setup when microphone access is unsupported (case %#)", mediaDevices => {
  vi.stubGlobal("navigator", { mediaDevices });
  open("/setup");
  fireEvent.click(screen.getByTestId("setup-usecase-meetings"));
  fireEvent.click(button(setup.continue));
  fireEvent.click(button(setup.testMic));
  expect(screen.getByRole("status")).toHaveTextContent(setup.micWarn);
  fireEvent.click(button(setup.finish));
  expect(readConfig()).toMatchObject({ completed: true, useCase: "meetings", micChecked: false });
  expect(screen.getByTestId("setup-summary")).toHaveTextContent(setup.micLater);
});

it("recovers damaged setup data and refreshes other tabs without overwriting their saved preferences", () => {
  localStorage.setItem(CONFIG_KEY, "{");
  const view = renderHook(useStudioConfig);
  expect(view.result.current.config).toEqual(DEFAULT_CONFIG);
  localStorage.setItem(CONFIG_KEY, JSON.stringify({ completed: "yes", useCase: "retired", micChecked: 1 }));
  fireEvent(window, new StorageEvent("storage", { key: CONFIG_KEY }));
  expect(view.result.current.config).toEqual(DEFAULT_CONFIG);
  localStorage.setItem(CONFIG_KEY, JSON.stringify({ useCase: "everything", completed: true }));
  fireEvent(window, new StorageEvent("storage", { key: CONFIG_KEY }));
  expect(view.result.current.config).toMatchObject({ completed: true, useCase: "everything" });
  act(() => view.result.current.update({ micChecked: true }));
  expect(readConfig()).toMatchObject({ completed: true, useCase: "everything", micChecked: true });
  act(() => view.result.current.reset());
  expect(readConfig()).toEqual(DEFAULT_CONFIG);
});

it("keeps preferences in memory when local storage refuses the write", () => {
  const view = renderHook(useStudioConfig);
  const blocked = vi.spyOn(Storage.prototype, "setItem").mockImplementation(() => { throw new Error("quota"); });
  try {
    act(() => view.result.current.update({ completed: true, useCase: "creating" }));
    expect(view.result.current.config).toMatchObject({ completed: true, useCase: "creating" });
    expect(localStorage.getItem(CONFIG_KEY)).toBeNull();
  } finally {
    blocked.mockRestore();
  }
});
