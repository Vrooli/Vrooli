import { fireEvent, render, screen } from "@testing-library/react";
import { vi } from "vitest";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { openExternalMarkdownLink } from "@/lib/markdownLinks";
import { DocsModal } from "./DocsHub";

it("renders long docs, accessible links and fenced code with the released renderer", () => {
  const open = vi.spyOn(window, "open").mockImplementation(() => null);
  const longText = "long documentation ".repeat(300);
  const content = [
    "# Guide", "", "[Reference](https://example.test/reference)", "",
    "```typescript", "const ready = true;", "```", "", longText,
  ].join("\n");

  render(<MarkdownRenderer content={content} onLinkClick={openExternalMarkdownLink} timeMentions={false} />);

  const link = screen.getByRole("link", { name: "Reference" });
  expect(link).toHaveAttribute("href", "https://example.test/reference");
  const codeBlock = screen.getByTestId("data-display.code-block");
  expect(codeBlock).toBeInTheDocument();
  expect(codeBlock.getAttribute("data-highlighted")).toMatch(/^(true|false)$/);
  expect(codeBlock).toHaveTextContent("const ready = true;");
  expect(screen.getByRole("button", { name: "Copy" })).toBeInTheDocument();
  expect(document.body.textContent?.replace(/\s+/g, " ")).toContain(longText.trim());

  fireEvent.click(link);
  expect(open).toHaveBeenCalledWith("https://example.test/reference", "_blank", "noopener,noreferrer");
  open.mockRestore();
});

it("closes the documentation modal through the released dialog frame", () => {
  const onClose = vi.fn();
  render(<DocsModal isOpen onClose={onClose} />);

  expect(screen.getByRole("dialog", { name: "Documentation" })).toBeInTheDocument();
  fireEvent.click(screen.getByTestId("overlays.responsive-dialog.backdrop"));
  expect(onClose).toHaveBeenCalledOnce();
});
