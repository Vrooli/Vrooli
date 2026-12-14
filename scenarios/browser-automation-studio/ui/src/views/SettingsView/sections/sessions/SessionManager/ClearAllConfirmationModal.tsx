import { AlertDialog } from "@vrooli/react-component-library/AlertDialog/2";

export type ClearAllTarget = "cookies" | "localStorage" | "history" | "tabs";

interface ClearAllConfirmationModalProps {
  target: ClearAllTarget;
  deleting: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

const TARGET_LABELS: Record<ClearAllTarget, { title: string; description: string }> = {
  cookies: { title: "Cookies", description: "cookies" },
  localStorage: { title: "LocalStorage", description: "localStorage data" },
  history: { title: "History", description: "navigation history" },
  tabs: { title: "Tabs", description: "saved tabs" },
};

export function ClearAllConfirmationModal({
  target,
  deleting,
  onConfirm,
  onCancel,
}: ClearAllConfirmationModalProps) {
  const { title, description } = TARGET_LABELS[target];

  return (
    <AlertDialog
      open
      title={`Clear All ${title}?`}
      description={`This will permanently delete all ${description} from this session. This action cannot be undone.`}
      destructive
      busy={deleting}
      busyLabel="Deleting…"
      confirmLabel="Clear All"
      closeLabel={`Clear all ${title} confirmation`}
      onConfirm={onConfirm}
      onCancel={onCancel}
    />
  );
}
