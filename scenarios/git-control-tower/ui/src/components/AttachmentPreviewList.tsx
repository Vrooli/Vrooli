import { AttachmentPreview, type AttachmentStatus } from "@vrooli/react-component-library/AttachmentPreview/1";
import type { AttachmentState } from "../hooks/useAttachments";

export function AttachmentPreviewList({
  attachments,
  onRemove,
}: {
  attachments: AttachmentState[];
  onRemove: (id: string) => void;
}) {
  if (attachments.length === 0) return null;

  return (
    <div className="flex gap-2 overflow-x-auto px-4 py-2" role="group" aria-label="Attached files" data-testid="attachment-preview-list">
      {attachments.map((attachment) => {
        const cleanupFailed = !!attachment.cleanupError;
        const error = attachment.cleanupError ?? attachment.error;
        const status: AttachmentStatus = cleanupFailed || attachment.uploadStatus === "error"
          ? "error"
          : attachment.cleaning || attachment.uploadStatus === "pending"
            ? "queued"
            : attachment.uploadStatus === "uploading"
              ? "uploading"
              : "success";

        return (
          <AttachmentPreview
            key={attachment.id}
            className="min-w-56 shrink-0"
            name={attachment.file.name}
            mimeType={attachment.file.type}
            sizeBytes={attachment.file.size}
            thumbnailUrl={attachment.previewUrl}
            thumbnailAlt={attachment.file.name}
            status={status}
            statusMessage={error}
            errorMessage={error}
            removeLabel={cleanupFailed ? `Retry removing ${attachment.file.name}` : `Remove ${attachment.file.name}`}
            onRemove={() => onRemove(attachment.id)}
          />
        );
      })}
    </div>
  );
}
