import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { FileX, FolderX } from "lucide-react";

interface DeleteConfirmationModalProps {
  isOpen: boolean;
  path: string;
  isDirectory: boolean;
  isLoading: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function DeleteConfirmationModal({
  isOpen,
  path,
  isDirectory,
  isLoading,
  onConfirm,
  onCancel,
}: DeleteConfirmationModalProps) {
  const filename = path.split("/").pop() || path;
  const Icon = isDirectory ? FolderX : FileX;

  return (
    <AlertDialog
      open={isOpen}
      title={`Delete ${isDirectory ? "folder" : "file"}?`}
      description={
        isDirectory
          ? "This action cannot be undone. All files and subfolders inside this folder will be permanently deleted."
          : "This action cannot be undone. Tracked files can be restored with git checkout; untracked files are permanently deleted."
      }
      destructive
      busy={isLoading}
      onConfirm={onConfirm}
      onCancel={() => { if (!isLoading) onCancel(); }}
      confirmLabel="Delete"
      busyLabel="Deleting..."
      closeLabel={`Confirm delete ${filename}`}
      testIdPrefix="delete-confirmation"
    >
      <div className="flex items-center gap-2 text-sm text-slate-300">
        <Icon className="h-4 w-4 flex-shrink-0 text-slate-500" />
        <span className="font-mono break-all">{path}</span>
      </div>
    </AlertDialog>
  );
}
