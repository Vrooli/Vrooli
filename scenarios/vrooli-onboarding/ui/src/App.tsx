import type { Transport } from "@connectrpc/connect";
import { SetupStanding } from "@vrooli/proto-types/vrooli-onboarding/v1/setup/setup_pb";
import { LOCAL } from "./api/answer";
import { Instead } from "./components/pieces/controls";
import { Awaiting } from "./components/pieces/words";
import { useOverview } from "./hooks/useLibrary";
import { useSetup } from "./hooks/useSetup";
import { ApiProvider } from "./providers/ApiProvider";
import { AppShell } from "./components/layout/AppShell";
import { ChangeProvider } from "./providers/ChangeProvider";
import { NoticeProvider } from "./providers/NoticeProvider";
import { PictureProvider } from "./providers/PictureProvider";
import { WorldProvider } from "./providers/WorldProvider";
import { t } from "./i18n";
import { missingCatalog } from "./lib/refusal";
import { useHere } from "./lib/router";
import { screenFor } from "./screens";

/** Start both reads together. An interrupted first setup can have no rooms
 * either. Until we know, avoid flashing the empty home and its navigation. */
function useEntry(atHome: boolean, first: boolean) {
  const overview = useOverview();
  const setup = useSetup(atHome);
  // Both reads can fail on the same missing files. One retry should restore
  // both, without asking the person to repair the same problem twice.
  if (atHome && (missingCatalog(overview.error) || missingCatalog(setup.error))) {
    const error = missingCatalog(overview.error) ? overview.error : setup.error;
    return <Awaiting query={{ error, refetch: () => Promise.all([overview.refetch(), setup.refetch()]) }} />;
  }
  if (first && missingCatalog(overview.error)) return <Awaiting query={overview} />;
  if (!atHome) return;
  // Keep this observer mounted through a failed read and its retry. Mounting
  // Home only on failure would immediately start the failed query again.
  if (!overview.data) return <Awaiting query={overview} />;
  if (!overview.data.computer?.canChange || overview.data.rooms.length) return;
  if (!setup.data) return <Awaiting query={setup} />;
  if (setup.data.standing === SetupStanding.NEW) return <Instead to="/welcome" />;
}

/** One address, one screen, on one computer. */
function CurrentScreen() {
  const { path, target, from } = useHere();
  const { screen, params, key } = screenFor(path);
  const entry = useEntry(path === "/" && target === LOCAL, !!screen.first);
  return (
    <AppShell place={typeof screen.place === "function" ? screen.place(from) : screen.place} title={t(screen.title)} wide={screen.wide} first={screen.first || !!entry} sky={screen.sky} screenKey={`${target} ${key}`}>
      {entry ?? screen.show(params)}
    </AppShell>
  );
}

export function App({ transport, picture }: { transport: Transport; picture?: React.ComponentProps<typeof PictureProvider>["load"] }) {
  return (
    <ApiProvider transport={transport}>
      <NoticeProvider>
        <WorldProvider>
          <PictureProvider load={picture}>
            <ChangeProvider>
              <CurrentScreen />
            </ChangeProvider>
          </PictureProvider>
        </WorldProvider>
      </NoticeProvider>
    </ApiProvider>
  );
}
