import { useEffect, useState, type ErrorInfo, type ReactNode } from "react";
import { ErrorBoundary as RclErrorBoundary } from "@vrooli/react-component-library/ErrorBoundary/1";
import { Button } from "@vrooli/react-component-library/Button/2";

interface Props {
  children: ReactNode;
  onReload?: () => void;
}

export function AppErrorBoundary({ children, onReload }: Props) {
  const [failure, setFailure] = useState<{ error: Error; stale: boolean } | null>(null);

  useEffect(() => {
    const onPreloadError = (event: Event) => {
      event.preventDefault();
      setFailure({ error: new Error("A UI module changed after this tab was opened."), stale: true });
    };
    window.addEventListener("vite:preloadError", onPreloadError);
    return () => window.removeEventListener("vite:preloadError", onPreloadError);
  }, []);

  const reportError = (error: Error, info: ErrorInfo) => {
    console.error("[ErrorBoundary] Uncaught render error:", error, info.componentStack);
    setFailure({
      error,
      stale: /ChunkLoadError|Loading chunk|Failed to fetch dynamically imported module|Importing a module script failed/i.test(error.message),
    });
  };
  const reload = () => onReload ? onReload() : window.location.reload();
  const resetPreferences = () => {
    try {
      const keys = Array.from({ length: localStorage.length }, (_, index) => localStorage.key(index));
      keys.forEach((key) => {
        if (key !== "gct.commitMessage" && (key?.startsWith("gct.") || key?.startsWith("gct-"))) {
          localStorage.removeItem(key);
        }
      });
    } catch {
      // Storage failures never authorize clearing unrelated data.
    }
    window.location.replace(window.location.pathname);
  };
  const fallback = failure ? (
    <section role="alert" className="flex min-h-full items-center justify-center bg-slate-950 p-6 font-sans text-slate-200">
      <div className="w-full max-w-md text-center">
        <h1 className="mb-3 text-xl font-semibold">
          {failure.stale ? "An updated UI is available" : "Something went wrong"}
        </h1>
        <p className="mb-6 text-sm text-slate-400">
          {failure.stale
            ? "Reload to load the updated interface. Saved proposal drafts and commit messages are kept."
            : "The interface could not finish rendering. Reload first. Reset UI preferences only if the problem continues; saved messages are kept."}
        </p>
        <div className="mb-6 flex justify-center gap-3">
          <Button type="button" onClick={reload}>{failure.stale ? "Reload updated UI" : "Reload"}</Button>
          {!failure.stale && <Button type="button" variant="secondary" onClick={resetPreferences}>Reset UI preferences &amp; reload</Button>}
        </div>
        <details className="rounded-md border border-slate-800 bg-slate-900 p-3 text-left">
          <summary className="cursor-pointer text-xs text-slate-500">Error details</summary>
          <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap break-words text-[11px] text-red-400">
            {failure.error.message}{failure.error.stack && `\n\n${failure.error.stack}`}
          </pre>
        </details>
      </div>
    </section>
  ) : undefined;

  if (failure) return fallback;
  return <RclErrorBoundary onError={reportError}>{children}</RclErrorBoundary>;
}

export { AppErrorBoundary as ErrorBoundary };
