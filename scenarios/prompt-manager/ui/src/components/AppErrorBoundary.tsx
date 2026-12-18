import { useEffect, useState, type ComponentType, type ErrorInfo, type ReactNode } from 'react'
import { ErrorBoundary as RclErrorBoundary } from '@vrooli/react-component-library/ErrorBoundary/1'
import { ErrorState } from '@vrooli/react-component-library/ErrorState/1'
import { Button } from '@vrooli/react-component-library/Button/2'
import { copyToClipboard } from '@/lib/clipboard'

type Failure = { error: Error; info: ErrorInfo }
type FallbackProps = { error: Error; resetError: () => void }
type Props = { children: ReactNode; fallback?: ComponentType<FallbackProps> }

export function AppErrorBoundary({ children, fallback: CustomFallback }: Props) {
  const [failure, setFailure] = useState<Failure | null>(null)
  const [copied, setCopied] = useState(false)

  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), 2000)
    return () => window.clearTimeout(timer)
  }, [copied])

  const resetError = () => {
    setFailure(null)
    setCopied(false)
  }
  const reportError = (error: Error, info: ErrorInfo) => {
    console.error('🚨 Error Boundary Caught:', error)
    console.error('📍 Component Stack:', info.componentStack)
    setFailure({ error, info })
  }
  const copyReport = async () => {
    if (!failure) return
    const { error, info } = failure
    try {
      await copyToClipboard(JSON.stringify({
        timestamp: new Date().toISOString(),
        error: { name: error.name, message: error.message, stack: error.stack },
        componentStack: info.componentStack,
        userAgent: navigator.userAgent,
        url: window.location.href,
      }, null, 2))
      setCopied(true)
    } catch (copyError) {
      console.error('Failed to copy error report:', copyError)
    }
  }

  if (failure) {
    const { error } = failure
    if (CustomFallback) return <CustomFallback error={error} resetError={resetError} />
    return <ErrorState
      title="Oops! Something went wrong"
      message="The application encountered an unexpected error. Don't worry, your data is safe."
      detail={`${error.name}: ${error.message}${error.stack ? `\n\n${error.stack}` : ''}`}
      detailLabel="Error details"
      actions={<>
        <Button type="button" onClick={resetError}>Try Again</Button>
        <Button type="button" variant="secondary" onClick={copyReport}>{copied ? 'Copied!' : 'Copy Error Report'}</Button>
        <Button type="button" variant="secondary" onClick={() => window.location.reload()}>Refresh Page</Button>
      </>}
    />
  }

  return <RclErrorBoundary onError={reportError}>{children}</RclErrorBoundary>
}

export function useErrorHandler() {
  return (error: Error, errorInfo?: ErrorInfo) => {
    console.error('🚨 Error caught by hook:', error)
    if (errorInfo) console.error('📍 Error info:', errorInfo)
  }
}

export function withErrorBoundary<P extends object>(
  Component: ComponentType<P>,
  fallback?: ComponentType<FallbackProps>,
) {
  const WrappedComponent = (props: P) => <AppErrorBoundary fallback={fallback}><Component {...props} /></AppErrorBoundary>
  WrappedComponent.displayName = `withErrorBoundary(${Component.displayName || Component.name})`
  return WrappedComponent
}

export { AppErrorBoundary as ErrorBoundary }
