/**
 * OverlayModal - Shared modal chrome for overlay settings/help dialogs.
 *
 * Thin wrapper around Dialog that adds the "Press Esc to close" footer hint.
 */

import { type ReactNode } from 'react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'

interface OverlayModalProps {
  isOpen: boolean
  onClose: () => void
  title: string
  children: ReactNode
  maxWidth?: string
  testId?: string
}

export function OverlayModal({ isOpen, onClose, title, children, maxWidth = 'max-w-lg', testId }: OverlayModalProps) {
  return (
    <Dialog closeLabel="Close dialog"
      open={isOpen}
      onClose={onClose}
      title={title}
      panelClassName={maxWidth}
      testId={testId ?? 'prompt-manager-dialog'}
    >
      {children}

      <div className="mt-6 pt-4 border-t border-white/10 text-center">
        <span className="text-xs text-app-muted-foreground">Press Esc to close</span>
      </div>
    </Dialog>
  )
}
