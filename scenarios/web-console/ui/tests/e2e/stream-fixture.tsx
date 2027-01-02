import { useState } from "react";
import { createRoot } from "react-dom/client";
import { useGlobalEventStream } from "../../src/hooks/useGlobalEventStream";
import { useConversationStore } from "../../src/stores/useConversationStore";
import { useLiveStreamStore } from "../../src/stores/useLiveStreamStore";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import MessagesPane from "../../src/components/MessagesPane";
import ArchiveDrawer from "../../src/components/ArchiveDrawer";
import { i18n, setLocale } from "../../src/i18n";
import { LibraryStringsProvider, useLocale } from "@vrooli/react-component-library/useLocale/1";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";
import "../../src/design-tokens.css";
import "../../src/styles.css";

const sessionId = new URLSearchParams(location.search).get("session") ?? "browser-session";
const noop = () => {};
function Probe() {
  useGlobalEventStream({ activeSessionId: sessionId, sessionIds: [sessionId] });
  const session = useConversationStore(state => state.sessions[sessionId]);
  const generation = useLiveStreamStore(state => state.connectedGeneration);
  return (
    <main data-capture={session?.capture.state} data-reason={session?.capture.reasonCode} data-generation={generation} data-gap={Boolean(session?.hasSequenceGap)} style={{height: "100dvh"}}>
      <MessagesPane sessionId={sessionId} onPlayFromHere={noop} onPlayEvent={noop}
        activeSpeakingEventId={null} isTtsSpeaking={false} summarizeLevel="moderate"
        selectedVersionForEvent={() => "active"} summarizingEventId={null}
        getSummarizeError={() => null} onClearSummarizeError={noop} onToggleSummarized={noop}
        onChangeLevel={noop} playbackFocusRequest={null} />
    </main>
  );
}

function LocaleReadout() { return <output>{useLocale()}</output>; }

function LocaleProbe() {
  return <>
    <LocaleReadout />
    {(["en", "ja", "ar"] as const).map(code =>
      <button key={code} onClick={() => void setLocale(code)}>{code}</button>)}
    <LibraryStringsProvider translate={(key, fallback) => i18n.t(key, {defaultValue: fallback})}>
      <SearchInput appearance="toolbar" placeholder="Long placeholder for a narrow toolbar" />
    </LibraryStringsProvider>
  </>;
}

function ArchiveProbe() {
  const timed = location.search === "?archive=timing";
  const [open, setOpen] = useState(!timed);
  return open ? <ArchiveDrawer open activeSessionId={null} onClose={noop} onReopened={noop} onSendToComposer={noop} />
    : <button id="open-archive" onClick={() => setOpen(true)}>Open archive</button>;
}

createRoot(document.getElementById("root")!).render(
  <QueryClientProvider client={new QueryClient()}>
    <BaseStyles />
    {location.search === "?locale" ? <LocaleProbe /> : new URLSearchParams(location.search).has("archive")
      ? <ArchiveProbe />
      : <Probe />}
  </QueryClientProvider>
);
