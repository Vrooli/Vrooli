import { useCallback, useState } from "react";
import { useToastActions } from "@vrooli/react-component-library/ToastManager/1";

interface UseCodeCopyReturn {
  /** Whether the code was recently copied */
  copied: boolean;
  /** Copy the code to clipboard */
  copyCode: () => void;
}

/**
 * Hook for copying code to clipboard with toast feedback.
 */
export function useCodeCopy(code: string): UseCodeCopyReturn {
  const [copied, setCopied] = useState(false);
  const toast = useToastActions();

  const copyCode = useCallback(() => {
    void (async () => {
      try {
        await navigator.clipboard.writeText(code);
        setCopied(true);
        toast.push({ title: "Copied to clipboard", tone: "success" });

        // Reset copied state after 2 seconds
        setTimeout(() => setCopied(false), 2000);
      } catch {
        toast.push({ title: "Failed to copy", tone: "error" });
      }
    })();
  }, [code, toast]);

  return { copied, copyCode };
}
