import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Loader2, AlertTriangle } from "lucide-react";
import { cn } from "../../../lib/utils";

interface ConfirmationDialogProps {
  title: string;
  description: string;
  confirmText: string;
  inputValue: string;
  onInputChange: (value: string) => void;
  onConfirm: () => void;
  onCancel: () => void;
  isPending: boolean;
  isDestructive?: boolean;
}

export function ConfirmationDialog({
  title,
  description,
  confirmText,
  inputValue,
  onInputChange,
  onConfirm,
  onCancel,
  isPending,
  isDestructive = false,
}: ConfirmationDialogProps) {
  const canConfirm = inputValue === confirmText;

  return (
    <div className="fixed inset-0 bg-[color:var(--color-contrast-dark)]/50 flex items-center justify-center z-50">
      <div className="bg-[color:var(--color-neutral-slate-900)] border border-[color:var(--color-contrast-light)]/10 rounded-lg p-6 max-w-md w-full mx-4 shadow-xl">
        <div className="flex items-start gap-3 mb-4">
          {isDestructive && (
            <div className="p-2 rounded-lg bg-[color:var(--color-danger-red-500)]/20">
              <AlertTriangle className="h-5 w-5 text-[color:var(--color-danger-red-400)]" />
            </div>
          )}
          <div>
            <h3
              className={cn(
                "text-lg font-semibold",
                isDestructive ? "text-[color:var(--color-danger-red-400)]" : "text-[color:var(--color-contrast-light)]"
              )}
            >
              {title}
            </h3>
            <p className="text-sm text-[color:var(--color-neutral-slate-400)] mt-1">{description}</p>
          </div>
        </div>

        <div className="mb-4">
          <label className="block text-sm text-[color:var(--color-neutral-slate-400)] mb-2">
            Type{" "}
            <code className="bg-[color:var(--color-neutral-slate-800)] px-1.5 py-0.5 rounded text-[color:var(--color-warning-amber-400)] font-mono">
              {confirmText}
            </code>{" "}
            to confirm
          </label>
          <RclInput
            type="text"
            value={inputValue}
            onChange={(e) => onInputChange(e.target.value)}
            className="w-full px-3 py-2 rounded-lg bg-[color:var(--color-neutral-slate-800)] border border-[color:var(--color-contrast-light)]/10 text-[color:var(--color-contrast-light)] placeholder-[color:var(--color-neutral-slate-500)] focus:outline-none focus:ring-2 focus:ring-[color:var(--color-primary-blue-500)] font-mono"
            placeholder={confirmText}
            autoFocus
            disabled={isPending}
          />
        </div>

        <div className="flex justify-end gap-3">
          <RclButton
            onClick={onCancel}
            disabled={isPending}
            className="px-4 py-2 rounded-lg font-medium text-[color:var(--color-neutral-slate-400)] hover:text-[color:var(--color-contrast-light)] hover:bg-[color:var(--color-contrast-light)]/5 transition-colors disabled:opacity-50"
          >
            Cancel
          </RclButton>
          <RclButton
            onClick={onConfirm}
            disabled={!canConfirm || isPending}
            className={cn(
              "px-4 py-2 rounded-lg font-medium transition-colors disabled:opacity-50 disabled:cursor-not-allowed flex items-center gap-2",
              isDestructive
                ? "bg-[color:var(--color-danger-red-500)] hover:bg-[color:var(--color-danger-red-600)] text-[color:var(--color-contrast-light)]"
                : "bg-[color:var(--color-primary-blue-500)] hover:bg-[color:var(--color-primary-blue-600)] text-[color:var(--color-contrast-light)]"
            )}
          >
            {isPending && <Loader2 className="h-4 w-4 animate-spin" />}
            {isPending ? "Processing..." : "Confirm"}
          </RclButton>
        </div>
      </div>
    </div>
  );
}
