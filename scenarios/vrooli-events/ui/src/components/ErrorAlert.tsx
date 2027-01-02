// DOC: docs/internal/ERROR-SEMANTICS.md
// DOC: docs/internal/COHERENCE-NOTES.md
import { AlertCircle, RefreshCw, WifiOff } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { categorizeError } from "../lib/errors";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

interface ErrorAlertProps {
  error: Error;
  onRetry?: () => void;
  compact?: boolean;
}

export function ErrorAlert({ error, onRetry, compact }: ErrorAlertProps) {
  const { category, userMessage, guidance } = categorizeError(error);
  const Icon = category === "connection" ? WifiOff : AlertCircle;

  if (compact) {
    return (
      <div className="flex items-center gap-2 rounded-lg border border-[var(--color-danger-border)] bg-[var(--color-danger-subtle)] px-3 py-2 text-xs text-[var(--color-danger-foreground)]">
        <Icon className="h-3.5 w-3.5 shrink-0" />
        <span>{userMessage}</span>
        {onRetry && (
          <RclButton type="submit" onClick={onRetry} className="ml-auto text-[var(--color-danger-foreground)] underline hover:text-[var(--color-danger-foreground)]">
            Retry
          </RclButton>
        )}
      </div>
    );
  }

  return (
    <div className="rounded-xl border border-[var(--color-danger-border)] bg-[var(--color-danger-subtle)] p-4">
      <div className="flex items-start gap-3">
        <Icon className="mt-0.5 h-5 w-5 shrink-0 text-[var(--color-danger)]" />
        <div className="flex-1">
          <p className="text-sm font-medium text-[var(--color-danger-foreground)]">{userMessage}</p>
          <p className="mt-1 text-xs text-[var(--color-muted-foreground)]">{guidance}</p>
        </div>
        {onRetry && (
          <Button size="sm" variant="outline" onClick={onRetry} shape="pill">
            <RefreshCw className="mr-1.5 h-3.5 w-3.5" />
            Retry
          </Button>
        )}
      </div>
    </div>
  );
}
