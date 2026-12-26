import { useState } from "react";
import { createRoot } from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import AccountSection from "../../src/components/settings/AccountSection";
import TerminalLauncher from "../../src/components/TerminalLauncher";
import { useWorkspaceStore } from "../../src/stores/useWorkspaceStore";
import { localeReady } from "../../src/i18n";
import "../../src/design-tokens.css";
import "../../src/styles.css";

const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
const workspace = document.getElementById("root")!.dataset.workspace!;
const startLauncher = location.search === "?launcher";
const target = {
  id: "local", kind: "local" as const, label: "This machine", available: true, state: "dispatchable" as const,
  readiness: [{ key: "capability:claude", label: "Claude Code", passed: true, detail: "", state: "ready" as const }],
};
const shortcuts = [{ agentId: "claude", label: "Claude Code", command: "claude" }];
// The account page connects this computer through the live workspace the
// browser has open, exactly as on a phone over the tunnel.
useWorkspaceStore.setState({ activePane: workspace, panes: [{ sessionId: workspace, name: "Terminal" }] } as never);

function Fixture() {
  const [launcher, setLauncher] = useState(startLauncher);
  const [account, setAccount] = useState(!startLauncher);
  return <QueryClientProvider client={client}>
    <BaseStyles />
    <div hidden={account}>
      <TerminalLauncher open={launcher} accountWorkspace={workspace}
        onResumeAccount={() => { setLauncher(true); setAccount(true); }} onClose={() => {}} availableTargets={[target]} shortcuts={shortcuts}
        folders={[{ target: target.id, path: "/work/gallery" }]}
        onOpenAccount={() => setAccount(true)} settingsOpen={account}
        onLaunch={() => { document.body.dataset.launchRequested = "yes"; }} />
    </div>
    {account && <main style={{ padding: 16, maxWidth: 640, margin: "auto" }}>
      {launcher && <button style={{ minHeight: 44 }} onClick={() => setAccount(false)}>Back to models</button>}
      <AccountSection />
    </main>}
  </QueryClientProvider>;
}

void localeReady.then(() => createRoot(document.getElementById("root")!).render(<Fixture />));
