import { initIframeBridgeChild } from "@vrooli/iframe-bridge";
import ReactDOM from "react-dom/client";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { FileList } from "../src/components/FileList";
import "../src/design-tokens.css";
import "../src/styles.css";

// The isolated capture entry mounts the production panel. All inputs are local
// fixtures and no action callback can touch an index, worktree or queue.
const scenarioPath = "scenarios/example/README.md";
const packagePath = "packages/example/index.ts";
const grouped = new URLSearchParams(location.search).get("view") === "grouped";
const noAction = () => {};
if (window.top !== window.self) initIframeBridgeChild({ appId: "git-control-tower" });
const root = document.getElementById("root");
if (root) ReactDOM.createRoot(root).render(
  <QueryClientProvider client={new QueryClient()}>
    <BaseStyles />
    <main className="gct-mobile-shell text-slate-50" aria-label="Changes panel experience fixture">
      <div className="gct-mobile-content">
        <FileList
          fillHeight
          files={{ staged: [], conflicts: [], untracked: [], unstaged: [scenarioPath, packagePath] }}
          fileViewMode={grouped ? "grouped" : "flat"}
          groupingAvailable
          resolvedGroups={[
            { key: "contract:scenario:example", id: "example", kind: "scenario", source: "contract", label: "Example scenario", root: "scenarios/example/", files: [scenarioPath] },
            { key: "contract:package:example", id: "example", kind: "package", source: "contract", label: "Example package", root: "packages/example/", files: [packagePath] },
          ]}
          runIndex={new Map([[scenarioPath, {runId: "example-run", owner: "Fixture agent"}]])}
          selectionKey={({path, staged}) => `${staged}:${path}`}
          onSelectFile={noAction} onStageFile={noAction} onUnstageFile={noAction}
          onDiscardFile={noAction} onIgnoreFile={noAction} onStageAll={noAction} onUnstageAll={noAction}
          isStaging={false} isDiscarding={false} isIgnoring={false}
          confirmingDiscard={null} confirmingIgnore={null} onConfirmDiscard={noAction} onConfirmIgnore={noAction}
        />
      </div>
    </main>
  </QueryClientProvider>,
);
