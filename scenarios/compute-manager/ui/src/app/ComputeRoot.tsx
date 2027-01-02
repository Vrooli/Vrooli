import { ComputeProvider, localeFor, useCompute, type ComputeProviderProps } from "@vrooli/compute-ui";
import { useCallback, useEffect, type ReactNode } from "react";
import { useLocation, useNavigate } from "react-router-dom";

import { returned } from "../account/keyPage";
import { getCurrentLocale, useTranslation } from "../i18n";
import { AppPanel } from "../panels/AppPanel";
import { paths } from "./paths";
import type { Start } from "./start";

/** Opens the account a person was at before they went to type its key. */
function KeyReturn() {
  const { open } = useCompute();
  const { pathname, search } = useLocation();
  const navigate = useNavigate();
  useEffect(() => {
    const back = returned(search);
    if (!back) return;
    navigate(`${pathname}${back.search}`, { replace: true });
    open({ kind: "app", name: "account", id: back.providerId, ...(back.option ? { option: back.option } : {}) });
  }, [navigate, open, pathname, search]);
  return null;
}

/** Connects the shared panels to this app's pages, words and services. */
export function ComputeRoot({ start, children }: { start: Start; children: ReactNode }) {
  const navigate = useNavigate();
  useTranslation(); // Draws everything again when the language changes.
  const go = useCallback<ComputeProviderProps["go"]>((place, options) => {
    switch (place.to) {
      case "url":
        window.open(place.href, "_blank", "noopener");
        break;
      case "computer":
        navigate(paths.computer(place.id), options);
        break;
      // These open as this app's own panels. Without one, their page is Accounts, and an agent's question is on the first.
      case "account":
      case "watcher":
        navigate(paths.accounts, options);
        break;
      case "ask":
        navigate(paths.home, options);
        break;
      default:
        navigate(paths[place.to], options);
    }
  }, [navigate]);
  return (
    <ComputeProvider
      clients={start.clients}
      locale={localeFor(getCurrentLocale())}
      go={go}
      appPanel={(panel) => <AppPanel panel={panel} />}
      {...(start.clock ? { clock: start.clock } : {})}
      {...(start.timeZone ? { timeZone: start.timeZone } : {})}
      {...(start.panels ? { startWith: start.panels } : {})}
    >
      <KeyReturn />
      {children}
    </ComputeProvider>
  );
}
