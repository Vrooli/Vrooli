import { fireEvent, render, screen } from "@testing-library/react";
import { beforeAll, describe, expect, it, vi } from "vitest";
import { AttachmentPreviewList } from "./AttachmentPreviewList";

describe("AttachmentPreviewList", () => {
  beforeAll(() => {
    Object.defineProperty(window, "matchMedia", {
      writable: true,
      value: vi.fn((media: string) => ({
        matches: false,
        media,
        onchange: null,
        addEventListener: vi.fn(),
        removeEventListener: vi.fn(),
        dispatchEvent: vi.fn(),
      })),
    });
  });

  it("renders accessible multi-file thumbnails and removes only the chosen item", () => {
    const onRemove = vi.fn();
    const image = new File(["img"], "image.png", { type: "image/png" });
    const pdf = new File(["pdf"], "brief.pdf", { type: "application/pdf" });

    render(<AttachmentPreviewList attachments={[
      { id: "img", file: image, type: "image", previewUrl: "data:image/png;base64,AA", uploadStatus: "uploading" },
      { id: "pdf", file: pdf, type: "pdf", uploadStatus: "uploaded" },
    ]} onRemove={onRemove} />);

    expect(screen.getByRole("group", { name: "Attached files" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "image.png" })).toBeInTheDocument();
    expect(screen.getByRole("progressbar", { name: "image.png uploading progress" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove brief.pdf" })).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Remove brief.pdf" }));
    expect(onRemove).toHaveBeenCalledWith("pdf");
  });
});
