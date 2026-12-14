import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";
import type { ConfirmDialogState } from "@hooks/useConfirmDialog";

interface ConfirmDialogProps {
  state: ConfirmDialogState | null;
  onClose: (result: boolean) => void;
}

export function ConfirmDialog({ state, onClose }: ConfirmDialogProps) {
  if (!state) return null;

  return (
    <AlertDialog
      open={state.isOpen}
      title={state.title}
      description={state.message ?? ""}
      destructive={state.danger}
      onConfirm={() => onClose(true)}
      onCancel={() => onClose(false)}
      confirmLabel={state.confirmLabel ?? "Confirm"}
      cancelLabel={state.cancelLabel ?? "Cancel"}
      closeLabel={state.title}
    />
  );
}

export default ConfirmDialog;
