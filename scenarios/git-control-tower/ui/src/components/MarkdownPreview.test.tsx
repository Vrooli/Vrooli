import { fireEvent, screen } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { MarkdownPreview } from "./MarkdownPreview";
import { renderWithProviders } from "../test-utils/renderWithProviders";

describe("MarkdownPreview", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("renders GFM table markdown as an HTML table", () => {
    const content = `
| Name | Status |
| --- | --- |
| API | Ready |
| UI | In Progress |
`;

    renderWithProviders(<MarkdownPreview content={content} />);

    expect(screen.getByRole("table")).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "Name Resize column 1" })).toBeInTheDocument();
    expect(screen.getByRole("columnheader", { name: "Status" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "Ready" })).toBeInTheDocument();
    expect(screen.getByRole("cell", { name: "In Progress" })).toBeInTheDocument();
  });

  it("renders fenced code blocks with language header and copy action", () => {
    const content = `
\`\`\`ts
const value: number = 42;
\`\`\`
`;

    renderWithProviders(<MarkdownPreview content={content} />);

    expect(screen.getByText("TYPESCRIPT")).toBeInTheDocument();
    expect(screen.getByTestId("data-display.code-block.copy")).toBeInTheDocument();
  });

  it("opens ordinary markdown links in a new tab", () => {
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    renderWithProviders(
      <MarkdownPreview content="[release notes](https://example.com/notes)" />,
    );

    fireEvent.click(screen.getByRole("link", { name: "release notes" }));

    expect(open).toHaveBeenCalledWith("https://example.com/notes", "_blank", "noopener,noreferrer");
  });

  it("uses the shared Mermaid asset and preserves its source toggle", async () => {
    renderWithProviders(
      <MarkdownPreview content={"```mermaid\ngraph TD; A-->B\n```"} />,
    );

    expect(await screen.findByText("Diagram")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Source" }));
    expect(screen.getByText("graph TD; A-->B")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Diagram" })).toHaveAttribute(
      "aria-pressed",
      "false",
    );
  });
});
