import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { MarkdownRenderer } from "./MarkdownRenderer";

describe("MarkdownRenderer shared Mermaid asset", () => {
  it("renders Mermaid source and exposes the shared diagram toggle", () => {
    render(<MarkdownRenderer content={"```mermaid\ngraph TD; A-->B\n```"} />);

    expect(screen.getByText("Diagram")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(screen.getByText("graph TD; A-->B")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Diagram" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });
});
