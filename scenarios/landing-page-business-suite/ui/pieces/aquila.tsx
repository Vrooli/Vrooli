// The Aquila pieces a page can mount. Every component is the shipped one; every session is invented.
import "./aquila-answers";
import type { ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import "@app/i18n";
import { FileViewerHost } from "@app/components/FileViewerHost";
import { Device, Launcher, Messages, Sidebar, Term, Workspace } from "./aquila-base";
import { Evening } from "./aquila-evening";
import { LiveBrowser } from "./aquila-browser";
import { Files, Pane, Tab, Voice } from "./aquila-more";
import "@app/design-tokens.css";
import "@vrooli/file-viewer/styles.css";
import "@app/styles.css";
import "@xterm/xterm/css/xterm.css";

const client = new QueryClient({ defaultOptions: { queries: { enabled: false, retry: false } } });
const wrap = <P extends object>(Piece: (p: P) => ReactNode) => (props: P) => <LibraryStringsProvider translate={(_k: string, f: string) => f}><BaseStyles /><QueryClientProvider client={client}><MemoryRouter><FileViewerHost><Piece {...props} /></FileViewerHost></MemoryRouter></QueryClientProvider></LibraryStringsProvider>;
export default {
  workspace: wrap(Workspace), sidebar: wrap(Sidebar), messages: wrap(Messages), terminal: wrap(Term), device: wrap(Device), launcher: wrap(Launcher),
  evening: wrap(Evening), browser: wrap(LiveBrowser), pane: wrap(Pane), tab: wrap(Tab), voice: wrap(Voice), files: wrap(Files),
};
