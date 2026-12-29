import { type App, AppState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { LOCAL } from "../api/answer";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { reason } from "../lib/refusal";
import { useRefresh } from "./useLibrary";
import { useNotice } from "./useNotice";

type Openable = Pick<App, "id" | "name" | "eligibility">;

/** Opens an app in its own window, and wakes it first when it sleeps. */
export function useOpenApp(): { opening: boolean; desktop: boolean; open: (app: Openable, desktopWindow?: boolean) => Promise<void> } {
  const api = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const [opening, setOpening] = useState(false);

  const local = api.target === LOCAL && window.desktop?.openInstalledApp;
  const open = async (app: Openable, needsDesktop = Boolean(app.eligibility)): Promise<void> => {
    // A browser without the local desktop bridge cannot present the window.
    // Refuse before waking a process or opening a blank browser tab.
    if (needsDesktop && !local) {
      say({ text: t("open.desktop") });
      return;
    }
    // The browser case needs to open during the button press.

    const page = local ? null : window.open("", "_blank");
    setOpening(true);
    try {
      const { url, desktopWindow, state } = await api.open(app.id);
      if (desktopWindow) {
        page?.close();
        if (!local || state !== AppState.ON || url) throw new Error(t("open.desktop"));
        await local(app.id);
        await refresh();
        return;
      }
      if (!url || !/^https?:/.test(new URL(url, window.location.href).protocol)) throw new Error(t("open.badAddress"));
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
  return { opening, open, desktop: Boolean(local) };
}
