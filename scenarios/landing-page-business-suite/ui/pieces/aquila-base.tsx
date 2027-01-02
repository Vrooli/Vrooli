// Aquila's own session list, messages, terminal, device frame and launcher with invented sessions. The entry is aquila.tsx.
import { createRef, useEffect, useMemo, useRef, useState } from "react";
import { Terminal } from "@xterm/xterm";
import { ArrowUp, MessageSquareText, Mic, Paperclip, TerminalSquare } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import SessionSidebar from "@app/components/SessionSidebar";
import { MessageRow } from "@app/components/messages/MessageRow";
import { WorkSpanRow } from "@app/components/messages/WorkSpanRow";
import { DeviceFrame } from "@app/components/terminal/DeviceFrame";
import MachinePicker from "@app/components/launcher/MachinePicker";
import { AgentRail } from "@app/components/launcher/AgentRail";
import { FOLLOWER_ENCLOSURE_Z } from "@app/hooks/terminal/useFollowerViewportLayout";
import { screenAperture } from "@app/lib/followerViewport";
import { DEVICE_GEOMETRY } from "@app/lib/deviceGeometry";
import { buildOriginBucketedNavigation } from "@app/lib/workspaceNavigation";
import { useWorkspaceStore } from "@app/stores/useWorkspaceStore";
import { useSessionActivityStore } from "@app/stores/useSessionActivityStore";
import { useConversationStore } from "@app/stores/useConversationStore";
import { TERMINAL_THEMES } from "@app/consts/config";
import type { ConversationEvent } from "@app/api/conversation";
import horizon from "@app/components/launcher/horizon-wide.webp";

export const reduced = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
export const none = () => {};
const ago = (min: number) => new Date(Date.now() - min * 60_000).toISOString();

export type Session = { id: string; name: string; group: string | null; color: string; agent: string; state: string; text: string; at: number; unread?: boolean };
const SESSIONS: Session[] = [
  { id: "s1", name: "Fix the checkout retry", group: "g1", color: "#7dd3fc", agent: "claude", state: "working", text: "Retries now share one request key. Running the payment tests again.", at: 1 },
  { id: "s2", name: "Photo import, phase two", group: "g1", color: "#7dd3fc", agent: "codex", state: "working", text: "Thumbnails build in a queue. 1,204 of 3,000 done.", at: 3 },
  { id: "s3", name: "Write the release notes", group: null, color: "#f0abfc", agent: "claude", state: "waiting", text: "Should I name the two people who reported this?", at: 8, unread: true },
  { id: "s4", name: "Tidy the settings page", group: null, color: "#fdba74", agent: "opencode", state: "idle", text: "Done. Six files changed, tests pass.", at: 26, unread: true },
  { id: "s5", name: "Read last night’s logs", group: null, color: "#a7f3d0", agent: "grok", state: "idle", text: "Two warnings, both from the same timer.", at: 51 },
];

function seed(list = SESSIONS) {
  const panes = list.map(s => ({ sessionId: s.id, name: s.name, headerColor: s.color, themeId: "default", fontSize: 13, groupId: s.group, supportsMessagesView: true, manuallyUnread: false }));
  const groups = [{ id: "g1", name: "Shop", color: "#7dd3fc", isCollapsed: false }];
  useWorkspaceStore.setState({ panes, groups, sidebarOriginTab: "ui", sidebarSortMode: "manual", tabContextMenu: null } as never);
  useSessionActivityStore.setState({ activities: Object.fromEntries(list.map(s => [s.id, { state: s.state, source: "hook", confidence: 1, since: ago(s.at), harness: s.agent, ...(s.state === "waiting" ? { prompt: { kind: "question", text: s.text, options: [], answerable: true } } : {}) }])) } as never);
  useConversationStore.setState({ sessions: Object.fromEntries(list.map(s => [s.id, { events: [event(s.id + "e", "assistant", s.text, s.at, 5)], cursor: { lastSeenSequence: s.unread ? 4 : 5, lastListenedSequence: 0 }, unreadCount: s.unread ? 1 : 0, hydrated: true, status: "loaded" }])) } as never);
  return { panes, groups };
}
/** A clock time last night. The story on the page and the times in the app agree. */
const night = (h: number, m: number) => { const d = new Date(); d.setHours(h, m, 0, 0); if (d.getTime() > Date.now() || h > 12) d.setDate(d.getDate() - 1); return Math.round((Date.now() - d.getTime()) / 60_000); };
export function event(id: string, role: "assistant" | "user", text: string, minutes: number, sequence: number, more: Partial<ConversationEvent> = {}): ConversationEvent {
  return { id, sessionId: "s1", source: "claude_hook", role, text, speechParagraphs: [text], summarized: false, createdAt: ago(minutes), occurredAt: ago(minutes), sequence, deliveryState: "delivered", ttsState: "none", consumptionState: "seen", kind: "message", author: role === "user" ? "human" : "agent", ...more } as ConversationEvent;
}

export function Sidebar({ active = "s1", list = SESSIONS, onPick }: { active?: string; list?: Session[]; onPick?: (id: string, name: string) => void }) {
  const [current, setCurrent] = useState(active);
  useEffect(() => setCurrent(active), [active]);
  const data = useMemo(() => seed(list), [list]);
  const buckets = useMemo(() => buildOriginBucketedNavigation({ ...data, activePane: current, originBySession: Object.fromEntries(list.map(s => [s.id, "ui"])), viewModes: Object.fromEntries(list.map(s => [s.id, "messages"])),
    conversationSessions: useConversationStore.getState().sessions } as never), [data, current]);
  const ref = useMemo(() => createRef<HTMLElement>(), []);
  const pick = (id: string) => { setCurrent(id); onPick?.(id, list.find(s => s.id === id)?.name ?? ""); };
  return <SessionSidebar buckets={buckets} containerRef={ref} isMobile={false} mobileOpen={false} onCloseMobile={none} onActivatePane={pick} onClosePane={none} onDeletePanePermanently={none} onNewTerminal={none} onOpenLauncher={none} onNewSessionInGroup={none} onStartRole={none} onHandoffToRole={none} onOpenRoleMenu={none} />;
}

const STORY = [
  event("e1", "user", "Checkout sometimes charges twice when the first request times out. Find out why and fix it. I’m going to bed.", night(22, 51), 1),
  event("w1", "assistant", "", night(23, 20), 2, { kind: "work", work: { fromSequence: 2, toSequence: 40, toolCalls: 31, toolResults: 31, reasoning: 6, context: 2, startedAt: ago(night(22, 52)), endedAt: ago(night(23, 34)) } }),
  event("e2", "assistant", "Found it. The retry builds a **new request key**, so the payment service sees two orders.\n\n- `retry.ts` makes the key inside the loop\n- The timeout is shorter than the service’s slowest reply\n\nI’ll move the key outside the loop and add a test that times out on purpose.", night(23, 35), 41),
  event("w2", "assistant", "", night(0, 10), 42, { kind: "work", work: { fromSequence: 42, toSequence: 110, toolCalls: 58, toolResults: 58, reasoning: 11, context: 0, startedAt: ago(night(23, 36)), endedAt: ago(night(0, 47)) } }),
  event("e3", "assistant", "Fixed and tested.\n\n| Check | Before | After |\n| --- | --- | --- |\n| Charges after a timeout | 2 | **1** |\n| Payment tests | 46 of 47 | **48 of 48** |\n\nThe change is on `fix/checkout-retry`. I haven’t merged it.", night(0, 48), 111),
];

export function Messages({ story = STORY, count = story.length, fontSize = 14 }: { story?: ConversationEvent[]; count?: number; fontSize?: number }) {
  const [open, setOpen] = useState<string | null>(null);
  const context = (e: ConversationEvent) => ({ event: e, sessionId: "s1", readOnly: true, copied: false, isPlaintext: false, isAudioLoading: false, isTtsSpeaking: false, activeSpeakingEventId: null, summarizeLevel: "off", selectedVersion: "original", summarizingEventId: null, getSummarizeError: () => null, onClearSummarizeError: none, onToggleSummarized: none, onChangeLevel: none, onCopy: none, onPlayFromHere: none, onToggleRenderMode: none }) as never;
  const links = { onLinkClick: (_h: string, e: { preventDefault(): void }) => e.preventDefault(), onFileReferenceClick: none, onMermaidOpen: none };
  return <div className="flex flex-col gap-1 p-2 md:p-3">{story.slice(0, count).map((e, i) => <div key={e.id} className="aq-row">
    {e.kind === "work" ? <WorkSpanRow sessionId="s1" event={e as never} previousAt={story[i - 1]?.createdAt} nextAt={story[i + 1]?.createdAt} expanded={open === e.id} onToggle={id => setOpen(o => o === id ? null : id)} {...links as never} />
      : <MessageRow actionContext={context(e)} fontSize={fontSize} isFocused={false} isSearchFocused={false} isDimmed={false} coarsePointer={false} tapRevealed={false} actionsOpen={false} actionsOrigin={null} onOpenActions={none} onCloseActions={none} getPressHandlers={() => ({ onPointerDown: none, onPointerCancel: none, onContextMenu: none })} {...links as never} />}
  </div>)}</div>;
}

const c = (code: string, text: string) => `\x1b[${code}m${text}\x1b[0m`;
const DIM = "38;5;245", LIME = "38;2;214;255;63", CYAN = "38;2;125;211;252", GREEN = "38;2;134;239;172", RED = "38;2;252;165;165", BOLD = "1";
const SCREEN = (cols = 80) => [
  `${c(DIM, ">")} Checkout sometimes charges twice. Find out why and fix it.`, "",
  `${c(LIME, "●")} I’ll start with the retry path.`, "",
  `${c(CYAN, "●")} ${c(BOLD, "Read")}(src/checkout/retry.ts)`, `  ${c(DIM, "⎿  84 lines")}`,
  `${c(CYAN, "●")} ${c(BOLD, "Search")}(pattern: "requestKey")`, `  ${c(DIM, "⎿  6 matches in 3 files")}`, "",
  `${c(LIME, "●")} The key is made inside the loop, so each retry is a new order.`, "",
  `${c(CYAN, "●")} ${c(BOLD, "Update")}(src/checkout/retry.ts)`,
  `  ${c(DIM, "⎿")}  ${c("48;2;72;28;36;" + RED, "41 - const key = newRequestKey();".padEnd(Math.min(46, cols - 14)))}`,
  `     ${c("48;2;20;58;40;" + GREEN, "28 + const key = order.requestKey;".padEnd(Math.min(46, cols - 14)))}`, "",
  `${c(CYAN, "●")} ${c(BOLD, "Bash")}(npm test -- payments)`, `  ${c(DIM, "⎿")}  ${c(GREEN, "✓ 48 passed")} ${c(DIM, "(3.1s)")}`, "",
  `${c(LIME, "●")} Fixed. One charge after a timeout. Nothing is merged yet.`,
];

/** A real terminal. `lines` is how much of the session has been printed. */
export function Term({ lines = 19, fontSize = 13, cols, className }: { lines?: number; fontSize?: number; cols?: number; className?: string }) {
  const host = useRef<HTMLDivElement>(null), term = useRef<Terminal | null>(null), written = useRef(0);
  useEffect(() => {
    const el = host.current; if (!el) return;
    const t = new Terminal({ fontSize, fontFamily: '"Web Console JetBrains Mono", ui-monospace, monospace', theme: { ...TERMINAL_THEMES["slate-ocean"].colors, cursor: "#d6ff3f" }, cursorBlink: true, disableStdin: true, scrollback: 200, lineHeight: 1.25, convertEol: true, allowTransparency: true });
    const fit = () => {
      const core = (t as unknown as { _core: { _renderService: { dimensions: { css: { cell: { width: number; height: number } } } } } })._core._renderService?.dimensions.css.cell;
      if (!core?.width || !el.clientWidth) return;
      t.resize(cols ?? Math.max(20, Math.floor(el.clientWidth / core.width)), Math.max(6, Math.floor(el.clientHeight / core.height)));
    };
    const start = () => { if (term.current) return; t.open(el); term.current = t; written.current = 0; fit(); print(); };
    const print = () => { while (written.current < target.current) { t.write((written.current ? "\r\n" : "") + SCREEN(t.cols)[written.current]); written.current++; } };
    printer.current = () => { if (!term.current) return; if (target.current < written.current) { t.reset(); written.current = 0; } print(); };
    void document.fonts.load(`${fontSize}px "Web Console JetBrains Mono"`).then(start, start);
    const seen = new ResizeObserver(() => { if (term.current) { fit(); } }); seen.observe(el);
    return () => { seen.disconnect(); t.dispose(); term.current = null; };
  }, [fontSize, cols]);
  const target = useRef(lines), printer = useRef<() => void>(none);
  target.current = lines;
  useEffect(() => { printer.current(); }, [lines]);
  return <div ref={host} aria-label="Sample agent session" role="img" className={className} style={{ width: "100%", height: "100%", overflow: "hidden" }} />;
}

/** The composer from the bottom of a session. */
function Composer({ value = "", placeholder = "Reply to Claude", onSend }: { value?: string; placeholder?: string; onSend?: (text: string) => void }) {
  const [text, setText] = useState(value);
  useEffect(() => setText(value), [value]);
  const send = () => { if (!text.trim()) return; onSend?.(text); setText(""); };
  return <div className="wc-chrome-surface border-t border-wc-default p-2"><div className="flex items-center gap-1.5 rounded-2xl border border-wc-default bg-wc-surface-input p-1.5">
    <IconButton size="sm" surface="ghost" aria-label="Attach a file"><Paperclip /></IconButton>
    <input className="min-w-0 flex-1 bg-transparent text-[15px] text-wc-text-primary outline-none placeholder:text-wc-text-muted" aria-label={placeholder} placeholder={placeholder} value={text} onChange={e => setText(e.target.value)} onKeyDown={e => { if (e.key === "Enter") send(); }} />
    <IconButton size="sm" surface="ghost" aria-label="Speak"><Mic /></IconButton>
    <button type="button" aria-label="Send" onClick={send} className="grid h-9 w-9 place-items-center rounded-full bg-wc-accent text-wc-accent-fg"><ArrowUp size={18} /></button>
  </div></div>;
}

export function Workspace({ view = "messages", count, lines, height = 620, sidebar = true, title: given }: { view?: "messages" | "terminal"; count?: number; lines?: number; height?: number | string; sidebar?: boolean; title?: string }) {
  const [mode, setMode] = useState(view), [title, setTitle] = useState(given ?? SESSIONS[0].name);
  const scroller = useRef<HTMLDivElement>(null);
  useEffect(() => setMode(view), [view]);
  useEffect(() => { const el = scroller.current; if (el) el.scrollTo({ top: el.scrollHeight, behavior: "smooth" }); }, [count]);
  return <div className="flex overflow-hidden bg-wc-surface-base text-wc-text-primary" style={{ height }}>
    {sidebar && <div className="hidden h-full w-[290px] shrink-0 md:flex [&>*]:!w-full"><Sidebar onPick={(_id, name) => setTitle(name)} /></div>}
    <div className="flex min-w-0 flex-1 flex-col">
      <div className="wc-chrome-surface wc-chrome-fg flex h-12 shrink-0 items-center gap-1.5 border-b border-wc-default px-3">
        <span className="min-w-0 flex-1 truncate text-sm font-medium">{title}</span>
        <IconButton size="sm" surface="ghost" aria-label="Show messages" aria-pressed={mode === "messages"} onClick={() => setMode("messages")}><MessageSquareText /></IconButton>
        <IconButton size="sm" surface="ghost" aria-label="Show terminal" aria-pressed={mode === "terminal"} onClick={() => setMode("terminal")}><TerminalSquare /></IconButton>
      </div>
      <div ref={scroller} className="min-h-0 flex-1 overflow-auto">{mode === "messages" ? <Messages count={count} /> : <div className="h-full p-3" style={{ background: "#0f172a" }}><Term lines={lines} /></div>}</div>
      <Composer />
    </div>
  </div>;
}

/** A session held by a phone, as the desktop shows it. */
export function Device({ archetype = "phone", height = 560, lines, onTakeOver, caption = true, view = "terminal", count }: { archetype?: keyof typeof DEVICE_GEOMETRY; height?: number; lines?: number; onTakeOver?: () => void; caption?: boolean; view?: "terminal" | "messages"; count?: number }) {
  const g = DEVICE_GEOMETRY[archetype], h = height - (caption ? 52 : 0), width = h * g.width / g.height, a = screenAperture(archetype, "full");
  return <div className="relative mx-auto isolate" style={{ width, height }} data-caption={caption}>
    <style>{`[data-caption=false] [data-testid^=device-caption]{display:none}`}</style>
    <div className="absolute overflow-hidden" style={{ left: a.x * width, top: a.y * h, width: a.width * width, height: a.height * h, borderRadius: g.screenRadius / g.width * width, background: "#0f172a", padding: view === "terminal" ? "44px 10px 20px" : "40px 0 0", zIndex: FOLLOWER_ENCLOSURE_Z + 1 }}>
      {view === "terminal" ? <Term lines={lines} fontSize={Math.max(8, Math.round(width / 34))} /> : <div className="flex h-full flex-col"><div className="min-h-0 flex-1 overflow-auto"><Messages count={count} fontSize={13} /></div><Composer /></div>}
    </div>
    <DeviceFrame archetype={archetype} chromeTier="full" rect={{ x: 0, y: 0, width, height: h, fontSize: 13, scale: 1 }} keyboardShare={0} captionOffset={10} leaderDevice="iPhone" gridCols={47} gridRows={41} kbOpen={false} paneTheme={{ background: "#0f172a", foreground: "#e2e8f0" }} onTakeOver={onTakeOver ?? none} />
  </div>;
}

export const AGENTS = [["claude", "Claude"], ["codex", "Codex"], ["opencode", "OpenCode"], ["grok", "Grok"], ["agy", "Antigravity"]] as const;
const usage = (agentId: string, windows: [number, number, number][]) => ({ targetId: "t", agentId, match: "verified", reason: "", source: "sample", observedAt: ago(1), windows: windows.map(([windowMinutes, usedPercent, left]) => ({ pool: "main", windowMinutes, usedPercent, resetsAt: new Date(Date.now() + left * 60_000).toISOString(), observedAt: ago(1) })) });
const USAGE = { claude: usage("claude", [[300, 34, 141], [10080, 61, 3010]]), codex: usage("codex", [[300, 12, 222], [10080, 88, 1500]]), opencode: null, grok: null, agy: null };

const MACHINES = [
  { id: "local", kind: "local", name: "Studio PC", label: "Studio PC", os: "linux", arch: "amd64", available: true, state: "dispatchable" },
  { id: "book", kind: "bridge", name: "MacBook", label: "MacBook", os: "darwin", arch: "arm64", available: true, state: "dispatchable" },
  { id: "cloud", kind: "bridge", name: "Cloud box", label: "Cloud box", os: "linux", arch: "amd64", available: true, state: "dispatchable" },
];
/** Choosing where a new session runs, and which agent runs it. */
export function Launcher({ onChoose, art = true, machines = false }: { onChoose?: (id: string) => void; art?: boolean; machines?: boolean }) {
  const [selected, setSelected] = useState("claude"), [where, setWhere] = useState("local");
  return <div className="overflow-hidden bg-wc-surface-base pb-4 text-wc-text-primary">
    {art && <img alt="" src={horizon} className="block h-40 w-full object-cover" style={{ maskImage: "linear-gradient(black 74%, transparent)" }} />}
    <h3 className="px-4 pb-3 pt-2 text-lg font-semibold">New session</h3>
    {machines && <div className="px-4 pb-3"><MachinePicker targets={MACHINES as never} selectedId={where} onSelect={setWhere} /></div>}
    <AgentRail cards={AGENTS.map(([agentID, label]) => ({ agentID, key: agentID, label, command: agentID, state: "ready", fromCatalogue: true })) as never} targetKind="local" selectedAgentId={selected} onSelect={id => { setSelected(id); onChoose?.(id); }} disabled={false} usages={USAGE as never} usageLoading={false} slots={2} declaredWindows={() => 0} needsAction={() => false} />
  </div>;
}

