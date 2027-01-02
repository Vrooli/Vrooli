import { MarkdownRenderer } from "@vrooli/file-viewer";
import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders as render } from "../test-utils";
import { CommandActions } from "./CommandActions";

const command = "treasury rail tempo-setup";
describe("Markdown command review", () => {
  it.each(["~~~bash\n$ CMD\n~~~", "~~~\nCMD\n~~~", "> CMD", "`CMD`", "~~~text\nCMD\n~~~"])("reviews %s in its source session", (markdown) => {
    const review = vi.fn();
    render(<CommandActions sessionId="source" onRun={review}><MarkdownRenderer content={markdown.replace("CMD", command)} /></CommandActions>);
    expect(review).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", {name: "Run command…"}));
    expect(review).toHaveBeenCalledWith("source", command);
  });
  it("ignores prose, source code and console output", () => {
    render(<CommandActions sessionId="source" onRun={vi.fn()}><MarkdownRenderer content={"> Read the instructions\n\n~~~python\nprint(1)\n~~~\n\n~~~console\n$ pwd\n/tmp\n~~~"} /></CommandActions>);
    expect(screen.queryByRole("button", {name: "Run command…"})).toBeNull();
  });
});
