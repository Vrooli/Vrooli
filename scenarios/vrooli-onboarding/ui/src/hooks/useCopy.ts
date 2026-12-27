import { t } from "../i18n";
import { useNotice } from "./useNotice";

/** Puts text on the clipboard and says so, or says that the browser did not allow it. */
export function useCopy(): (text: string) => Promise<void> {
  const say = useNotice();
  return async (text) => {
    try {
      await navigator.clipboard.writeText(text);
      say({ text: t("copy.done") });
    } catch {
      say({ text: t("copy.failed") });
    }
  };
}
