import { fireEvent, render, screen } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { MessageAttachments } from "./MessageAttachments";

vi.mock("../../lib/api", () => ({
  resolveAttachmentUrl: (url?: string) => url ?? "",
}));

beforeAll(() => {
  Object.defineProperty(window, "matchMedia", {
    writable: true,
    value: vi.fn((media: string) => ({
      matches: false,
      media,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  });
});

const attachments = [
  {
    id: "image-1",
    file_name: "preview.png",
    content_type: "image/png",
    file_size: 42,
    storage_path: "preview.png",
    url: "/preview.png",
    created_at: "2026-12-11T00:00:00Z",
  },
];

describe("MessageAttachments image preview", () => {
  it("opens the image in a modal and keeps clicks on the image from dismissing it", () => {
    render(<MessageAttachments attachments={attachments} />);

    fireEvent.click(screen.getByRole("img", { name: "preview.png" }));

    const dialog = screen.getByRole("dialog", { name: "Image preview" });
    expect(dialog).toHaveAttribute("aria-modal", "true");
    const preview = screen.getByRole("img", { name: "Expanded view" });
    fireEvent.click(preview);
    expect(screen.getByRole("dialog", { name: "Image preview" })).toBeInTheDocument();
  });

  it("closes from the backdrop and restores focus to the attachment", () => {
    render(<MessageAttachments attachments={attachments} />);
    const attachment = screen.getByRole("img", { name: "preview.png" });
    const trigger = attachment.closest("button");
    if (!trigger) throw new Error("attachment trigger missing");

    trigger.focus();
    fireEvent.click(attachment);
    fireEvent.click(screen.getByTestId("overlays.dialog.backdrop"));

    expect(screen.queryByRole("dialog", { name: "Image preview" })).not.toBeInTheDocument();
    expect(trigger).toHaveFocus();
  });

  it("closes from Escape and the shared close affordance", () => {
    render(<MessageAttachments attachments={attachments} />);
    fireEvent.click(screen.getByRole("img", { name: "preview.png" }));
    fireEvent.keyDown(document, { key: "Escape" });
    expect(screen.queryByRole("dialog", { name: "Image preview" })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("img", { name: "preview.png" }));
    fireEvent.click(screen.getByTestId("overlays.dialog.close"));
    expect(screen.queryByRole("dialog", { name: "Image preview" })).not.toBeInTheDocument();
  });
});
