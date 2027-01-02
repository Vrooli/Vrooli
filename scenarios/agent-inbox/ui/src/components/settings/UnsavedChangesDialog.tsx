import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";

interface UnsavedChangesDialogProps {
  dirtyCount: number;
  onKeepEditing: () => void;
  onDiscard: () => void;
}

export function UnsavedChangesDialog({
  dirtyCount,
  onKeepEditing,
  onDiscard,
}: UnsavedChangesDialogProps) {
  return (
    <AlertDialog
      open
      title="Unsaved Changes"
      description={dirtyCount > 1
        ? `You have unsaved changes in ${dirtyCount} skills. Are you sure you want to close without saving?`
        : "You have unsaved changes. Are you sure you want to close without saving?"}
      destructive
      confirmLabel={dirtyCount > 1 ? "Discard All Changes" : "Discard Changes"}
      cancelLabel="Keep Editing"
      closeLabel="Unsaved skill changes"
      onCancel={onKeepEditing}
      onConfirm={onDiscard}
    />
  );
}
