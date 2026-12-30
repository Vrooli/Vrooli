// Phone and desk, one browser tab, dictation and files.
import { useEffect, useRef, useState } from "react";
import AgentMark from "@app/components/launcher/AgentMark";
import VoiceMicButton from "@app/components/VoiceMicButton";
import { BrowserAccessPrompt } from "@app/features/desktop/BrowserAccessPrompt";
import { browserAccessChanged } from "@app/api/browserAccess";
import { FileViewer, createManifestPreviewSource, useFilePreviewController } from "@vrooli/file-viewer";
import { requestTab } from "./aquila-answers";
import { Device, Messages, Term, event, none } from "./aquila-base";

/** One session, two screens. The pane shows the phone while the phone holds it; Take over refits it here. */
export function Pane({ owner = "phone", height = 620, onOwner }: { owner?: "phone" | "desk"; height?: number; onOwner?: (owner: "phone" | "desk") => void }) {
  const [mine, setMine] = useState(owner);
  useEffect(() => setMine(owner), [owner]);
  const set = (o: "phone" | "desk") => { setMine(o); onOwner?.(o); };
  return <div className="flex flex-col overflow-hidden text-wc-text-primary" style={{ height, background: "#0f172a" }}>
    <div className="wc-chrome-surface wc-chrome-fg flex h-12 shrink-0 items-center gap-2 border-b border-wc-default px-4"><AgentMark mark="claude" /><span className="min-w-0 flex-1 truncate text-sm font-medium">Fix the checkout retry</span>{mine === "desk" && <button type="button" onClick={() => set("phone")} className="min-h-11 rounded-lg px-3 text-[13px] font-semibold text-wc-accent">Back to the phone</button>}</div>
    <div className="relative min-h-0 flex-1">{mine === "phone" ? <div className="grid h-full place-items-center"><Device height={height - 72} onTakeOver={() => set("desk")} /></div> : <div className="h-full p-4"><Term fontSize={14} /></div>}</div>
  </div>;
}

const TAB_STORY = [event("b1", "user", "Does the order page look right after the fix?", 9, 1), event("b2", "assistant", "I can check, but I need to see it. May I look at the **Shop admin** tab?", 8, 2)];
/** Aquila's own request for one browser tab. Declining and approving both run the shipped component. */
export function Tab() {
  const [asked, setAsked] = useState(0), box = useRef<HTMLDivElement>(null), [empty, setEmpty] = useState(false);
  useEffect(() => { requestTab(); const t = window.setTimeout(() => browserAccessChanged(), 30); return () => window.clearTimeout(t); }, [asked]);
  useEffect(() => {
    const el = box.current; if (!el) return;
    const look = () => setEmpty(!el.querySelector("section")), seen = new MutationObserver(look), t = window.setTimeout(look, 900);
    seen.observe(el, { childList: true, subtree: true });
    return () => { seen.disconnect(); window.clearTimeout(t); };
  }, []);
  return <div className="overflow-hidden bg-wc-surface-base text-wc-text-primary"><div ref={box}><BrowserAccessPrompt sessionId="s1" /></div>
    {empty && <div className="flex min-h-[82px] items-center gap-3 border-b border-wc-default bg-wc-surface-raised px-4 text-sm text-wc-text-secondary"><span className="flex-1">Nothing is shared. The agent carries on without your browser.</span><button type="button" className="min-h-11 px-3 font-semibold text-wc-accent" onClick={() => setAsked(n => n + 1)}>Ask again</button></div>}
    <Messages story={TAB_STORY} /></div>;
}

const WORDS = "Rename the sale banner to Winter, and check it still fits on a phone.".split(" ");
/** Dictation. The words arrive as they would while speaking. */
export function Voice() {
  const [state, setState] = useState<"idle" | "live" | "done">("idle"), [n, setN] = useState(0), [level, setLevel] = useState(0);
  useEffect(() => {
    if (state !== "live") return;
    const words = window.setInterval(() => setN(k => Math.min(WORDS.length, k + 1)), 230), loud = window.setInterval(() => setLevel(.25 + Math.random() * .7), 90);
    return () => { window.clearInterval(words); window.clearInterval(loud); setLevel(0); };
  }, [state]);
  useEffect(() => { if (n >= WORDS.length) setState("done"); }, [n]);
  return <div className="bg-wc-surface-base p-3 text-wc-text-primary"><div className="flex items-end gap-2 rounded-2xl border border-wc-default bg-wc-surface-input p-2">
    <p className="min-h-[76px] flex-1 px-3 py-2 text-[19px] leading-snug" aria-live="polite" style={{ color: n ? undefined : "rgb(var(--wc-text-muted))" }}>{n ? WORDS.slice(0, n).join(" ") : "Press the microphone to see it work."}</p>
    <VoiceMicButton supported isPreparing={false} isRecording={state === "live"} isTranscribing={false} error={null} audioLevel={level} size="lg" onStart={() => { setN(0); setState("live"); }} onStop={() => setState("done")} />
  </div></div>;
}

const FILES = [
  { path: "release-notes.md", kind: "markdown", mimeType: "text/markdown", text: "# Version 2.4\n\nTwo things people asked for, and one they will only notice when it is gone.\n\n- **One charge, always.** A slow payment no longer goes through twice.\n- **Photos load sooner.** All 212 product photos are now WebP. The originals are kept.\n- **Faster search.** 18,240 pages, indexed again.\n\n> Still to do: decide whether to thank the two people who reported the charge.\n" },
  { path: "retry.diff", kind: "diff", mimeType: "text/x-diff", text: "--- a/src/checkout/retry.ts\n+++ b/src/checkout/retry.ts\n@@ -26,8 +26,8 @@ export async function pay(order: Order) {\n   const limit = 3;\n+  const key = order.requestKey;\n   for (let attempt = 1; attempt <= limit; attempt++) {\n-    const key = newRequestKey();\n     const answer = await send(order, key);\n     if (answer.ok) return answer;\n     await wait(attempt * 400);\n   }\n   return failed(order);\n" },
  { path: "photo-sizes.csv", kind: "csv", mimeType: "text/csv", text: "photo,before_kb,after_kb,saved\nkettle.jpg,1946,640,67%\nlamp.jpg,1126,410,64%\nstool.jpg,2458,905,63%\nmug.jpg,870,322,63%\nclock.jpg,1512,498,67%\nrug.jpg,3205,1190,63%\n" },
] as const;
const files = createManifestPreviewSource({ scope: "sample", files: FILES.map(f => ({ path: f.path, url: "sample:" + f.path, kind: f.kind, mimeType: f.mimeType, sizeBytes: f.text.length })), fetch: (async (u: string) => new Response(FILES.find(f => "sample:" + f.path === String(u))?.text ?? "")) as never });
/** The file viewer beside a conversation. */
export function Files({ file = "release-notes.md", height = 460, onCodeSelect }: { file?: string; height?: number; onCodeSelect?: () => void }) {
  const [open, setOpen] = useState(file), controller = useFilePreviewController(files);
  useEffect(() => { void controller.openPreview(open); }, [open]);
  return <div className="flex flex-col overflow-hidden bg-wc-surface-base text-wc-text-primary md:flex-row" style={{ height }}>
    <div className="flex shrink-0 gap-1 overflow-x-auto border-b border-wc-default bg-wc-surface-raised p-2 md:w-56 md:flex-col md:border-b-0 md:border-e" role="group" aria-label="Files">{FILES.map(f => <button key={f.path} type="button" aria-pressed={open === f.path} onClick={() => {
      if (open === f.path) return;
      setOpen(f.path);
      if (f.kind === "diff") onCodeSelect?.();
    }} className={`min-h-11 shrink-0 rounded-lg px-3 text-start font-mono text-[13px] ${open === f.path ? "bg-wc-accent/15 text-wc-accent" : "text-wc-text-secondary hover:text-wc-text-primary"}`}>{f.path}</button>)}</div>
    <div className="relative min-h-0 min-w-0 flex-1 [&>*]:!w-full [&>*]:h-full"><FileViewer source={files} controller={controller} onClose={none} presentation="dock" showFocusToggle={false} showPath={false} /></div>
  </div>;
}
