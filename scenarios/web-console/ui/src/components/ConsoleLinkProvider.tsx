import { useCallback, useMemo, useState, type ReactNode } from "react";
import { useNavigate } from "react-router-dom";
import { ConsoleLinks, type LinkDestination } from "../lib/consoleLinks";
import type { TerminalLinkActivation } from "../lib/terminalFileLinks";
import {
  parseApprovalsDeepLink,
  useApprovalsStore,
} from "../stores/useApprovalsStore";
import { getLinkDestinations } from "../api/linkDestinations";
import { useActionQuery } from "../lib/actionQueries";
import TerminalLinkMenu from "./TerminalLinkMenu";
import { useFilePreviewDeepLinkStore } from "../stores/useFilePreviewDeepLinkStore";

const noDestinations: LinkDestination[] = [];
export function ConsoleLinkProvider({ children }: { children: ReactNode }) {
  const { data: destinations = noDestinations } = useActionQuery({
    queryKey: ["console-link-destinations"],
    queryFn: ({ signal }) => getLinkDestinations(signal),
    meta: { operation: "integrations.scenario_link.get" },
    staleTime: 60_000,
    refetchInterval: 120_000,
    retry: false,
  });
  const [choice, choose] = useState<TerminalLinkActivation>();
  const route = useNavigate();
  const navigate = useCallback(
    (path: string) => {
      const url = new URL(path, window.location.origin);
      const intent = parseApprovalsDeepLink(url.search);
      if (intent.open)
        useApprovalsStore.getState().requestOpen(intent.decisionId);
      else
        void route({
          pathname: url.pathname,
          search: url.search,
          hash: url.hash,
        });
    },
    [route],
  );
  const links = useMemo(
    () => ({ destinations, choose, navigate }),
    [destinations, navigate],
  );
  return (
    <ConsoleLinks.Provider value={links}>
      {children}
      {choice && (
        <TerminalLinkMenu
          activation={choice}
          onOpenFile={useFilePreviewDeepLinkStore.getState().request}
          onClose={() => choose(undefined)}
        />
      )}
    </ConsoleLinks.Provider>
  );
}
