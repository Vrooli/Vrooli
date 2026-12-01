import type { ReactNode } from "react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1.3.8";

export interface DialogProps {
  isOpen: boolean;
  onClose: () => void;
  title?: string;
  children: ReactNode;
  maxWidth?: string;
  isLoading?: boolean;
  testId?: string;
  titleId?: string;
  descriptionId?: string;
  className?: string;
  containerClassName?: string;
}

/** Bridges the removed local Dialog API to the adopted shared overlay. */
export function Dialog({
  isOpen,
  onClose,
  title,
  children,
  maxWidth = "max-w-lg",
  isLoading = false,
  testId,
  className,
  containerClassName,
}: DialogProps) {
  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={() => {
        if (!isLoading) onClose();
      }}
      title={title ?? ""}
      closeLabel="Close dialog"
      grabberLabel="Close dialog"
      size={maxWidth.includes("2xl") || maxWidth.includes("3xl") ? "lg" : "md"}
      contentPadding="none"
      testId={testId}
      className={containerClassName}
      panelClassName={className}
    >
      {children}
    </ResponsiveDialog>
  );
}
