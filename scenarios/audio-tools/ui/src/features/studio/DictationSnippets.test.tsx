import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders as render } from "../../test-utils";
import { afterEach, expect, it } from "vitest";
import { strings } from "../../consts/strings";
import { DictationSnippets } from "./DictationSnippets";
import { SNIPPETS_KEY, useSnippets } from "./useSnippets";

const s = strings.studio.snippets;
const original = { phrase: "my address", text: "First line" };
const imported = { phrase: "sign off", text: "Thanks,\nSam" };

function Editor() {
  return <DictationSnippets library={useSnippets()} insert={() => {}} />;
}

afterEach(() => localStorage.removeItem(SNIPPETS_KEY));

it.each([true, false])("keeps edits made during import (existing=%s)", async existing => {
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  render(<Editor />);
  if (existing) fireEvent.click(screen.getByText(s.edit));
  const phrase = existing ? original.phrase : "new phrase";
  if (!existing) fireEvent.change(screen.getByLabelText(s.phrase), { target: { value: phrase } });
  let finish!: (data: string) => void;
  const loading = new Promise<string>(resolve => { finish = resolve; });
  fireEvent.change(screen.getByLabelText(s.import), { target: { files: [{ text: () => loading }] } });
  const body = screen.getByLabelText(s.body);
  fireEvent.change(body, { target: { value: "Still writing" } });
  await act(async () => {
    finish(JSON.stringify([imported]));
    await loading;
  });
  expect(body).toHaveValue("Still writing");
  expect(screen.getByLabelText(s.phrase)).toHaveValue(phrase);
  expect(screen.getByText(s.save)).toBeEnabled();
  fireEvent.click(screen.getByText(s.save));
  const updated = { phrase, text: "Still writing" };
  expect(JSON.parse(localStorage.getItem(SNIPPETS_KEY)!)).toEqual(
    existing ? [updated, imported] : [original, imported, updated],
  );
  await waitFor(() => expect(body).toHaveValue(""));
});

it("refuses to save or delete a snippet another tab changed", () => {
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  render(<Editor />);
  fireEvent.click(screen.getByText(s.edit));
  const replacement = JSON.stringify([{ ...original, text: "Another tab" }]);
  localStorage.setItem(SNIPPETS_KEY, replacement);
  fireEvent(window, new StorageEvent("storage", { key: SNIPPETS_KEY }));
  expect(screen.getByText(s.save)).toBeDisabled();
  expect(screen.getByText(s.remove)).toBeDisabled();
  expect(screen.getByLabelText(s.body)).toHaveValue(original.text);
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe(replacement);
});

it("merges a delayed import with snippets added in another tab", async () => {
  render(<Editor />);
  let finish!: (data: string) => void;
  const loading = new Promise<string>(resolve => { finish = resolve; });
  fireEvent.change(screen.getByLabelText(s.import), { target: { files: [{ text: () => loading }] } });
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  fireEvent(window, new StorageEvent("storage", { key: SNIPPETS_KEY }));
  await act(async () => {
    finish(JSON.stringify([imported]));
    await loading;
  });
  expect(JSON.parse(localStorage.getItem(SNIPPETS_KEY)!)).toEqual([original, imported]);
});

it("withholds a click on a snippet revoked before the storage notification", () => {
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  const inserted: string[] = [];
  function Library() {
    return <DictationSnippets library={useSnippets()} insert={value => inserted.push(value)} />;
  }
  render(<Library />);
  const insert = screen.getByText(s.insert);
  fireEvent.click(insert);
  expect(inserted).toEqual([original.text]);
  localStorage.removeItem(SNIPPETS_KEY);
  fireEvent.click(insert);
  expect(inserted).toEqual([original.text]);
  expect(screen.getByText(s.conflict)).toBeInTheDocument();
});

it.each([
  ["{", s.invalid],
  ["[]", s.invalid],
  [JSON.stringify([{ name: "signature", text: "Sam" }]), s.invalid],
  [JSON.stringify([imported, { phrase: "MY ADDRESS.", text: "Replacement" }]), s.duplicate],
])("rejects an invalid or conflicting import without changing the library (%s)", async (content, message) => {
  const saved = JSON.stringify([original]);
  localStorage.setItem(SNIPPETS_KEY, saved);
  render(<Editor />);
  fireEvent.change(screen.getByLabelText(s.import), { target: { files: [{ text: () => Promise.resolve(content) }] } });
  expect(await screen.findByRole("alert")).toHaveTextContent(message);
  expect(screen.queryByText(imported.phrase)).toBeNull();
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe(saved);
});

it("keeps a duplicate draft editable, allows cancellation and removes only the chosen snippet", async () => {
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  render(<Editor />);
  fireEvent.change(screen.getByLabelText(s.phrase), { target: { value: "My Address" } });
  fireEvent.change(screen.getByLabelText(s.body), { target: { value: "Unsaved address" } });
  fireEvent.click(screen.getByText(s.save));
  expect(await screen.findByRole("alert")).toHaveTextContent(s.duplicate);
  expect(screen.getByLabelText(s.body)).toHaveValue("Unsaved address");
  fireEvent.click(screen.getByText(s.cancel));
  expect(screen.queryByRole("alert")).toBeNull();
  expect(screen.getByLabelText(s.body)).toHaveValue("");
  fireEvent.click(screen.getByText(s.edit));
  expect(screen.getByLabelText(s.body)).toHaveValue(original.text);
  fireEvent.click(screen.getByText(s.remove));
  await waitFor(() => expect(screen.queryByText(original.phrase)).toBeNull());
  expect(localStorage.getItem(SNIPPETS_KEY)).toBeNull();
  expect(screen.queryByLabelText(s.armed)).toBeNull();
});

it("preserves unreadable storage even if damaged while the writer was editing", async () => {
  localStorage.setItem(SNIPPETS_KEY, JSON.stringify([original]));
  const view = render(<Editor />);
  fireEvent.change(screen.getByLabelText(s.phrase), { target: { value: imported.phrase } });
  fireEvent.change(screen.getByLabelText(s.body), { target: { value: imported.text } });
  localStorage.setItem(SNIPPETS_KEY, "{");
  fireEvent.click(screen.getByText(s.save));
  expect(await screen.findByRole("alert")).toHaveTextContent(s.storage);
  expect(localStorage.getItem(SNIPPETS_KEY)).toBe("{");
  view.unmount();
  render(<Editor />);
  expect(screen.getByRole("alert")).toHaveTextContent(s.storage);
  expect(screen.queryByLabelText(s.armed)).toBeNull();
});
