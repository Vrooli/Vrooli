import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { Route, Routes } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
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
  return render(<Routes><Route path="/:job" element={<StudioJobPage />} /></Routes>, { initialEntries: ["/transcribe" + query] });
}

const labels = strings.studio.transcribe;
const choose = (file: File) => fireEvent.change(screen.getByLabelText(labels.fileAria), { target: { files: [file] } });
const run = () => fireEvent.click(screen.getByTestId("transcribe-run"));
const answer = (text: string) => ({ ok: true, data: { text, trace: { providerId: "test-asr", latencyMs: 40 } } });

it.each(["replace", "clear", "leave"])("ignores late speech responses after %s", async action => {
  let finish!: (value: unknown) => void;
  const pending = new Promise(resolve => { finish = resolve; });
  transcribe.mockReturnValueOnce(pending);
  const page = mount();
  choose(new File(["first"], "meeting.wav"));
  run();
  const signal = transcribe.mock.calls[0]![1];
  if (action === "replace") choose(new File(["different"], "meeting.wav"));
  if (action === "clear") fireEvent.click(screen.getByRole("button", { name: strings.studio.common.clear }));
  if (action === "leave") page.unmount();
  await act(async () => { finish(answer("stale words")); await pending; });
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
  expect(signal.aborted).toBe(true);
  if (action !== "leave") page.unmount();
  mount();
  await act(async () => {});
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
});

it("restores a completed pair and never associates it with a new batch file", async () => {
  transcribe.mockResolvedValue(answer("first recording"));
  const page = mount();
  choose(new File(["one"], "same.wav"));
  run();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("first recording");
  page.unmount();
  const restored = mount();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("first recording");
  expect(screen.getByRole("group", { name: "same.wav" })).toBeInTheDocument();
  restored.unmount();
  await putStudioFile("second", new File(["two"], "same.wav"));
  const batch = mount("?item=second");
  await waitFor(() => expect(screen.getByTestId("transcribe-run")).toBeEnabled());
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
  batch.unmount();
  mount();
  await screen.findByRole("group", { name: "same.wav" });
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
});

it("warns on a temporary result when persistent storage is unavailable", async () => {
  transcribe.mockResolvedValue(answer("keep this"));
  mount();
  choose(new File(["audio"], "new.wav"));
  run();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("keep this");
  await screen.findByText(labels.temporary);
});

it("does not present an unlinked legacy transcript as a same-name file result", async () => {
  localStorage.setItem(TRANSCRIBE_LAST_KEY, JSON.stringify({ text: "old notes", fileName: "same.wav" }));
  mount();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("old notes");
  expect(screen.getByTestId("transcribe-run")).toBeDisabled();
  choose(new File(["replacement"], "same.wav"));
  await screen.findByText(labels.temporary);
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
  expect(screen.getByTestId("transcribe-run")).toBeEnabled();
});

it("preserves the new result if a cancelled request finishes after it", async () => {
  let finish!: (value: unknown) => void;
  const pending = new Promise(resolve => { finish = resolve; });
  transcribe.mockReturnValueOnce(pending).mockResolvedValueOnce(answer("new result"));
  const page = mount();
  choose(new File(["a"], "old.wav"));
  run();
  choose(new File(["b"], "current.wav"));
  run();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("new result");
  await act(async () => { finish(answer("wrong result")); await pending; });
  page.unmount();
  mount();
  await screen.findByRole("group", { name: "current.wav" });
  expect(screen.getByTestId("transcribe-result")).toHaveTextContent("new result");
  expect(screen.getByTestId("transcribe-result")).not.toHaveTextContent("wrong result");
});

it("supports choosing by keyboard, dropping one file and recovering an empty transcription", async () => {
  const audio = new File(["quiet"], "soft voice.wav");
  transcribe.mockResolvedValueOnce({ ok: true, data: { text: "", trace: { latencyMs: 51.6 } } });
  mount();
  const input = screen.getByLabelText(labels.fileAria);
  const open = vi.fn();
  input.addEventListener("click", open);
  fireEvent.click(screen.getByText(labels.choose));
  expect(open).toHaveBeenCalledOnce();
  const drop = screen.getByRole("group", { name: labels.dropTitle });
  fireEvent.dragEnter(drop);
  expect(drop).toHaveAttribute("data-dragging", "true");
  expect(fireEvent.dragOver(drop)).toBe(false);
  fireEvent.dragLeave(drop);
  expect(drop).toHaveAttribute("data-dragging", "false");
  fireEvent.drop(drop, { dataTransfer: { files: [] } });
  expect(screen.getByTestId("transcribe-run")).toBeDisabled();
  fireEvent.dragEnter(drop);
  fireEvent.drop(drop, { dataTransfer: { files: [audio, new File(["other"], "other.wav")] } });
  expect(drop).toHaveAccessibleName(audio.name);
  expect(drop).toHaveAttribute("data-dragging", "false");
  run();
  expect(screen.getByTestId("transcribe-run")).toBeDisabled();
  const result = await screen.findByTestId("transcribe-result");
  expect(transcribe).toHaveBeenCalledWith(audio, expect.any(AbortSignal));
  expect(result).toHaveTextContent(labels.noSpeech);
  expect(result).toHaveTextContent("local · stt · 52 ms");
});

it.each([
  [{ message: "  Microphone muted  " }, labels.failed + " Microphone muted"],
  [{ message: "[unknown] Internal RPC detail" }, labels.failed],
  [{ message: "unknown: service unavailable" }, labels.failed],
  [{ message: "UNKNOWN" }, labels.failed],
  [null, labels.failed],
])("shows a useful error for %j and retries the same file", async (error, message) => {
  const file = new File(["speech"], "intro.wav");
  transcribe.mockResolvedValueOnce({ ok: false, error }).mockResolvedValueOnce(answer("Recovered words"));
  mount();
  choose(file);
  run();
  const alert = await screen.findByRole("alert");
  expect(alert.querySelector("p")?.textContent).toBe(message);
  expect(screen.queryByTestId("transcribe-result")).toBeNull();
  fireEvent.click(screen.getByText(strings.studio.common.tryAgain));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(await screen.findByTestId("transcribe-result")).toHaveTextContent("Recovered words");
  expect(transcribe).toHaveBeenCalledTimes(2);
  expect(transcribe.mock.calls[1]?.[0]).toBe(file);
  expect(transcribe.mock.calls[1]?.[1]).not.toBe(transcribe.mock.calls[0]?.[1]);
});
