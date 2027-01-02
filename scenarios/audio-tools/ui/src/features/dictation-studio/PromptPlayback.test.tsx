import { describe, it, expect, vi, afterEach } from "vitest";
import { cleanup, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import { renderWithProviders } from "../../test-utils";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { PromptPlayback } from "./PromptPlayback";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

describe("PromptPlayback", () => {
  it("renders the prompt and reports edits", async () => {
    const onChange = vi.fn();
    const user = userEvent.setup();
    renderWithProviders(<PromptPlayback prompt="" onChange={onChange} />);
    await user.type(screen.getByTestId(selectors.dictationStudio.promptInput), "r");
    expect(onChange).toHaveBeenCalledWith("r");
  });

  it("disables playback when no reference audio is provided", () => {
    renderWithProviders(<PromptPlayback prompt="read me" onChange={() => {}} />);
    expect(screen.getByRole("button", { name: strings.dictationStudio.playPrompt })).toBeDisabled();
  });

  it("enables playback when a reference URL is provided", () => {
    renderWithProviders(<PromptPlayback prompt="read me" onChange={() => {}} audioUrl="blob:abc" />);
    expect(screen.getByRole("button", { name: strings.dictationStudio.playPrompt })).not.toBeDisabled();
  });

  it("stops the previous prompt before a new reference plays, even after a blocked play", async () => {
    const play = vi.fn().mockRejectedValueOnce(new Error("autoplay blocked")).mockResolvedValue(undefined);
    const pause = vi.fn();
    const sources: string[] = [];
    vi.stubGlobal("Audio", class {
      constructor(src: string) { sources.push(src); }
      play = play;
      pause = pause;
    });
    const user = userEvent.setup();
    const view = renderWithProviders(<PromptPlayback prompt="a" onChange={vi.fn()} audioUrl="blob:first" />);
    const button = screen.getByRole("button", { name: strings.dictationStudio.playPrompt });
    await user.click(button);
    await user.click(button);
    expect(sources).toEqual(["blob:first"]);
    view.rerender(<PromptPlayback prompt="b" onChange={vi.fn()} audioUrl="blob:next" />);
    expect(pause).toHaveBeenCalledOnce();
    await user.click(button);
    expect(sources).toEqual(["blob:first", "blob:next"]);
    view.unmount();
    expect(pause).toHaveBeenCalledTimes(2);
  });
});
