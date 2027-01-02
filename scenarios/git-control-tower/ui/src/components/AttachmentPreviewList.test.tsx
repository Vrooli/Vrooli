import { fireEvent, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../test-utils/renderWithProviders";
import { AttachmentPreviewList } from "./AttachmentPreviewList";

describe("AttachmentPreviewList", () => {
  it("labels thumbnails and exposes cleanup retry through the remove action", () => {
    const onRemove = vi.fn();
    const file = new File(["image"], "diagram.png", { type: "image/png" });
    renderWithProviders(<AttachmentPreviewList attachments={[{
      id: "file-1",
      file,
      previewUrl: "data:image/png;base64,AA",
      uploadStatus: "uploaded",
      serverId: "server-1",
      cleanupError: "Could not remove uploaded file",
    }]} onRemove={onRemove} />);

    expect(screen.getByRole("group", { name: "Attached files" })).toBeInTheDocument();
    expect(screen.getByRole("img", { name: "diagram.png" })).toBeInTheDocument();
    expect(screen.getAllByText("Could not remove uploaded file")).toHaveLength(2);
    fireEvent.click(screen.getByRole("button", { name: "Retry removing diagram.png" }));
    expect(onRemove).toHaveBeenCalledWith("file-1");
  });
});
