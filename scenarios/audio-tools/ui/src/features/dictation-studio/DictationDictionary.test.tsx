import { act, cleanup, fireEvent, screen } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { DictationDictionary } from "./components/DictationDictionary";
import { DICTIONARY_KEY, useDictationDictionary } from "./useDictationDictionary";

const labels = strings.dictationStudio;
const saved = JSON.stringify({ value: "Old", enabled: true });
function Editor({ disabled = false }: { disabled?: boolean }) {
  const dictionary = useDictationDictionary();
  return <>
    <DictationDictionary dictionary={dictionary} disabled={disabled} download={() => {}} />
    <output data-testid="hints">{dictionary.prompt()}</output>
  </>;
}

afterEach(() => {
  cleanup();
  localStorage.removeItem(DICTIONARY_KEY);
});

function startImport() {
  localStorage.setItem(DICTIONARY_KEY, saved);
  const view = renderWithProviders(<Editor />);
  fireEvent.click(screen.getByText(labels.dictionaryActive));
  let finish!: (buffer: ArrayBuffer) => void;
  const bytes = new Promise<ArrayBuffer>(resolve => { finish = resolve; });
  const arrayBuffer = vi.fn(() => bytes);
  const picker = view.container.querySelector<HTMLInputElement>("input[type=file]")!;
  fireEvent.change(picker, { target: { files: [{ size: 7, arrayBuffer }] } });
  const resolve = () => act(async () => { finish(new TextEncoder().encode("Private").buffer); });
  return { arrayBuffer, resolve, view };
}

it("adds an imported term once without persisting it", async () => {
  const file = startImport();
  await file.resolve();
  expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue("Old\nPrivate");
  expect(screen.getByTestId("hints")).toHaveTextContent("Old, Private.");
  expect(localStorage.getItem(DICTIONARY_KEY)).toBe(saved);
  expect(file.arrayBuffer).toHaveBeenCalledOnce();
});

it.each([null, JSON.stringify({ value: "Replacement", enabled: false })])(
  "discards the pending import after storage changes to %s", async next => {
    const file = startImport();
    if (next) localStorage.setItem(DICTIONARY_KEY, next);
    else localStorage.removeItem(DICTIONARY_KEY);
    act(() => window.dispatchEvent(new StorageEvent("storage", { key: DICTIONARY_KEY })));
    await file.resolve();
    expect(screen.getByLabelText(labels.dictionaryHelp)).toHaveValue(next ? "Replacement" : "");
    expect(screen.getByTestId("hints")).toBeEmptyDOMElement();
    expect(file.arrayBuffer).toHaveBeenCalledOnce();
    expect(localStorage.getItem(DICTIONARY_KEY)).toBe(next);
    expect(screen.getByLabelText(labels.dictionaryHelp)).toBeEnabled();
  },
);

it("rejects stale imports even before the storage notification arrives", async () => {
  const file = startImport();
  localStorage.removeItem(DICTIONARY_KEY);
  await file.resolve();
  expect(screen.getByLabelText(labels.dictionaryHelp)).not.toHaveValue("Old\nPrivate");
  expect(screen.getByTestId("hints")).toBeEmptyDOMElement();
});

it("does not activate a delayed import when recording starts and stops", async () => {
  const file = startImport();
  file.view.rerender(<Editor disabled />);
  file.view.rerender(<Editor />);
  expect(screen.getByLabelText(labels.dictionaryHelp)).toBeEnabled();
  await file.resolve();
  expect(screen.getByTestId("hints")).toHaveTextContent(/^Old\.$/);
  expect(file.arrayBuffer).toHaveBeenCalledOnce();
});
