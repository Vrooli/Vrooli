import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders as renderWithCanonicalProviders } from "../../test-utils/renderWithProviders";

vi.mock("./MicButton", () => ({
  MicButton: ({ onPartialTranscript, onTranscript, onTurnStart, onTurnEnd }: {
    onTurnStart?: () => void;
    onTurnEnd?: () => void;
    onPartialTranscript?: (text: string) => void;
    onTranscript: (text: string) => void;
  }) => (
    <div>
      <button onClick={onTurnStart}>Begin</button>
      <button onClick={onTurnEnd}>Cancel</button>
      <button onClick={() => onTranscript("stop.")}>Stop text</button>
      <button onClick={() => onPartialTranscript?.("go")}>Go partial</button>
      <button onClick={() => onTranscript("good")}>Good final</button>
      <button onClick={() => onTranscript("go tomorrow")}>Tomorrow</button>
      <button onClick={() => onTranscript(", please.")}>Comma</button>
      <button type="button" data-testid="mock-partial" onClick={() => onPartialTranscript?.("unsettled words")}>partial</button>
      <button type="button" data-testid="mock-final" onClick={() => onTranscript("unsettled words")}>final</button>
    </div>
  ),
}));

import { MessageComposer } from "./MessageComposer";

describe("MessageComposer interim transcript", () => {
  it("renders interim text as dotted-underlined content without adding it to the value", () => {
    const onChange = vi.fn();
    renderWithCanonicalProviders(<MessageComposer value="settled" onChange={onChange} onSubmit={vi.fn()} voiceEnabled />);

    press("Begin");
    fireEvent.click(screen.getByTestId("mock-partial"));

    const interim = screen.getByTestId("composer-interim");
    expect(interim).toHaveTextContent("unsettled words");
    expect(interim).toHaveClass("border-dotted");
    expect(screen.getByRole("textbox")).toHaveValue("settled");
  });

  it("never commits a preview on focus and ignores a duplicate final", () => {
    const onChange = vi.fn();
    renderWithCanonicalProviders(<MessageComposer value="settled" onChange={onChange} onSubmit={vi.fn()} voiceEnabled />);

    press("Begin");
    fireEvent.click(screen.getByTestId("mock-partial"));
    fireEvent.focus(screen.getByRole("textbox"));
    expect(onChange).not.toHaveBeenCalled();
    expect(screen.getByTestId("composer-interim")).toBeVisible();
    fireEvent.click(screen.getByTestId("mock-final"));

    fireEvent.click(screen.getByTestId("mock-final"));
    expect(onChange).toHaveBeenCalledTimes(1);
  });
});


function Draft({ initial }: { initial: string }) {
  const [value, setValue] = useState(initial);
  return <MessageComposer value={value} onChange={setValue} onSubmit={vi.fn()}
    voiceEnabled />;
}

const press = (name: string) => fireEvent.click(screen.getByText(name));

it("anchors a manual turn to its starting selection and retains one period", () => {
  renderWithCanonicalProviders(<Draft initial="Please wait." />);
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  input.setSelectionRange(7, 11);
  press("Begin");
  input.setSelectionRange(0, 0);
  press("Stop text");
  expect(input.value).toBe("Please stop.");
  expect([input.selectionStart, input.selectionEnd]).toEqual([11, 11]);
  press("Stop text");
  press("Undo dictation");
  expect(input.value).toBe("Please wait.");
  expect([input.selectionStart, input.selectionEnd]).toEqual([7, 11]);
  expect(screen.queryByText("Undo dictation")).toBeNull();
});

it("keeps the writer's paragraph indentation across preview and delivery", () => {
  renderWithCanonicalProviders(<Draft initial={"One.\n\n  "} />);
  press("Begin");
  press("Go partial");
  expect(screen.getByTestId("composer-overlay").textContent).toBe("One.\n\n  go");
  press("Good final");
  expect(screen.getByRole("textbox")).toHaveValue("One.\n\n  good");
});

it("uses the final revision without materializing a partial", () => {
  renderWithCanonicalProviders(<Draft initial="All" />);
  press("Begin");
  press("Go partial");
  fireEvent.focus(screen.getByRole("textbox"));
  expect(screen.getByRole("textbox")).toHaveValue("All");
  press("Good final");
  expect(screen.getByRole("textbox")).toHaveValue("All good");
});

it("discards late callbacks after cancellation and accepts a new turn", () => {
  renderWithCanonicalProviders(<Draft initial="Wait" />);
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  input.select();
  press("Begin");
  press("Cancel");
  press("Comma");
  expect(input.value).toBe("Wait");
  input.setSelectionRange(4,4);
  press("Begin");
  press("Comma");
  expect(input.value).toBe("Wait, please.");
});

it("keeps selected words through a preview and preserves a newer draft", () => {
  renderWithCanonicalProviders(<Draft initial="Please wait." />);
  const input = screen.getByRole("textbox") as HTMLTextAreaElement;
  input.setSelectionRange(7, 11);
  press("Begin");
  press("Go partial");
  expect(screen.getByTestId("composer-overlay").textContent).toBe("Please go.");
  fireEvent.focus(input);
  expect(input.value).toBe("Please wait.");
  fireEvent.change(input, { target: { value: "Please wait here." } });
  press("Tomorrow");
  expect(input.value).toBe("Please wait here.");
  expect(screen.getByRole("status")).toHaveTextContent("go tomorrow");
});

it("offers the full final text separately when a typed edit overlaps the preview", () => {
  renderWithCanonicalProviders(<Draft initial="Please" />);
  const input = screen.getByRole("textbox");
  press("Begin");
  press("Go partial");
  fireEvent.focus(input);
  fireEvent.change(input, { target: { value: "Please go there" } });
  press("Tomorrow");
  expect(input).toHaveValue("Please go there");
  expect(screen.getByRole("status")).toHaveTextContent("go tomorrow");
});

it("previews the same sentence gap it inserts", () => {
  renderWithCanonicalProviders(<Draft initial="Wait." />);
  press("Begin");
  press("Go partial");
  expect(screen.getByTestId("composer-overlay").textContent).toBe("Wait. go");
  press("Good final");
  expect(screen.getByRole("textbox")).toHaveValue("Wait. good");
});
