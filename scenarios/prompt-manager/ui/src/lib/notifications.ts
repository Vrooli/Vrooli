import { useCallback } from 'react'
import { useToastActions, type ToastInput } from '@vrooli/react-component-library/ToastManager/1'

type Notification = Omit<ToastInput, 'message' | 'tone'> & {
  description?: string
  variant?: 'default' | 'destructive' | 'success'
}

export function useNotifications() {
  const actions = useToastActions()

  return useCallback(({ description, variant = 'default', ...input }: Notification) => {
    actions.push({
      ...input,
      message: description,
      tone: variant === 'destructive' ? 'error' : variant === 'success' ? 'success' : 'info',
    })
  }, [actions])
}
