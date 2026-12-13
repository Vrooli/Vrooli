import type { ReactNode } from 'react';
import { Dialog } from '@vrooli/react-component-library/Dialog/1';

interface HelpModalProps {
  open: boolean;
  onClose: () => void;
  title: string;
  children: ReactNode;
}

export function HelpModal({ open, onClose, title, children }: HelpModalProps) {
  return (
    <Dialog
      open={open}
      onClose={onClose}
      title={title}
      description="Reference guidance for configuring download artifact storage."
      closeLabel="Close storage guidance"
      panelClassName="max-h-[80vh] max-w-2xl"
    >
      <div className="prose prose-invert prose-sm max-w-none">{children}</div>
    </Dialog>
  );
}
