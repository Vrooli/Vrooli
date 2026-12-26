import { Info } from "lucide-react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { TemplateGrid } from "../generator/TemplateGrid";

interface TemplateModalProps {
  open: boolean;
  selectedTemplate: string;
  onSelect: (template: string) => void;
  onClose: () => void;
}

export function TemplateModal({
  open,
  selectedTemplate,
  onSelect,
  onClose,
}: TemplateModalProps) {
  return (
    <ResponsiveDialog
      open={open}
      onClose={onClose}
      title="Choose a template"
      closeLabel="Close template chooser"
      size="lg"
      panelClassName="border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/90 text-[color:var(--color-neutral-slate-100)] shadow-xl"
      contentClassName="space-y-4"
    >
      <p className="text-sm text-app-muted-foreground">
        Pick the wrapper that matches today&apos;s needs. You can change this
        anytime.
      </p>
      <div className="flex items-start gap-3 rounded-lg border border-[color:var(--color-neutral-slate-800)]/80 bg-[color:var(--color-neutral-slate-950)]/60 p-3 text-sm text-[color:var(--color-neutral-slate-200)]">
        <Info className="mt-0.5 h-5 w-5 text-[color:var(--color-primary-blue-300)]" />
        <div className="space-y-1">
          <p className="font-semibold text-[color:var(--color-neutral-slate-100)]">
            All templates share the same Electron base.
          </p>
          <p className="text-[color:var(--color-neutral-slate-300)]">
            Switching templates only changes the wrapper. Your scenario logic
            stays intact.
          </p>
        </div>
      </div>
      <div className="max-h-[70vh] overflow-y-auto pr-1">
        <TemplateGrid
          selectedTemplate={selectedTemplate}
          onSelect={(template) => {
            onSelect(template);
            onClose();
          }}
        />
      </div>
    </ResponsiveDialog>
  );
}
