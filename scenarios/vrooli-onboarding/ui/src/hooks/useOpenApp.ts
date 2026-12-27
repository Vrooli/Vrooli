import type { App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { reason } from "../lib/refusal";
import { useRefresh } from "./useLibrary";
import { useNotice } from "./useNotice";

/** Opens an app in its own window, and wakes it first when it sleeps. */
export function useOpenApp(): { opening: boolean; open: (app: App) => Promise<void> } {
  const api = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const [opening, setOpening] = useState(false);

  const open = async (app: App): Promise<void> => {
    // A window may only be opened by the press itself, so it opens empty and gets its address later.
    const page = window.open("", "_blank");
    setOpening(true);
    try {
      const { url } = await api.open(app.id);
      if (!/^https?:/.test(new URL(url, window.location.href).protocol)) throw new Error(t("open.badAddress"));
      if (page) {
        page.opener = null;
        page.location.replace(url);
      } else say({ text: t("open.ready", { name: app.name }), link: { label: t("act.open"), href: url } });
      await refresh();
    } catch (error) {
      page?.close();
      say({ text: t("open.failed", { name: app.name, reason: reason(error) }) });
    } finally {
      setOpening(false);
    }
  };
  return { opening, open };
}
