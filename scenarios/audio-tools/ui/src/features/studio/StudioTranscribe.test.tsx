import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import { StudioJobPage } from "./StudioJobPage";
import { clearStudioFiles, putStudioFile } from "./studioFileStore";
import { TRANSCRIBE_LAST_KEY } from "./studioState";

const { transcribe } = vi.hoisted(() => ({ transcribe: vi.fn() }));
vi.mock("../../services/diagnostics", () => ({ transcribe }));

beforeEach(async () => {
  await clearStudioFiles();
  localStorage.removeItem(TRANSCRIBE_LAST_KEY);
  transcribe.mockReset();
});

function mount(query = "") {
  return render(<MemoryRouter future={{ v7_startTransition: true, v7_relativeSplatPath: true }} initialEntries={["/transcribe" + query]}>
    <Routes><Route path="/:job" element={<StudioJobPage />} /></Routes>
  </MemoryRouter>);
}

const choose = (file: File) => fireEvent.change(document.querySelector("#transcribe-file")!, { target: { files: [file] } });
const run = () => fireEvent.click(screen.getByTestId("transcribe-run"));
const answer = (text: string) => ({ ok: true, data: { text, trace: { providerId: "test-asr", latencyMs: 40 } } });

it.each(["replace", "clear", "leave"])("ignores late speech responses after %s", async action => {
  let finish!: (value: unknown) => void;
  transcribe.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  const page = mount();
  choose(new File(["first"], "meeting.wav"));
  run();
  const signal = transcribe.mock.calls[0]![1];
  if (action === "replace") choose(new File(["different"], "meeting.wav"));
  if (action === "clear") fireEvent.click(screen.getByRole("button", { name: "studio.common.clear" }));
  if (action === "leave") page.unmount();
  await act(async () => finish(answer("stale words")));
  expect(screen.queryByText("stale words")).not.toBeInTheDocument();
  expect(signal.aborted).toBe(true);
  if (action !== "leave") page.unmount();
  mount();
  await act(async () => {});
  expect(screen.queryByText("stale words")).not.toBeInTheDocument();
});

it("restores a completed pair and never associates it with a new batch file", async () => {
  transcribe.mockResolvedValue(answer("first recording"));
  const page = mount();
  choose(new File(["one"], "same.wav"));
  run();
  await screen.findByText("first recording");
  page.unmount();
  const restored = mount();
  await screen.findByText("first recording");
  expect(screen.getByText("same.wav")).toBeInTheDocument();
  restored.unmount();
  await putStudioFile("second", new File(["two"], "same.wav"));
  const batch = mount("?item=second");
  await waitFor(() => expect(screen.getByTestId("transcribe-run")).toBeEnabled());
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
  batch.unmount();
  mount();
  await screen.findByText("same.wav");
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
});

it("warns on a temporary result when persistent storage is unavailable", async () => {
  transcribe.mockResolvedValue(answer("keep this"));
  mount();
  choose(new File(["audio"], "new.wav"));
  run();
  await screen.findByText("keep this");
  await screen.findByText("studio.transcribe.temporary");
});

it("does not present an unlinked legacy transcript as a same-name file result", async () => {
  localStorage.setItem(TRANSCRIBE_LAST_KEY, JSON.stringify({ text: "old notes", fileName: "same.wav" }));
  mount();
  await screen.findByText("old notes");
  expect(screen.getByTestId("transcribe-run")).toBeDisabled();
  choose(new File(["replacement"], "same.wav"));
  await screen.findByText("studio.transcribe.temporary");
  expect(screen.queryByText("old notes")).toBeNull();
  expect(screen.getByTestId("transcribe-run")).toBeEnabled();
});

it("preserves the new result if a cancelled request finishes after it", async () => {
  let finish!: (value: unknown) => void;
  transcribe.mockReturnValueOnce(new Promise(resolve => { finish = resolve; })).mockResolvedValueOnce(answer("new result"));
  const page = mount();
  choose(new File(["a"], "old.wav"));
  run();
  choose(new File(["b"], "current.wav"));
  run();
  await screen.findByText("new result");
  await act(async () => finish(answer("wrong result")));
  page.unmount();
  mount();
  await screen.findByText("current.wav");
  expect(screen.getByText("new result")).toBeInTheDocument();
  expect(screen.queryByText("wrong result")).toBeNull();
});
