import { useQueryClient } from "@tanstack/react-query";
import { AppState, type App } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { useState } from "react";
import { prepareWorkspacePage } from "../adapters/openWorkspace";
import { LOCAL } from "../api/answer";
import { useApi } from "../api/context";
import { t } from "../i18n";
import { reason } from "../lib/refusal";
import { useKey, useRefresh } from "./useLibrary";
import { useNotice } from "./useNotice";

type Shareable = Pick<App, "id" | "name">;

/** Opens the published shared workspace of an app on the selected other computer. Never local. */
export function useOpenShared(): { sharing: boolean; openShared: (app: Shareable) => Promise<void> } {
  const api = useApi();
  const say = useNotice();
  const refresh = useRefresh();
  const client = useQueryClient();
  const detailKey = useKey("app");
  const [sharing, setSharing] = useState(false);

  const openShared = async (app: Shareable): Promise<void> => {
    if (api.target === LOCAL) {
      say({ text: t("open.sharedFailed", { name: app.name, reason: t("open.sharedLocal") }) });
      return;
    }
    const page = prepareWorkspacePage();
    setSharing(true);
    try {
      const { url, desktopWindow, state } = await api.openShared(app.id);
      // A shared workspace is a published HTTPS page, never a local desktop launch.
      if (desktopWindow || state !== AppState.ON) throw new Error(t("open.sharedUnavailable"));
      const address = publishedAddress(url);
      if (!address) throw new Error(t("open.sharedBadAddress"));
      if (!page.show(address)) say({ text: t("open.sharedReady", { name: app.name }), link: { label: t("act.open"), href: address } });
      await refresh();
    } catch (error) {
      page.close();
      say({ text: t("open.sharedFailed", { name: app.name, reason: reason(error) }) });
      // A grant can expire between the detail read and the open request.
      await client.invalidateQueries({ queryKey: [...detailKey, app.id] });
    } finally {
      setSharing(false);
    }
  };

  return { sharing, openShared };
}

/** Published links are HTTPS and carry no credentials. */
function publishedAddress(value: string): string | undefined {
  try {
    const address = new URL(value);
    if (address.protocol !== "https:" || address.username || address.password) return undefined;
    return address.href;
  } catch {
    return undefined;
  }
}
