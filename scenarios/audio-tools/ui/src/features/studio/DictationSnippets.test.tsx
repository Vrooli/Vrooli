import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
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
