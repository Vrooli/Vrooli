import { Component, useState, useEffect, type ComponentType, type ErrorInfo, type ReactNode } from 'react'
import { copyToClipboard } from '@/lib/clipboard'

type Failure = { error: Error; info: ErrorInfo }
type FallbackProps = { error: Error; resetError: () => void }
type Props = { children: ReactNode; fallback?: ComponentType<FallbackProps> }

class ErrorCatcher extends Component<{
  children: ReactNode
  onError: (error: Error, info: ErrorInfo) => void
  resetKey: number
}, { failed: boolean }> {
  state = { failed: false }
  static getDerivedStateFromError() { return { failed: true } }
  componentDidCatch(error: Error, info: ErrorInfo) { this.props.onError(error, info) }
  componentDidUpdate(previous: { resetKey: number }) {
    if (previous.resetKey !== this.props.resetKey && this.state.failed) this.setState({ failed: false })
  }
  render() {
    return this.state.failed ? null : this.props.children
  }
}

export function AppErrorBoundary({ children, fallback: CustomFallback }: Props) {
  const [failure, setFailure] = useState<Failure | null>(null)
  const [copied, setCopied] = useState(false)
  const [resetKey, setResetKey] = useState(0)

  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), 2000)
    return () => window.clearTimeout(timer)
  }, [copied])

  const resetError = () => {
    setFailure(null)
    setCopied(false)
    setResetKey(value => value + 1)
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
    return <main role="alert" className="pm-app-error">
      <section>
        <p className="pm-worlds-eyebrow">Worlds / Recovery</p>
        <h1>Oops! Something went wrong</h1>
        <p>The application encountered an unexpected error. Don’t worry, your data is safe.</p>
        <details>
          <summary>Error details</summary>
          <pre>{`${error.name}: ${error.message}${error.stack ? `

${error.stack}` : ''}`}</pre>
        </details>
        <div>
          <button type="button" className="pm-worlds-button" onClick={resetError}>Try Again</button>
          <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => { void copyReport() }}>{copied ? 'Copied!' : 'Copy Error Report'}</button>
          <button type="button" className="pm-worlds-button" data-variant="quiet" onClick={() => window.location.reload()}>Refresh Page</button>
        </div>
      </section>
    </main>
  }

  return <ErrorCatcher onError={reportError} resetKey={resetKey}>{children}</ErrorCatcher>
}

export function useErrorHandler() {
  return (error: Error, errorInfo?: ErrorInfo) => {
    console.error('🚨 Error caught by hook:', error)
    if (errorInfo) console.error('📍 Error info:', errorInfo)
  }
}

export function withErrorBoundary<P extends object>(
  Wrapped: ComponentType<P>,
  fallback?: ComponentType<FallbackProps>,
) {
  const Bound = (props: P) => <AppErrorBoundary fallback={fallback}><Wrapped {...props} /></AppErrorBoundary>
  Bound.displayName = `withErrorBoundary(${Wrapped.displayName || Wrapped.name})`
  return Bound
}

export { AppErrorBoundary as ErrorBoundary }
