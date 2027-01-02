import { useEffect } from "react";
import { useSearchParams } from "react-router-dom";
import { useOverlays } from "../state/overlays";

/** The query parameter focus and stop notifications open the app with. */
export const FOCUS_PARAM = "focus";

/**
 * Opens the focus scope when the URL carries `?focus=1`, then drops the
 * parameter in place (replace, not push) so Back and reloads don't reopen it.
 * Call it after the shell's page-change reset so the reset can't close it.
 */
export function useFocusDeepLink(): void {
  const [params, setParams] = useSearchParams();
  const { setFocusOpen } = useOverlays();
  const wanted = params.get(FOCUS_PARAM) === "1";
  useEffect(() => {
    if (!wanted) return;
    setFocusOpen(true);
    setParams((current) => {
      const next = new URLSearchParams(current);
      next.delete(FOCUS_PARAM);
      return next;
    }, { replace: true });
  }, [wanted, setFocusOpen, setParams]);
}
