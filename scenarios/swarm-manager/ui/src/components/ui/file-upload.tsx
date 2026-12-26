/**
 * FileUpload Component
 *
 * Provides drag-and-drop and click-to-upload functionality for adding files.
 * Reads its file service from FileServiceContext — works with any entity type.
 *
 * Features:
 * - Drag and drop support with visual feedback
 * - Click to open file picker
 * - Multiple file upload
 * - Upload progress indication
 * - Error handling with retry
 *
 * [REQ:REQ-P0-004] Drag-and-drop file upload for backlog details page
 */

import { useCallback, useState, useRef } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useActionMutation } from "../../hooks/useActionMutation";
import { errorMessageOf } from "../../lib/error-utils";
import { Upload, X, Loader2, CheckCircle2, AlertCircle } from "lucide-react";
import { cn, formatFileSize } from "../../lib";
import { useFileService } from "../../contexts/FileServiceContext";
import { Button } from "@vrooli/react-component-library/Button/2";

export interface FileUploadProps {
  /** Optional subdirectory path within the entity folder */
  targetPath?: string;
  /** Called when upload completes successfully */
  onUploadComplete?: () => void;
  /** Optional className for styling */
  className?: string;
  /** data-testid attribute */
  "data-testid"?: string;
}

interface UploadState {
  file: File;
  status: "pending" | "uploading" | "success" | "error";
  error?: string;
}

/**
 * FileUpload component with drag-and-drop support.
 */
export function FileUpload({
  targetPath,
  onUploadComplete,
  className,
  "data-testid": testId,
}: FileUploadProps) {
  const fileService = useFileService();
  const [isDragging, setIsDragging] = useState(false);
  const [uploads, setUploads] = useState<UploadState[]>([]);
  const fileInputRef = useRef<HTMLInputElement>(null);
  const queryClient = useQueryClient();

  // Mutation for uploading a single file
  const uploadMutation = useActionMutation({
    mutationFn: async ({ file, index }: { file: File; index: number }) => {
      setUploads((prev) =>
        prev.map((u, i) => (i === index ? { ...u, status: "uploading" } : u))
      );
      return fileService.uploadFile(file, targetPath);
    },
    onSuccess: (_, { index }) => {
      setUploads((prev) =>
        prev.map((u, i) => (i === index ? { ...u, status: "success" } : u))
      );
      // Invalidate files query to refresh the file tree
      queryClient.invalidateQueries({ queryKey: [...fileService.queryKeyPrefix, "files"] });
      onUploadComplete?.();
    },
    errorMessage: "Couldn't upload that file",
    // Each row carries its own status and reason, so a toast per failed file
    // in a multi-file drop would bury the list it duplicates.
    silentError: true,
    source: "FileUpload.upload",
    onError: (error, { index }) => {
      const message = errorMessageOf(error, "Upload failed");
      setUploads((prev) =>
        prev.map((u, i) =>
          i === index ? { ...u, status: "error", error: message } : u
        )
      );
    },
  });

  const handleFiles = useCallback(
    (files: FileList | File[]) => {
      const fileArray = Array.from(files);
      const newUploads: UploadState[] = fileArray.map((file) => ({
        file,
        status: "pending" as const,
      }));

      setUploads((prev) => [...prev, ...newUploads]);

      // Start uploading each file
      const startIndex = uploads.length;
      fileArray.forEach((file, i) => {
        uploadMutation.mutate({ file, index: startIndex + i });
      });
    },
    [uploads.length, uploadMutation]
  );

  const handleDragOver = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(true);
  }, []);

  const handleDragLeave = useCallback((e: React.DragEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setIsDragging(false);
  }, []);

  const handleDrop = useCallback(
    (e: React.DragEvent) => {
      e.preventDefault();
      e.stopPropagation();
      setIsDragging(false);

      const files = e.dataTransfer.files;
      if (files.length > 0) {
        handleFiles(files);
      }
    },
    [handleFiles]
  );

  const handleClick = useCallback(() => {
    fileInputRef.current?.click();
  }, []);

  const handleFileInputChange = useCallback(
    (e: React.ChangeEvent<HTMLInputElement>) => {
      const files = e.target.files;
      if (files && files.length > 0) {
        handleFiles(files);
      }
      // Reset input so the same file can be uploaded again
      e.target.value = "";
    },
    [handleFiles]
  );

  const removeUpload = useCallback((index: number) => {
    setUploads((prev) => prev.filter((_, i) => i !== index));
  }, []);

  const retryUpload = useCallback(
    (index: number) => {
      const upload = uploads[index];
      if (upload) {
        uploadMutation.mutate({ file: upload.file, index });
      }
    },
    [uploads, uploadMutation]
  );

  const clearCompleted = useCallback(() => {
    setUploads((prev) => prev.filter((u) => u.status !== "success"));
  }, []);

  const hasCompletedUploads = uploads.some((u) => u.status === "success");

  return (
    <div className={cn("space-y-4", className)} data-testid={testId ?? "file-upload"}>
      {/* Drop zone */}
      <div
        className={cn(
          "relative rounded-lg border-2 border-dashed transition-colors cursor-pointer",
          isDragging
            ? "border-cyan-400 bg-cyan-400/10"
            : "border-slate-600 hover:border-slate-500 hover:bg-app-surface-muted/30"
        )}
        onDragOver={handleDragOver}
        onDragLeave={handleDragLeave}
        onDrop={handleDrop}
        onClick={handleClick}
        data-testid="file-upload-dropzone"
      >
        <input
          ref={fileInputRef}
          type="file"
          multiple
          className="hidden"
          onChange={handleFileInputChange}
          data-testid="file-upload-input"
        />

        <div className="flex flex-col items-center justify-center py-8 px-4">
          <Upload
            className={cn(
              "h-10 w-10 mb-3 transition-colors",
              isDragging ? "text-cyan-400" : "text-slate-500"
            )}
          />
          <p className="text-sm text-slate-300 text-center">
            <span className="font-medium">Click to upload</span> or drag and drop
          </p>
          <p className="text-xs text-slate-500 mt-1">
            Any file type supported
          </p>
        </div>
      </div>

      {/* Upload list */}
      {uploads.length > 0 && (
        <div className="space-y-2" data-testid="file-upload-list">
          {/* Clear completed button */}
          {hasCompletedUploads && (
            <div className="flex justify-end">
              <button
                type="button"
                onClick={clearCompleted}
                className="text-xs text-slate-500 hover:text-app-muted-foreground"
                data-testid="file-upload-clear"
              >
                Clear completed
              </button>
            </div>
          )}

          {uploads.map((upload, index) => (
            <div
              key={`${upload.file.name}-${index}`}
              className={cn(
                "flex items-center gap-3 px-3 py-2 rounded-lg border",
                upload.status === "success" && "border-green-500/30 bg-green-500/10",
                upload.status === "error" && "border-red-500/30 bg-red-500/10",
                upload.status === "uploading" && "border-cyan-500/30 bg-cyan-500/10",
                upload.status === "pending" && "border-slate-600 bg-app-surface-muted/30"
              )}
              data-testid={`file-upload-item-${index}`}
            >
              {/* Status icon */}
              {upload.status === "uploading" && (
                <Loader2 className="h-4 w-4 animate-spin text-cyan-400" />
              )}
              {upload.status === "success" && (
                <CheckCircle2 className="h-4 w-4 text-green-400" />
              )}
              {upload.status === "error" && (
                <AlertCircle className="h-4 w-4 text-red-400" />
              )}
              {upload.status === "pending" && (
                <div className="h-4 w-4 rounded-full border-2 border-slate-500" />
              )}

              {/* File name */}
              <div className="min-w-0 flex-1">
                <span className="block truncate text-sm text-slate-300">{upload.file.name}</span>
                {upload.status === "error" && upload.error && (
                  <p role="alert" className="mt-1 text-xs text-red-300">{upload.error}</p>
                )}
              </div>

              {/* File size */}
              <span className="text-xs text-slate-500">
                {formatFileSize(upload.file.size)}
              </span>

              {/* Actions */}
              {upload.status === "error" && (
                <Button
                  variant="ghost" data-swarm-outline="true"
                  size="sm"
                  onClick={(e) => {
                    e.stopPropagation();
                    retryUpload(index);
                  }}
                  className="h-6 px-2 text-xs"
                  data-testid={`file-upload-retry-${index}`}
                >
                  Retry
                </Button>
              )}

              <button
                type="button"
                onClick={(e) => {
                  e.stopPropagation();
                  removeUpload(index);
                }}
                className="text-slate-500 hover:text-slate-300"
                data-testid={`file-upload-remove-${index}`}
              >
                <X className="h-4 w-4" />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}
