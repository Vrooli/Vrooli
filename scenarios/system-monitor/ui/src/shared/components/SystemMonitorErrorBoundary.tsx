import { useEffect, useState } from 'react';
import type { ErrorInfo, ReactNode } from 'react';
import { Copy, Check, RefreshCw } from 'lucide-react';
import { ErrorBoundary as RclErrorBoundary } from '@vrooli/react-component-library/ErrorBoundary/1';
import { writeClipboardText } from '@vrooli/react-component-library/CopyIconButton/1';
import { Button } from '@vrooli/react-component-library/Button/2';
import { ActionButton } from './ActionButton';
import { CopyByHand } from './CopyByHand';

interface Props {
  children: ReactNode;
  fallback?: ReactNode;
  onError?: (error: Error, errorInfo: ErrorInfo) => void;
}

interface Failure {
  error: Error;
  info: ErrorInfo;
}

export function SystemMonitorErrorBoundary({ children, fallback, onError }: Props) {
  const [failure, setFailure] = useState<Failure | null>(null);
  const [copied, setCopied] = useState(false);
  const [byHand, setByHand] = useState<string>();
  const [retryCount, setRetryCount] = useState(0);

  useEffect(() => {
    if (!copied) return;
    const timeout = window.setTimeout(() => { setCopied(false); }, 2000);
    return () => { window.clearTimeout(timeout); };
  }, [copied]);

  const capture = (error: Error, info: ErrorInfo) => {
    setFailure({ error, info });
    onError?.(error, info);
  };

  const copyError = async () => {
    if (!failure) return;
    const details = [
      'System Monitor - Error Report',
      `Time: ${new Date().toISOString()}`,
      `Retry Count: ${retryCount}`,
      `Error Message: ${failure.error.message}`,
      `Error Stack:\n${failure.error.stack || 'No stack trace available'}`,
      `Component Stack:\n${failure.info.componentStack}`,
      `Browser Info:\n- User Agent: ${navigator.userAgent}\n- URL: ${window.location.href}\n- Timestamp: ${Date.now()}`,
    ].join('\n\n');
    if (await writeClipboardText(details)) setCopied(true);
    else setByHand(details);
  };

  return (
    <>
      <RclErrorBoundary
        onError={capture}
        onRetry={() => {
          setFailure(null);
          setCopied(false);
          setByHand(undefined);
          setRetryCount(count => count + 1);
        }}
        fallback={fallback}
        showDiagnostics={process.env.NODE_ENV === 'development'}
        title="System Error"
        message={<>This view could not be shown. Retry, or reload if the problem continues.<br />{failure?.error.message || 'Unknown error occurred'}</>}
      >
        {children}
      </RclErrorBoundary>
      {failure && fallback === undefined && (
        <div className="system-monitor-error-actions">
          {process.env.NODE_ENV === 'development' && (
            <details>
              <summary>Development details</summary>
              <pre>{`Retry count: ${retryCount}\n\nError stack:\n${failure.error.stack ?? 'No stack trace available'}\n\nComponent stack:\n${failure.info.componentStack}`}</pre>
            </details>
          )}
          <ActionButton type="button" onClick={() => { void copyError(); }}>
            {copied ? <Check size={16} /> : <Copy size={16} />}
            {copied ? 'Copied!' : 'Copy error'}
          </ActionButton>
          <Button type="button" variant="secondary" size="sm" shape="square" onClick={() => { window.location.reload(); }}>
            <RefreshCw size={16} /> Reload page
          </Button>
          {byHand && <CopyByHand text={byHand} label="Error report to copy" />}
        </div>
      )}
    </>
  );
}
