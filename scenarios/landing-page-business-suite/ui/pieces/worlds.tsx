// Worlds' own island, characters and roster with the product's sample agents.
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ChevronRight, Search, PlusCircle, X } from "lucide-react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { Archipelago, type ArchipelagoHandle } from "@app/worlds/world/Archipelago";
import { PortraitIcon } from "@app/components/chat/motion/AgentPortrait";
import { sampleRoster } from "@app/world/data/sample";
import type { WorldActor } from "@app/worlds/world/types";
import type { WorldAsk } from "@app/worlds/world/vitality";
import "@app/styles/fonts.css";
import "@app/design-tokens.css";
import "@app/worlds/worldTokens.css";
import "@app/styles/globals.css";
import "@app/worlds/worlds.css";
import "@app/worlds/world/world.css";

const client = new QueryClient({ defaultOptions: { queries: { enabled: false, retry: false } } });
const reducedNow = () => matchMedia("(prefers-reduced-motion: reduce)").matches;
type World = "meadow" | "orbit" | "honeywood";

const MORE = [["iris", "Iris", "#ff92cf"], ["sage", "Sage", "#abd958"], ["juno", "Juno", "#6cbffb"], ["vesper", "Vesper", "#b592f8"], ["bram", "Bram", "#ffb034"], ["wren", "Wren", "#61d6be"], ["otto", "Otto", "#ff8684"]]
  .map(([id, name, body]) => ({ id: "sample-" + id, name, colors: { body, head: body, accent: body }, skillCount: 3, memberType: "employee" })) as unknown as typeof sampleRoster.agents;
const cast = (crowd: boolean) => crowd ? [...sampleRoster.agents, ...MORE] : sampleRoster.agents;
function people(asking: string[], working: string[], crowd = false): WorldActor[] {
  return cast(crowd).map(agent => {
    const team = sampleRoster.teams.find(t => t.memberIds.includes(agent.id));
    return { id: agent.id, name: agent.name, teamId: team?.id, teamName: team?.name, colors: agent.colors, skillCount: agent.skillCount, memberType: agent.memberType,
      state: working.includes(agent.id) ? "working" : "idle", ownerState: asking.includes(agent.id) ? "needs_review" : undefined } as WorldActor;
  });
}

/** The living island. The page owns the questions, so answering one here changes the animals for real. */
function Island({ world = "meadow" as World, night = false, asks = [] as WorldAsk[], bunnies = 6, answered = 0, celebrate = false, paused = false, height = 560, walk = false, bare = false, zoom = 1, crowd = false, plate = false, bubble = "" as "" | "auto", foxes = true, onAnswer, onAsk, onFocus }: {
  world?: World; night?: boolean; asks?: WorldAsk[]; bunnies?: number; answered?: number; celebrate?: boolean; paused?: boolean; height?: number | string; walk?: boolean;
  /** No sea behind the island, for pages that bring their own sky. */ bare?: boolean; zoom?: number; crowd?: boolean; plate?: boolean;
  /** The question as something the agent says, with a tail that points at it. */ bubble?: "" | "auto"; foxes?: boolean; onAnswer?: (choice: string) => void;
  onAsk?: (ask: WorldAsk) => void; onFocus?: (id: string | null) => void;
}) {
  const ref = useRef<ArchipelagoHandle>(null);
  const [focused, setFocused] = useState<string | null>(null), [walking, setWalking] = useState(walk);
  const [caught, setCaught] = useState(0), [shields, setShields] = useState<Record<string, number>>({});
  const actors = useMemo(() => people(asks.map(a => "sample-" + (a.sender ?? "").toLowerCase()), ["sample-pip", "sample-moss", "sample-iris", "sample-juno", "sample-wren"], crowd), [asks, crowd]);
  useEffect(() => setWalking(walk), [walk]);
  const box = useRef<HTMLDivElement>(null);
  const [shut, setShut] = useState(false), [thanks, setThanks] = useState<{ id: string; text: string } | null>(null);
  const first = asks[0], asker = first ? "sample-" + (first.sender ?? "").toLowerCase() : "", open = bubble && (thanks || first && !shut);
  const answer = (choice: string) => { setThanks({ id: asker, text: (first as { thanks?: Record<string, string> })?.thanks?.[choice] ?? "Thanks. On it." }); onAnswer?.(choice); window.setTimeout(() => setThanks(null), 4200); };
  // On a page the wheel belongs to the page. The app's own map keeps it.
  useEffect(() => { const el = box.current; if (!el) return; const keep = (e: Event) => e.stopPropagation(); el.addEventListener("wheel", keep, { capture: true, passive: true }); return () => el.removeEventListener("wheel", keep, true); }, []);
  useEffect(() => { const t = window.setTimeout(() => { if (crowd) ref.current?.fitAll(false); if (zoom !== 1) ref.current?.zoomBy(zoom); }, 350); return () => window.clearTimeout(t); }, [zoom, crowd]);
  return <div ref={box} className="pm-world-page" style={{ height, minHeight: 0, background: "none", display: "block", position: "relative" }}>
    <style>{`${open ? ".pm-agent-speech{display:none!important}" : ""}${foxes ? "" : ".pm-fox{display:none!important}"}.pm-island-image{mask:linear-gradient(90deg,transparent 1%,#000 7%,#000 92%,transparent 98%),linear-gradient(#000 90%,transparent 98%);mask-composite:intersect}.pm-world-minimap,.pm-world-focusbar{display:none!important}.pm-world-page .pm-world-stage{left:0!important;touch-action:pan-y!important${bare ? ";background:none!important" : ""}}${bare ? ".pm-world-clouds,.pm-water-life,.pm-world-night{display:none!important}" : ""}`}</style>
    <div className="pm-world-stage-wrap" style={{ height: "100%", width: "100%", position: "relative" }}>
      <Archipelago ref={ref} seats={cast(crowd).map(a => a.id)} actors={actors} visibleIds={null} theme={world} worldId={world}
        customization={{ skin: "natural", dance: "bounce", objects: ["lanterns", "flowers", "banners"] }}
        focusedId={focused} onFocus={id => { setFocused(id); onFocus?.(id); if (bubble && id && id === asker) { setShut(false); setFocused(null); } }} asks={asks} vitalityKind={world === "orbit" ? "orbit" : "meadow"} bunnies={Math.max(2, Math.min(12, bunnies - caught))}
        shields={shields} answered={answered} celebrate={celebrate} paused={paused} gentle={false} reduced={reducedNow()} walkMode={walking} onWalkModeChange={setWalking}
        onAsk={ask => onAsk?.(ask)} onBunnyCaught={() => setCaught(n => n + 1)} onZap={id => setShields(s => ({ ...s, [id]: Math.max(10, (s[id] ?? 100) - 5) }))} onAttentionOverflow={() => {}} hideIslandPlate={!plate} night={night} />
    </div>
    {open && <Bubble key={thanks ? "thanks" : asker} box={box} who={thanks?.id ?? asker} ask={thanks ? null : first} said={thanks?.text ?? ""} onAnswer={answer} onClose={() => { setShut(true); setThanks(null); }} />}
  </div>;
}

/** Something an agent says. It follows the agent around the map and its tail points at them. */
function Bubble({ box, who, ask, said, onAnswer, onClose }: { box: React.RefObject<HTMLDivElement>; who: string; ask?: WorldAsk | null; said: string; onAnswer: (choice: string) => void; onClose: () => void }) {
  const me = useRef<HTMLDivElement>(null), agent = people([], []).find(a => a.id === who);
  useEffect(() => {
    let raf = 0;
    const place = () => {
      raf = requestAnimationFrame(place);
      const area = box.current, card = me.current, seat = area?.querySelector<HTMLElement>(`[data-agent-id="${who}"] .pm-island-portrait`); if (!area || !card || !seat) return;
      const a = area.getBoundingClientRect(), s = seat.getBoundingClientRect(), w = card.offsetWidth, h = card.offsetHeight, cx = s.left + s.width / 2 - a.left, wide = a.width > 760;
      let x: number, y: number, side: string;
      if (wide) { side = "right"; x = s.left - a.left - w - 30; y = s.top + s.height / 2 - a.top - h * .62; if (x < 14) { side = "bottom"; x = Math.max(14, Math.min(a.width - w - 14, cx - w * .3)); y = s.top - a.top - h - 26; } }
      else { side = "top"; x = Math.max(12, Math.min(a.width - w - 12, cx - w / 2)); y = s.bottom - a.top + 20; }
      y = Math.max(6, Math.min(a.height - h - 8, y)); card.dataset.side = side; card.style.translate = `${x.toFixed(1)}px ${y.toFixed(1)}px`; card.style.opacity = "1";
      card.style.setProperty("--tail", side === "right" ? `${Math.max(28, Math.min(h - 28, s.top + s.height / 2 - a.top - y))}px` : `${Math.max(34, Math.min(w - 34, cx - x))}px`);
    };
    place(); return () => cancelAnimationFrame(raf);
  }, [who, box]);
  return <div ref={me} className="wb" role="dialog" aria-label={(agent?.name ?? "Agent") + " asks"} style={{ opacity: 0 }}>
    <style>{`.wb{position:absolute;left:0;top:0;z-index:40;width:min(350px,calc(100% - 24px));transition:opacity .2s}.wb-in{position:relative;background:#fffdf4;color:#22334a;border:2.5px solid #22334a;border-radius:26px;padding:16px 18px 18px;box-shadow:0 7px 0 #22334a,0 30px 60px #17395055;font-family:Nunito,sans-serif;animation:wb-pop .5s cubic-bezier(.3,1.6,.5,1)}.wb[data-side=right] .wb-in{transform-origin:100% var(--tail)}.wb[data-side=top] .wb-in{transform-origin:var(--tail) 0}.wb[data-side=bottom] .wb-in{transform-origin:var(--tail) 100%}@keyframes wb-pop{from{opacity:0;transform:scale(.55)}}
      .wb-tail{position:absolute;width:38px;height:30px;overflow:visible}.wb[data-side=right] .wb-tail{left:calc(100% - 2px);top:calc(var(--tail) - 15px)}.wb[data-side=top] .wb-tail{left:calc(var(--tail) - 19px);bottom:calc(100% + 1px);transform:rotate(-90deg)}.wb[data-side=bottom] .wb-tail{left:calc(var(--tail) - 19px);top:calc(100% + 1px);transform:rotate(90deg)}
      .wb header{display:flex;align-items:center;gap:10px;font-size:15px;font-weight:800;color:#50637a;min-height:36px;padding-right:38px}.wb header b{color:#22334a;font-size:17px}.wb-face{width:38px;height:38px;border-radius:12px;background:#dff3e8;display:grid;place-items:center;overflow:hidden}.wb-face>*{width:32px;height:32px}.wb-x{position:absolute;right:6px;top:6px;width:44px;height:44px;border:0;border-radius:50%;background:none;color:#22334a;display:grid;place-items:center;cursor:pointer}.wb-x:hover{background:#efe8d2}.wb p{margin:10px 0 0;font:800 25px/1.12 Baloo,"Baloo 2",Nunito,sans-serif;letter-spacing:-.01em}.wb-do{display:flex;flex-wrap:wrap;gap:8px;margin-top:15px}@media(prefers-reduced-motion:reduce){.wb-in{animation:none}}`}</style>
    <div className="wb-in"><svg className="wb-tail" viewBox="0 0 38 30" aria-hidden="true"><path d="M0 3 C14 6 24 12 35 15 C22 19 12 24 0 27" fill="#fffdf4" stroke="#22334a" strokeWidth="2.5" strokeLinejoin="round" /></svg>
      <header><span className="wb-face"><PortraitIcon agentId={who} /></span><span><b>{agent?.name}</b>{ask ? " needs an answer" : ""}</span></header><button type="button" className="wb-x" aria-label="Close" onClick={onClose}><X size={20} /></button>
      <p role={said ? "status" : undefined}>{said || ask?.question}</p>
      {ask && <div className="wb-do">{((ask as { choices?: string[] }).choices ?? ["Yes", "Not yet"]).map((c, i) => <button key={c} type="button" className="pm-worlds-button" data-variant={i ? "quiet" : undefined} onClick={() => onAnswer(c)}>{c}</button>)}</div>}</div>
  </div>;
}

/** The product's agent list. */
function Roster({ asking = ["sample-echo"] }: { asking?: string[] }) {
  const [filter, setFilter] = useState("all"), [active, setActive] = useState<string | null>(null), [term, setTerm] = useState("");
  const actors = people(asking, ["sample-pip", "sample-moss"]);
  const list = actors.filter(a => (filter === "all" || (filter === "working") === (a.state === "working" || Boolean(a.ownerState))) && a.name.toLowerCase().includes(term.toLowerCase()));
  return <aside className="pm-world-roster" aria-label="Sample agents" style={{ position: "relative", inset: "auto", transform: "none", width: "100%", height: "auto", maxHeight: "none", display: "flex", opacity: 1, visibility: "visible" }}>
    <header className="pm-world-roster-head"><div><h2>My agents <span>{actors.length}</span></h2></div><span className="pm-world-add-agent" aria-hidden="true"><PlusCircle size={22} /></span></header>
    <label className="pm-world-roster-search"><Search size={17} aria-hidden="true" /><input type="search" aria-label="Find a sample agent" placeholder="Find an agent or skill" value={term} onChange={e => setTerm(e.target.value)} /></label>
    <div className="pm-world-filter-tabs" role="tablist" aria-label="Filter sample agents">{["all", "working", "available"].map(f => <button key={f} type="button" role="tab" aria-selected={filter === f} onClick={() => setFilter(f)}>{f[0].toUpperCase() + f.slice(1)}</button>)}</div>
    <ul className="pm-world-roster-list">{list.map(actor => <li key={actor.id}><button type="button" className="pm-world-roster-row" aria-pressed={active === actor.id} onClick={() => setActive(active === actor.id ? null : actor.id)}>
      <span className="pm-world-roster-portrait"><PortraitIcon agentId={actor.id} /></span>
      <span className="pm-world-roster-copy"><strong>{actor.name}</strong><small>{actor.teamName}</small><span className="pm-world-roster-state" data-state={actor.ownerState ? "held" : actor.state}><i />{actor.ownerState ? "Needs review" : actor.state === "working" ? "Working" : "Idle"}</span></span>
      <ChevronRight size={16} aria-hidden="true" /></button></li>)}</ul>
  </aside>;
}

/** The question card, as the app shows it, with an answer box the visitor can use. */
function Ask({ ask, onAnswer }: { ask: WorldAsk; onAnswer?: (choice: string) => void }) {
  const id = "sample-" + (ask.sender ?? "").toLowerCase(), agent = people([], []).find(a => a.id === id);
  return <div className="pm-world-dialog pm-ask-dialog" style={{ position: "relative", width: "auto", minWidth: 0, maxWidth: "100%" }}><div className="pm-world-ask" style={{ minWidth: 0 }}>
    <div className="pm-world-ask-sender"><span className="pm-world-ask-portrait"><PortraitIcon agentId={id} /></span><span className="pm-world-ask-sender-copy"><strong>{agent?.name ?? ask.sender}</strong><small>{agent?.teamName}</small></span></div>
    <p className="pm-world-ask-question">{ask.question}</p>{ask.bigPicture && <p className="pm-world-ask-context">{ask.bigPicture}</p>}
    <div className="pm-world-ask-actions">{((ask as { choices?: string[] }).choices ?? ["Yes", "Not yet"]).map((c, i) => <button key={c} type="button" className="pm-worlds-button" data-variant={i ? "quiet" : undefined} onClick={() => onAnswer?.(c)}>{c}</button>)}</div>
  </div></div>;
}

const wrap = <P extends object>(Piece: (p: P) => ReactNode) => (props: P) => <LibraryStringsProvider translate={(_k: string, f: string) => f}><BaseStyles /><QueryClientProvider client={client}><MemoryRouter><Piece {...props} /></MemoryRouter></QueryClientProvider></LibraryStringsProvider>;
export default { island: wrap(Island), roster: wrap(Roster), ask: wrap(Ask) };
