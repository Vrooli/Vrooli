import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { TranscriptEditor } from "./TranscriptEditor";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

describe("TranscriptEditor", () => {
  it("renders the current value", () => {
    renderWithProviders(<TranscriptEditor value="hello there" onChange={() => {}} />);
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue("hello there");
  });

  it("reports edits via onChange", async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TranscriptEditor value="" onChange={onChange} />);
    await user.type(screen.getByTestId(selectors.dictationStudio.transcriptEditor), "x");
    expect(onChange).toHaveBeenCalledWith("x");
  });

  it("locks the field when the reference comes from a built-in script", async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<TranscriptEditor value="catalog text" onChange={onChange} readOnly />);
    const editor = screen.getByTestId(selectors.dictationStudio.transcriptEditor);
    expect(editor).toHaveAttribute("readonly");
    await user.type(editor, "x");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("copies the exact edited text and clears the acknowledgement when the value changes", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    const value = "The quick brown fox.\n空白も残します。 ";
    const { rerender } = renderWithProviders(<TranscriptEditor value={value} onChange={() => {}} />);
    const status = screen.getByRole("status");
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.copyTranscript }));
    expect(writeText).toHaveBeenCalledExactlyOnceWith(value);
    await waitFor(() => expect(status).toHaveTextContent(strings.dictationStudio.copyTranscriptSuccess));

    rerender(<TranscriptEditor value="revised" onChange={() => {}} />);
    expect(status).toBeEmptyDOMElement();
  });

  it("selects and preserves the transcript when the clipboard rejects the write, and allows retry", async () => {
    const user = userEvent.setup();
    const writeText = vi.spyOn(navigator.clipboard, "writeText").mockRejectedValueOnce(new Error("denied"));
    const value = "hello there";
    renderWithProviders(<TranscriptEditor value={value} onChange={() => {}} />);
    const button = screen.getByRole("button", { name: strings.dictationStudio.copyTranscript });
    const status = screen.getByRole("status");
    const editor = screen.getByTestId<HTMLTextAreaElement>(selectors.dictationStudio.transcriptEditor);
    await user.click(button);
    await waitFor(() => expect(status).toHaveTextContent(strings.dictationStudio.copyTranscriptManual));
    expect(editor).toHaveValue(value);
    expect(editor).toHaveFocus();
    expect(editor.selectionStart).toBe(0);
    expect(editor.selectionEnd).toBe(value.length);

    await user.click(button);
    expect(writeText).toHaveBeenCalledTimes(2);
    await waitFor(() => expect(status).toHaveTextContent(strings.dictationStudio.copyTranscriptSuccess));
  });

  it("keeps the clipboard untouched for a blank transcript", () => {
    renderWithProviders(<TranscriptEditor value="   " onChange={() => {}} />);
    expect(screen.getByRole("button", { name: strings.dictationStudio.copyTranscript })).toBeDisabled();
  });
  it("keeps standalone clipboard fallback and hides unprovisioned native insertion", async () => {
    const available = vi.fn().mockResolvedValue(false);
    vi.stubGlobal("panInsertion", { available, request: vi.fn() });
    renderWithProviders(<TranscriptEditor value="fallback" onChange={() => {}} />);
    await waitFor(() => expect(available).toHaveBeenCalledOnce());
    expect(screen.queryByRole("button", { name: strings.dictationStudio.insertTranscript })).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: strings.dictationStudio.copyTranscript })).toBeEnabled();
  });

  it("hands off the exact edited text and reports a refused destination without copying", async () => {
    const user = userEvent.setup();
    const request = vi.fn().mockResolvedValue("refused");
    const writeText = vi.spyOn(navigator.clipboard, "writeText");
    vi.stubGlobal("panInsertion", { available: vi.fn().mockResolvedValue(true), request });
    const value = "日本語 café العربية 🙂 ";
    renderWithProviders(<TranscriptEditor value={value} onChange={() => {}} />);
    const insert = await screen.findByRole("button", { name: strings.dictationStudio.insertTranscript });
    await user.click(insert);
    expect(request).toHaveBeenCalledExactlyOnceWith(value);
    expect(screen.getByRole("status")).toHaveTextContent(strings.dictationStudio.insertTranscriptRefused);
    expect(writeText).not.toHaveBeenCalled();
  });

  it("protects the full text beyond the advertised legacy limit", async () => {
    const request = vi.fn();
    vi.stubGlobal("panInsertion", { available: vi.fn().mockResolvedValue(true), request });
    const value = "🙂".repeat(256) + "!";
    renderWithProviders(<TranscriptEditor value={value} onChange={() => {}} />);
    expect(await screen.findByRole("button", { name: strings.dictationStudio.insertTranscript })).toBeDisabled();
    expect(screen.getByRole("status")).toHaveTextContent(strings.dictationStudio.insertionTooLong);
    expect(screen.getByTestId(selectors.dictationStudio.transcriptEditor)).toHaveValue(value);
    expect(request).not.toHaveBeenCalled();
  });

  it.each(["inserted", "unconfirmed"])("locks a long draft after %s and limits undo to a positive receipt", async result => {
    const user = userEvent.setup();
    const request = vi.fn().mockResolvedValue(result);
    const undo = vi.fn().mockResolvedValue("undone");
    vi.stubGlobal("panInsertion", { available: vi.fn().mockResolvedValue(true), maxBytes: vi.fn().mockResolvedValue(16384), request, undo });
    const value = "🙂".repeat(256) + "!";
    renderWithProviders(<TranscriptEditor value={value} onChange={() => {}} />);
    const button = await screen.findByRole("button", { name: strings.dictationStudio.insertTranscript });
    await user.click(button);
    expect(button).toBeDisabled();
    await user.click(screen.getByRole("button", { name: strings.dictationStudio.copyTranscript }));
    expect(request).toHaveBeenCalledExactlyOnceWith(value);
    expect(button).toBeDisabled();
    const action = screen.queryByRole("button", { name: strings.dictationStudio.undoInsertion });
    if (result === "unconfirmed") {
      expect(action).toBeNull();
      expect(screen.getByRole("status")).toHaveTextContent(strings.dictationStudio.insertTranscriptUnconfirmed);
    } else {
      if (!action) throw new Error("Undo unavailable");
      await user.click(action);
      expect(undo).toHaveBeenCalledOnce();
      expect(button).toBeEnabled();
      expect(screen.getByRole("status")).toHaveTextContent(strings.dictationStudio.insertionUndone);
    }
  });
});
