import { AttachmentPreview, type AttachmentStatus } from "@vrooli/react-component-library/AttachmentPreview/1";
import type { AttachmentState } from "../../hooks/useAttachments";

const uploadStatus: Record<AttachmentState["uploadStatus"], AttachmentStatus> = {
  pending: "queued",
  uploading: "uploading",
  uploaded: "success",
  error: "error",
};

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
      {attachments.map((attachment) => (
        <AttachmentPreview
          key={attachment.id}
          className="min-w-56 shrink-0"
          name={attachment.file.name}
          mimeType={attachment.file.type || (attachment.type === "pdf" ? "application/pdf" : "image/*")}
          sizeBytes={attachment.file.size}
          thumbnailUrl={attachment.previewUrl}
          thumbnailAlt={attachment.file.name}
          status={uploadStatus[attachment.uploadStatus]}
          statusMessage={attachment.error}
          errorMessage={attachment.error}
          removeLabel={`Remove ${attachment.file.name}`}
          onRemove={() => onRemove(attachment.id)}
        />
      ))}
    </div>
  );
}
