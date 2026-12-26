import { useState } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { CompanionPresentation, CompanionToolbar, useCompanionStop } from "./CompanionPresentation";

it("does not run a conversation stop twice when a newer Quit request arrives mid-stop", async () => {
  let requestQuit: (id: number) => void = () => {};
  let releaseStop: () => void = () => {};
  let finishTask: () => void = () => {};
  const decideQuit = vi.fn().mockResolvedValue(undefined);
  const stop = vi.fn(() => new Promise<void>(resolve => { releaseStop = resolve; }));
  window.desktopPresentation = {
    get: () => Promise.resolve({ version: 1, mode: "expanded", canHide: true }),
    set: mode => Promise.resolve({ version: 1, mode }),
    onQuit: listener => { requestQuit = listener; return () => {}; },
    decideQuit,
  };

  function Conversation() {
    const [active, setActive] = useState(true);
    const [draft, setDraft] = useState("keep this conversation draft");
    finishTask = () => setActive(false);
    useCompanionStop("chat-task", "chat", active, stop);
    return <textarea aria-label="conversation draft" value={draft} onChange={event => setDraft(event.target.value)} />;
  }

  render(<CompanionPresentation><CompanionToolbar /><Conversation /></CompanionPresentation>);
  await screen.findByLabelText(strings.companion.presentation);
  const draft = screen.getByRole("textbox", { name: "conversation draft" });
  act(() => requestQuit(1));
  fireEvent.click(await screen.findByRole("button", { name: strings.companion.stopAndQuit }));
  await waitFor(() => expect(stop).toHaveBeenCalledOnce());
  expect(screen.getByRole("button", { name: strings.companion.stopAndQuit })).toBeDisabled();

  act(() => requestQuit(2));
  expect(screen.getByRole("button", { name: strings.companion.stopAndQuit })).toBeDisabled();
  fireEvent.click(screen.getByRole("button", { name: strings.companion.stopAndQuit }));
  expect(stop).toHaveBeenCalledOnce();
  expect(draft).toHaveValue("keep this conversation draft");

  await act(async () => {
    releaseStop();
    finishTask();
    await Promise.resolve();
  });
  await waitFor(() => expect(decideQuit).toHaveBeenCalledWith(2, "quit"));
  expect(decideQuit).toHaveBeenCalledTimes(1);
  expect(screen.getByRole("textbox", { name: "conversation draft" })).toBe(draft);
  expect(draft).toHaveValue("keep this conversation draft");
});
