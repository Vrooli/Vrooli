import assert from "node:assert/strict";
import { fireEvent, screen } from "@testing-library/react";
import { createElement } from "react";
import { test, vi } from "vitest";
import { AttachmentPreviewList } from "./AttachmentPreviewList.js";
import { renderWithProviders } from "../test-utils/index.js";

test("AttachmentPreviewList composes accessible RCL file cards and removes the selected attachment", () => {
  const onRemove = vi.fn();
  const image = new File(["image"], "photo.png", { type: "image/png" });
  const pdf = new File(["pdf"], "notes.pdf", { type: "application/pdf" });
  const { rerender } = renderWithProviders(createElement(AttachmentPreviewList, {
    attachments: [
      { id: "pending", file: image, type: "image", previewUrl: "data:image/png;base64,AA", uploadStatus: "pending" },
      { id: "error", file: pdf, type: "pdf", uploadStatus: "error", error: "Upload failed" },
      { id: "done", file: image, type: "image", previewUrl: "data:image/png;base64,BB", uploadStatus: "uploaded" },
    ],
    onRemove,
  }));

  assert.equal(screen.getAllByTestId("media.attachment-preview").length, 3);
  assert.equal(screen.getAllByRole("img", { name: "photo.png" }).length, 2);
  assert.ok(screen.getByRole("group", { name: "Attached files" }));
  assert.equal(screen.getAllByText("Upload failed").length, 2);
  fireEvent.click(screen.getByRole("button", { name: "Remove notes.pdf" }));
  assert.deepEqual(onRemove.mock.calls, [["error"]]);

  rerender(createElement(AttachmentPreviewList, { attachments: [], onRemove }));
  assert.equal(screen.queryByTestId("attachment-preview-container"), null);
});
