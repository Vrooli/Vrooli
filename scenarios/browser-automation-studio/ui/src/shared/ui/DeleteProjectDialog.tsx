import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import { AlertTriangle } from "lucide-react";
import type { DeleteProjectDialogState } from "@hooks/useDeleteProjectDialog";

interface DeleteProjectDialogProps {
  state: DeleteProjectDialogState | null;
  onDeleteFilesChange: (value: boolean) => void;
  onClose: (confirmed: boolean) => void;
}

export function DeleteProjectDialog({
  state,
  onDeleteFilesChange,
  onClose,
}: DeleteProjectDialogProps) {
  if (!state) return null;

  return (
    <AlertDialog
      open={state.isOpen}
      title="Delete project?"
      description={`Remove ${state.projectName} from Browser Automation Studio? This will delete the project index and all workflow database entries.`}
      destructive={state.deleteFiles}
      confirmLabel={state.deleteFiles ? "Delete Everything" : "Remove Project"}
      closeLabel="Delete project confirmation"
      onConfirm={() => onClose(true)}
      onCancel={() => onClose(false)}
    >
      <label className="flex cursor-pointer items-start gap-3 rounded-lg border border-[color:var(--color-neutral-gray-700)] bg-[color:var(--color-neutral-gray-900)]/50 p-3 hover:border-[color:var(--color-neutral-gray-600)]">
        <input
          type="checkbox"
          checked={state.deleteFiles}
          onChange={(event) => onDeleteFilesChange(event.target.checked)}
          className="mt-0.5 h-4 w-4 rounded border-[color:var(--color-neutral-gray-600)] bg-[color:var(--color-neutral-gray-800)] text-[color:var(--color-danger-red-500)] focus:ring-[color:var(--color-danger-red-500)]/40 focus:ring-offset-0"
        />
        <div className="flex-1">
          <span className="text-sm font-medium text-surface">Also delete project files from disk</span>
          <p className="mt-1 text-xs text-[color:var(--color-neutral-gray-400)]">
            This will permanently delete the workflows directory and BAS configuration files. The project folder itself will remain.
          </p>
        </div>
      </label>
      {state.deleteFiles && (
        <div className="mt-3 flex items-start gap-2 rounded-lg border border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/10 p-3">
          <AlertTriangle size={16} className="mt-0.5 flex-shrink-0 text-[color:var(--color-danger-red-400)]" />
          <p className="text-xs text-[color:var(--color-danger-red-300)]">This action cannot be undone. All workflow files will be permanently deleted.</p>
        </div>
      )}
    </AlertDialog>
  );
}

export default DeleteProjectDialog;
