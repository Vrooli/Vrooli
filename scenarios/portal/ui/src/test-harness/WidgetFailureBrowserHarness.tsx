import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { useState } from "react";
import { createRoot } from "react-dom/client";
import { create } from "@bufbuild/protobuf";
import { ApplicationSchema } from "@vrooli/proto-types/portal/v1/surfaces/surfaces_pb";
import "../i18n";
import { selectors } from "../consts/selectors";
import { ScenarioApplicationWidget } from "../features/surfaces/ScenarioApplicationWidget";
import { ScenarioViewerFrame } from "../features/surfaces/ScenarioViewerFrame";
import { ChatAccountProvider } from "../features/chat/ChatAccount";

function Harness() {
  const [draft, setDraft] = useState("");
  const [sent, setSent] = useState("");
  const [mode, setMode] = useState<"owner" | "guard">("owner");
  const [viewerAttempt, setViewerAttempt] = useState(0);
  const params = new URLSearchParams(window.location.search);
  const ownerWidgetPort = params.get("ownerWidgetPort");
  const ownerViewerPort = params.get(mode === "guard" ? "guardViewerPort" : "ownerViewerPort");
  if (!ownerWidgetPort || !/^\d+$/.test(ownerWidgetPort) || !ownerViewerPort || !/^\d+$/.test(ownerViewerPort)) return <p role="alert">Missing local owner ports</p>;

  const target = {
    application: create(ApplicationSchema, {
      scenario: "local-failure-fixture",
      label: "Local failure fixture",
      runtimeState: "running",
    }),
    url: `http://localhost:${ownerWidgetPort}/`,
    variant: "live" as const,
  };
  const viewerUrl = `http://localhost:${ownerViewerPort}/${mode === "owner" && viewerAttempt ? `?attempt=${viewerAttempt}` : ""}`;

  return <ChatAccountProvider>
    <main>
    <h1>Portal app widget local failure contract</h1>
    <ScenarioApplicationWidget
      target={target}
      onExpand={() => { document.querySelector("[data-testid=viewer-route]")!.textContent = "Viewer route remains available"; }}
      onOpen={() => { document.querySelector("[data-testid=direct-route]")!.textContent = target.url; }}
    />
    <ScenarioViewerFrame scenario="local-failure-fixture" src={viewerUrl} title="Local owner viewer" variant="live" />
    <RclButton type="button" data-testid="switch-to-owner-outage" onClick={() => setViewerAttempt(value => value + 1)}>Simulate owner viewer navigation</RclButton>
    <RclButton type="button" data-testid="switch-to-guarded-failure" onClick={() => setMode("guard")}>Switch to guarded request failure</RclButton>
    <section aria-label="Local fake chat">
      <label htmlFor="chat-draft">Chat draft</label>
      <RclTextarea id="chat-draft" data-testid={selectors.chat.composerInput} value={draft} onChange={event => setDraft(event.target.value)} />
      <RclButton type="button" data-testid={selectors.chat.sendButton} onClick={() => setSent(draft)} disabled={!draft.trim()}>Send local test message</RclButton>
      <p role="status" data-testid="chat-send-status">{sent ? `Sent locally: ${sent}` : "No local message sent"}</p>
    </section>
    <output data-testid="viewer-route">Viewer route not opened</output>
    <output data-testid="direct-route">Owner route not opened</output>
    </main>
  </ChatAccountProvider>;
}

createRoot(document.getElementById("root")!).render(<Harness />);
