import { FileStack } from "lucide-react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";

interface StageSameNameConfirmationModalProps {
  isOpen: boolean;
  files: string[];
  isLoading: boolean;
  onConfirm: () => void;
  onCancel: () => void;
}

export function StageSameNameConfirmationModal({
  isOpen,
  files,
  isLoading,
  onConfirm,
  onCancel,
}: StageSameNameConfirmationModalProps) {
  if (!isOpen || files.length === 0) return null;

  const firstFile = files[0] ?? "";
  const filename = firstFile.split("/").pop() || firstFile;
  const content = (
    <>
      <div className="flex items-center gap-3 text-emerald-400 mb-4">
        <FileStack className="h-5 w-5 flex-shrink-0" />
        <span className="font-semibold">Stage {files.length} changed files named {filename}?</span>
      </div>
      <p className="text-sm text-app-muted-foreground mb-4">
        This stages matching files across the current repository only.
      </p>
      <ul className="max-h-64 overflow-y-auto space-y-1">
        {files.map((file) => (
          <li key={file} className="text-sm text-slate-300 font-mono whitespace-nowrap">
            {file}
          </li>
        ))}
      </ul>
    </>
  );

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={() => { if (!isLoading) onCancel(); }}
      title="Confirm Stage"
      ariaLabel={`Confirm staging ${filename} files`}
      closeLabel="Close"
      size="md"
      contentClassName="space-y-4 px-4 py-4"
      footer={
        <OverlayActionBar
          actions={[
            { id: "stage", label: isLoading ? "Staging..." : "Stage Files", onSelect: onConfirm, primary: true, disabled: isLoading },
            { id: "cancel", label: "Cancel", onSelect: onCancel, disabled: isLoading },
          ]}
        />
      }
    >
      {content}
    </ResponsiveDialog>
  );
}
