import type { Transport } from "@connectrpc/connect";
import { ApiProvider } from "./api/context";
import { AppShell } from "./components/layout/AppShell";
import { ChangeProvider } from "./hooks/useChange";
import { NoticeProvider } from "./hooks/useNotice";
import { PictureProvider } from "./hooks/usePicture";
import { WorldProvider } from "./hooks/useWorld";
import { t } from "./i18n";
import { useHere } from "./lib/router";
import { screenFor } from "./screens";

/** One address, one screen, on one computer. */
function CurrentScreen() {
  const { path, target, from } = useHere();
  const { screen, params, key } = screenFor(path);
  return (
    <AppShell place={typeof screen.place === "function" ? screen.place(from) : screen.place} title={t(screen.title)} wide={screen.wide} first={screen.first} sky={screen.sky} screenKey={`${target} ${key}`}>
      {screen.show(params)}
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
