import { useCallback, useRef, useState, type ReactNode } from 'react'
import { AlertDialog } from '@vrooli/react-component-library/AlertDialog/2'

interface ConfirmationRequest {
  title: string
  description: string
  confirmLabel: string
  destructive?: boolean
}

export function useConfirmation() {
  const [pending, setPending] = useState<ConfirmationRequest | null>(null)
  const resolve = useRef<((accepted: boolean) => void) | null>(null)
  const requestConfirmation = useCallback((request: ConfirmationRequest) => new Promise<boolean>((done) => {
    resolve.current = done
    setPending(request)
  }), [])
  const settle = useCallback((accepted: boolean) => {
    resolve.current?.(accepted)
    resolve.current = null
    setPending(null)
  }, [])
  const dialog: ReactNode = (
    <AlertDialog
      open={pending !== null}
      title={pending?.title ?? ''}
      description={pending?.description ?? ''}
      confirmLabel={pending?.confirmLabel}
      destructive={pending?.destructive}
      onConfirm={() => settle(true)}
      onCancel={() => settle(false)}
    />
  )
  return { requestConfirmation, dialog }
}
