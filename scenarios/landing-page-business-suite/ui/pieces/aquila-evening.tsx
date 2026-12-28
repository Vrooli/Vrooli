// Handing over the evening's work: pick an agent, send a job, and watch it think, answer and use a browser.
import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowUp } from "lucide-react";
import AgentMark from "@app/components/launcher/AgentMark";
import { AGENTS, Messages, Sidebar, event, reduced, type Session } from "./aquila-base";
import { LiveBrowser } from "./aquila-browser";

type Job = { id: string; name: string; ask: string; reply: string; tools: number; browser?: boolean; agent?: string };
type Life = { tools: number; words: number; browser: boolean; done: boolean };
const NEW: Life = { tools: 0, words: 0, browser: false, done: false };
const TONIGHT: Session[] = [
  { id: "t1", name: "Clean up old avatars", group: "g1", color: "#7dd3fc", agent: "opencode", state: "waiting", text: "Nobody links to these. Delete them?", at: 6, unread: true },
  { id: "t2", name: "Pricing page copy", group: "g1", color: "#7dd3fc", agent: "claude", state: "idle", text: "Done. Two versions, side by side.", at: 34 },
  { id: "t3", name: "Rebuild the search index", group: null, color: "#a7f3d0", agent: "codex", state: "idle", text: "Finished. 18,240 pages indexed.", at: 71 },
];
const ASKED: Record<string, string> = { t1: "Find avatars nobody uses. Ask me before you delete anything.", t2: "Give me two versions of the pricing intro.", t3: "Rebuild the search index with the new pages." };
const PRICING = "Both are in `drafts/pricing.md`.\n\n- **A** starts with the free download\n- **B** starts with what a plan adds\n\nI would use A. It answers the first question people ask.";
const at = (h: number, m: number) => { const d = new Date(); d.setHours(h, m, 0, 0); return d.toISOString(); };
const labels = Object.fromEntries(AGENTS) as Record<string, string>;
/** The reply so far. Half-written bold and code marks are closed so the text never flickers. */
function written(text: string, words: number) {
  const parts = text.split(/(?<=\s)/); if (words >= parts.length) return text;
  let out = parts.slice(0, words).join("");
  if ((out.match(/\*\*/g)?.length ?? 0) % 2) out = out.trimEnd() + "**";
  if ((out.match(/`/g)?.length ?? 0) % 2) out = out.trimEnd() + "`";
  return out;
}

export function Evening({ jobs = [], height = 640, auto = false, onHand }: { jobs?: Job[]; height?: number | string; auto?: boolean; onHand?: (job: Job) => void }) {
  const [agent, setAgent] = useState("claude"), [handed, setHanded] = useState<Job[]>([]), [active, setActive] = useState("t2"), [life, setLife] = useState<Record<string, Life>>({});
  const [draft, setDraft] = useState(""), [sending, setSending] = useState(false), scroller = useRef<HTMLDivElement>(null), timers = useRef<number[]>([]), touched = useRef(false), root = useRef<HTMLDivElement>(null);
  useEffect(() => () => timers.current.forEach(t => window.clearTimeout(t)), []);
  const later = (ms: number, f: () => void) => { timers.current.push(window.setTimeout(f, reduced() ? 0 : ms)); };
  const change = (id: string, p: Partial<Life> | ((l: Life) => Partial<Life>)) => setLife(all => { const l = all[id] ?? NEW; return { ...all, [id]: { ...l, ...(typeof p === "function" ? p(l) : p) } }; });
  const list = useMemo<Session[]>(() => [...handed.map((j, i) => { const l = life[j.id] ?? NEW; return { id: j.id, name: j.name, group: "g1", color: "#7dd3fc", agent: j.agent!, state: l.done ? "idle" : "working", text: l.words ? written(j.reply, l.words) : l.browser ? "Using the browser." : "Reading the project.", at: i }; }).reverse(), ...TONIGHT], [handed, JSON.stringify(handed.map(j => [life[j.id]?.done, (life[j.id]?.words ?? 0) >> 2, life[j.id]?.browser]))]);
  const current = handed.find(j => j.id === active), now = current ? life[current.id] ?? NEW : NEW, title = list.find(s => s.id === active)?.name ?? "";
  const story = useMemo(() => {
    const say = (id: string, role: "user" | "assistant", text: string, m: number, more = {}) => event(id, role, text, 0, m, { createdAt: at(21, m), occurredAt: at(21, m), source: (current?.agent ?? "claude") + "_hook", ...more } as never);
    if (!current) {
      const s = TONIGHT.find(x => x.id === active) ?? TONIGHT[1];
      return [say(s.id + "u", "user", ASKED[s.id], 2), say(s.id + "a", "assistant", s.id === "t2" ? PRICING : s.text, 8, { source: s.agent + "_hook" })];
    }
    const m = 10 + handed.indexOf(current);
    return [say(current.id + "u", "user", current.ask, m),
      ...(now.tools > 0 ? [say(current.id + "w", "assistant", "", m, { kind: "work", work: { fromSequence: 2, toSequence: 2 + now.tools, toolCalls: now.tools, toolResults: now.tools, reasoning: 1, context: 0, startedAt: at(21, m), endedAt: at(21, m + 1) } })] : []),
      ...(now.words > 0 ? [say(current.id + "a", "assistant", written(current.reply, now.words), m + 1)] : [])];
  }, [active, current, now, handed]);
  useEffect(() => { const el = scroller.current; if (el) el.scrollTop = el.scrollHeight; }, [story, now.browser]);

  const speak = (job: Job) => {
    const total = job.reply.split(/(?<=\s)/).length;
    const word = () => { change(job.id, l => ({ words: Math.min(total, l.words + 1), done: l.words + 1 >= total })); if (++said < total) later(46 + (said % 5) * 9, word); };
    let said = 0;
    if (reduced()) change(job.id, { words: total, done: true }); else later(280, word);
  };
  const begin = (job: Job) => {
    const mine = { ...job, agent };
    setHanded(h => [...h, mine]); setActive(job.id); setDraft(""); setSending(false); onHand?.({ ...mine, agent: labels[agent] });
    if (reduced()) { change(job.id, { tools: job.tools, browser: !!job.browser }); speak(job); return; }
    if (job.browser) { later(420, () => change(job.id, { tools: 1 })); later(900, () => change(job.id, { browser: true })); return; }
    const ticks = Math.min(14, job.tools);
    for (let i = 1; i <= ticks; i++) later(380 + i * 120, () => change(job.id, { tools: Math.round(job.tools * i / ticks) }));
    later(380 + ticks * 120, () => speak(job));
  };
  // The chosen job is typed into the box, then sent, so it is clear that the visitor said it.
  const hand = (job: Job) => {
    if (sending) return; touched.current = true;
    if (reduced()) return begin(job);
    setSending(true); const n = 16;
    for (let i = 1; i <= n; i++) later(i * 24, () => setDraft(job.ask.slice(0, Math.ceil(job.ask.length * i / n))));
    later(n * 24 + 190, () => begin(job));
  };
  const finished = useRef(new Set<string>());
  const watch = (job: Job) => (n: number, of: number) => { change(job.id, { tools: n + 1 }); if (n >= of - 1 && !finished.current.has(job.id)) { finished.current.add(job.id); speak(job); } };
  // Nobody has touched it a moment after it arrives: show the first job by itself.
  useEffect(() => {
    if (!auto || reduced() || !root.current) return;
    let t = 0; const io = new IntersectionObserver(es => { window.clearTimeout(t); if (es.at(-1)!.isIntersecting) t = window.setTimeout(() => { io.disconnect(); if (!touched.current && jobs[0]) hand(jobs[0]); }, 1300); }, { threshold: .6 });
    io.observe(root.current); return () => { io.disconnect(); window.clearTimeout(t); };
  }, [auto]);

  const left = jobs.filter(j => !handed.some(h => h.id === j.id));
  const send = () => { const text = draft.trim(); if (text && !sending) { touched.current = true; begin({ id: "own" + handed.length, name: text.slice(0, 40), ask: text, reply: "On it. I’ll leave the result here for the morning.", tools: 6 }); } };
  const side = now.browser && current;
  return <div ref={root} onPointerDown={() => { touched.current = true; }} className="flex flex-col overflow-hidden bg-wc-surface-base text-wc-text-primary md:flex-row" style={{ height }}>
    <style>{`@keyframes aq-in{from{opacity:0;transform:translateY(14px) scale(.985)}}.aq-row{animation:aq-in .42s cubic-bezier(.2,.9,.3,1)}.aq-list{transition:width .55s cubic-bezier(.3,.9,.3,1),opacity .3s}.aq-side{animation:aq-side .6s cubic-bezier(.2,.9,.3,1)}@keyframes aq-side{from{opacity:0;transform:translateX(60px)}}.aq-job{animation:aq-in .4s both}@media(prefers-reduced-motion:reduce){.aq-row,.aq-side,.aq-job{animation:none}.aq-list{transition:none}}`}</style>
    <div className="aq-list hidden h-full shrink-0 overflow-hidden md:block" style={{ width: side ? 0 : 280, opacity: side ? 0 : 1 }} inert={side ? "" : undefined as never}><div className="flex h-full w-[280px] [&>*]:!w-full"><Sidebar list={list} active={active} onPick={id => { touched.current = true; setActive(id); }} /></div></div>
    <div className="order-2 flex min-h-0 min-w-0 flex-1 flex-col md:order-1">
      <div className="wc-chrome-surface wc-chrome-fg flex h-12 shrink-0 items-center gap-1.5 border-b border-wc-default px-4">{current && <AgentMark mark={current.agent as never} />}<span className="min-w-0 flex-1 truncate text-sm font-medium">{title}</span>{side && now.done && <button type="button" className="min-h-11 px-2 text-[13px] font-semibold text-wc-accent" onClick={() => change(current.id, { browser: false })}>Close browser</button>}</div>
      <div ref={scroller} className="min-h-0 flex-1 overflow-auto"><Messages key={active} story={story} /></div>
      <div className="wc-chrome-surface border-t border-wc-default p-3">
        {left.length > 0 && !(side && !now.done) && <div className="mb-3 grid gap-1.5" role="group" aria-label="Jobs for tonight">{left.map((j, i) => <button key={j.id} type="button" data-job={j.id} disabled={sending} style={{ animationDelay: i * 60 + "ms" }} onClick={() => hand(j)} className="aq-job group flex min-h-[46px] items-center gap-3 rounded-xl border border-wc-default bg-wc-surface-raised px-3.5 py-2 text-start text-[15px] font-medium text-wc-text-primary transition-[border-color,transform] hover:border-wc-accent active:scale-[.985]">
          <span className="min-w-0 flex-1">{j.ask}</span><span className="grid h-7 w-7 shrink-0 place-items-center rounded-full bg-wc-surface-input text-wc-accent transition-colors group-hover:bg-wc-accent group-hover:text-wc-accent-fg"><ArrowUp size={15} /></span></button>)}</div>}
        <div className="rounded-2xl border border-wc-default bg-wc-surface-input p-1.5">
          <input className="h-10 w-full min-w-0 bg-transparent px-2.5 text-[16px] text-wc-text-primary outline-none placeholder:text-wc-text-muted" aria-label="Give an agent a job" placeholder="Give an agent a job" value={draft} readOnly={sending} onChange={e => setDraft(e.target.value)} onKeyDown={e => { if (e.key === "Enter") send(); }} />
          <div className="flex items-center gap-1"><div role="group" aria-label="Agent" className="flex flex-1 gap-1">{AGENTS.slice(0, 3).map(([id, label]) => <button key={id} type="button" aria-pressed={agent === id} aria-label={label} onClick={() => setAgent(id)} className={`flex h-11 min-w-11 items-center justify-center gap-2 rounded-xl px-2 text-[13px] font-semibold transition-colors ${agent === id ? "bg-wc-accent/15 text-wc-accent" : "text-wc-text-muted hover:text-wc-text-primary"}`}><AgentMark mark={id} /><span className={agent === id ? "" : "hidden md:inline"}>{label}</span></button>)}</div>
            <button type="button" aria-label="Send" onClick={send} className="grid h-11 w-11 place-items-center rounded-full bg-wc-accent text-wc-accent-fg transition-opacity" style={{ opacity: draft.trim() ? 1 : .45 }}><ArrowUp size={19} /></button></div>
        </div>
      </div>
    </div>
    {side && <div className="aq-side order-1 flex h-[300px] shrink-0 flex-col border-b border-wc-default md:order-2 md:h-full md:w-[60%] md:border-b-0 md:border-s"><LiveBrowser key={current.id} height="100%" onStep={watch(current)} /></div>}
  </div>;
}
