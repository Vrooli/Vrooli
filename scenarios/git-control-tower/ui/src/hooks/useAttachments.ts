/**
 * useAttachments - Manages image attachments and their server-side lifecycle.
 * Uploads start immediately. Removed or abandoned uploads are deleted as soon
 * as their upload completes, while attachments transferred to a run are kept.
 */
import { useState, useCallback, useEffect, useRef } from "react";

export type UploadStatus = "pending" | "uploading" | "uploaded" | "error";

export interface AttachmentState {
  id: string;
  file: File;
  previewUrl?: string;
  uploadStatus: UploadStatus;
  serverId?: string;
  error?: string;
  cleaning?: boolean;
  cleanupError?: string;
}

export interface UploadResponse {
  id: string;
  fileName: string;
  contentType: string;
  fileSize: number;
}

export interface UseAttachmentsReturn {
  attachments: AttachmentState[];
  addAttachment: (file: File) => void;
  removeAttachment: (id: string) => void;
  clearAttachments: (options?: { preserveIds?: readonly string[] }) => void;
  isUploading: boolean;
  getUploadedIds: () => string[];
}

interface UploadOperation {
  removed: boolean;
  transferred: boolean;
  deleting: boolean;
}

let attachmentIdCounter = 0;

export function useAttachments(
  uploadFn: (file: File) => Promise<UploadResponse>,
  deleteFn: (serverId: string) => Promise<void>,
): UseAttachmentsReturn {
  const [attachments, setAttachments] = useState<AttachmentState[]>([]);
  const attachmentsRef = useRef<AttachmentState[]>([]);
  const operationsRef = useRef(new Map<string, UploadOperation>());
  const mountedRef = useRef(false);
  const deleteFnRef = useRef(deleteFn);
  deleteFnRef.current = deleteFn;

  const replaceAttachments = useCallback((next: AttachmentState[]) => {
    attachmentsRef.current = next;
    setAttachments(next);
  }, []);

  const removeAttachment = useCallback((id: string) => {
    const attachment = attachmentsRef.current.find((item) => item.id === id);
    const operation = operationsRef.current.get(id);
    if (!attachment || operation?.deleting || operation?.transferred) return;
    if (!operation) {
      replaceAttachments(attachmentsRef.current.filter((item) => item.id !== id));
      return;
    }

    const serverId = attachment.serverId;
    if (!serverId) {
      // Keep the operation as a tombstone until the upload settles. Its ID is
      // needed to delete the server file if the request wins the remove race.
      operation.removed = true;
      replaceAttachments(attachmentsRef.current.filter((item) => item.id !== id));
      if (attachment.uploadStatus !== "uploading") operationsRef.current.delete(id);
      return;
    }

    operation.deleting = true;
    replaceAttachments(attachmentsRef.current.map((item) => item.id === id
      ? { ...item, cleaning: true, cleanupError: undefined }
      : item));
    const deleteUploaded = async () => {
      try {
        await deleteFnRef.current(serverId);
        operationsRef.current.delete(id);
        if (mountedRef.current) {
          replaceAttachments(attachmentsRef.current.filter((item) => item.id !== id));
        }
      } catch (error) {
        operation.deleting = false;
        if (mountedRef.current) {
          replaceAttachments(attachmentsRef.current.map((item) => item.id === id
            ? { ...item, cleaning: false, cleanupError: error instanceof Error ? error.message : "Could not remove uploaded file" }
            : item));
        } else {
          console.warn("Could not remove abandoned agent attachment", error);
        }
      }
    };
    void deleteUploaded();
  }, [replaceAttachments]);

  const addAttachment = useCallback((file: File) => {
    const id = `local-${++attachmentIdCounter}-${Date.now()}`;
    const newAttachment: AttachmentState = { id, file, uploadStatus: "pending" };
    const operation: UploadOperation = { removed: false, transferred: false, deleting: false };
    operationsRef.current.set(id, operation);

    if (file.type.startsWith("image/")) {
      const reader = new FileReader();
      reader.onload = (event) => {
        if (operation.removed || operation.transferred || !mountedRef.current) return;
        replaceAttachments(attachmentsRef.current.map((item) => item.id === id
          ? { ...item, previewUrl: event.target?.result as string }
          : item));
      };
      reader.readAsDataURL(file);
    }

    replaceAttachments([...attachmentsRef.current, newAttachment]);
    replaceAttachments(attachmentsRef.current.map((item) => item.id === id
      ? { ...item, uploadStatus: "uploading" }
      : item));

    void (async () => {
      try {
        const response = await uploadFn(file);
        if (operation.transferred) {
          operationsRef.current.delete(id);
          return;
        }
        if (operation.removed || !mountedRef.current) {
          operation.deleting = true;
          try {
            await deleteFnRef.current(response.id);
            operationsRef.current.delete(id);
          } catch (error) {
            operation.deleting = false;
            if (mountedRef.current) {
              operation.removed = false;
              replaceAttachments([...attachmentsRef.current, {
                ...newAttachment,
                uploadStatus: "uploaded",
                serverId: response.id,
                cleanupError: error instanceof Error ? error.message : "Could not remove uploaded file",
              }]);
            } else {
              console.warn("Could not remove abandoned agent attachment", error);
            }
          }
          return;
        }

        replaceAttachments(attachmentsRef.current.map((item) => item.id === id
          ? { ...item, uploadStatus: "uploaded", serverId: response.id }
          : item));
      } catch (error) {
        operationsRef.current.delete(id);
        if (operation.removed || !mountedRef.current) return;
        replaceAttachments(attachmentsRef.current.map((item) => item.id === id
          ? {
              ...item,
              uploadStatus: "error",
              error: error instanceof Error ? error.message : "Upload failed",
            }
          : item));
      }
    })();
  }, [replaceAttachments, uploadFn]);

  const clearAttachments = useCallback((options?: { preserveIds?: readonly string[] }) => {
    const preserve = new Set(options?.preserveIds ?? []);
    const current = attachmentsRef.current;
    for (const attachment of current) {
      if (attachment.serverId && preserve.has(attachment.serverId)) {
        const operation = operationsRef.current.get(attachment.id);
        if (operation) operation.transferred = true;
        operationsRef.current.delete(attachment.id);
      }
    }
    const transferredIds = new Set(current
      .filter((attachment) => attachment.serverId && preserve.has(attachment.serverId))
      .map((attachment) => attachment.id));
    if (transferredIds.size > 0) {
      replaceAttachments(attachmentsRef.current.filter((item) => !transferredIds.has(item.id)));
    }
    for (const attachment of current) {
      if (!transferredIds.has(attachment.id)) removeAttachment(attachment.id);
    }
  }, [removeAttachment, replaceAttachments]);

  const isUploading = attachments.some((attachment) => attachment.uploadStatus === "uploading" || attachment.cleaning);

  const getUploadedIds = useCallback((): string[] => attachmentsRef.current
    .filter((attachment): attachment is typeof attachment & { serverId: string } =>
      attachment.uploadStatus === "uploaded" && !!attachment.serverId
      && !attachment.cleaning && !attachment.cleanupError)
    .map((attachment) => attachment.serverId), []);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      for (const attachment of attachmentsRef.current) {
        const operation = operationsRef.current.get(attachment.id);
        if (!operation || operation.transferred || operation.deleting) continue;
        if (attachment.serverId) {
          operation.deleting = true;
          void deleteFnRef.current(attachment.serverId).catch((error) => {
            console.warn("Could not remove abandoned agent attachment", error);
          });
          operationsRef.current.delete(attachment.id);
        } else {
          operation.removed = true;
          if (attachment.uploadStatus !== "uploading") operationsRef.current.delete(attachment.id);
        }
      }
    };
  }, []);

  return { attachments, addAttachment, removeAttachment, clearAttachments, isUploading, getUploadedIds };
}
