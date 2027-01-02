import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { FileX, RotateCcw } from "lucide-react";
import type { ReactNode } from "react";

export interface DiscardFile {
  path: string;
  untracked: boolean;
}

interface DiscardConfirmationModalProps {
  isOpen: boolean;
  files: DiscardFile[];
  isLoading: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function DiscardConfirmationModal({
  isOpen,
  files,
  isLoading,
  onConfirm,
  onCancel,
}: DiscardConfirmationModalProps) {
  if (!files.length) return null;

  const trackedFiles = files.filter((file) => !file.untracked);
  const untrackedFiles = files.filter((file) => file.untracked);

  return (
    <AlertDialog
      open={isOpen}
      title={`Discard ${files.length} ${files.length === 1 ? "change" : "changes"}?`}
      description="This action cannot be undone. The following files will be affected:"
      destructive
      busy={isLoading}
      onConfirm={onConfirm}
      onCancel={() => { if (!isLoading) onCancel(); }}
      confirmLabel="Discard All"
      busyLabel="Discarding..."
      closeLabel="Confirm discard"
      testIdPrefix="discard-confirmation"
    >
      <div className="max-h-64 space-y-3 overflow-y-auto">
        {trackedFiles.length > 0 && (
          <FileGroup
            icon={<RotateCcw className="h-3 w-3 flex-shrink-0" />}
            label={`Revert to last commit (${trackedFiles.length})`}
            files={trackedFiles}
          />
        )}
        {untrackedFiles.length > 0 && (
          <FileGroup
            destructive
            icon={<FileX className="h-3 w-3 flex-shrink-0" />}
            label={`Permanently delete (${untrackedFiles.length})`}
            files={untrackedFiles}
          />
        )}
      </div>
    </AlertDialog>
  );
}

function FileGroup({
  files,
  icon,
  label,
  destructive = false,
}: {
  files: DiscardFile[];
  icon: ReactNode;
  label: string;
  destructive?: boolean;
}) {
  return (
    <div>
      <div className={`mb-2 flex items-center gap-2 text-xs ${destructive ? "text-app-danger" : "text-slate-500"}`}>
        {icon}
        <span>{label}</span>
      </div>
      <ul className="space-y-1 overflow-x-auto">
        {files.map((file) => (
          <li key={file.path} className="whitespace-nowrap pl-5 font-mono text-sm text-slate-300">
            {file.path}
          </li>
        ))}
      </ul>
    </div>
  );
}
