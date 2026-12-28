// Aquila's own browser pane, showing an agent at work in an invented shop. The pane, the address bar, the
// agent's pointer and "take control" are the shipped components. The page inside is a picture per step.
import { useEffect, useRef, useState } from "react";
import type { Presentation } from "@vrooli/surface-presentation";
import { BrowserPane, type BrowserPaneSession } from "@app/features/desktop/BrowserPane";
import { reduced } from "./aquila-base";
import s0 from "./shop/step0.webp"; import s1 from "./shop/step1.webp"; import s2 from "./shop/step2.webp"; import s3 from "./shop/step3.webp";
import s4 from "./shop/step4.webp"; import s5 from "./shop/step5.webp"; import s6 from "./shop/step6.webp";

const FRAMES = [s0, s1, s2, s3, s4, s5, s6], SIZE = { width: 1120, height: 760 };
type Step = { frame: number; wait: number; act?: { kind: string; x?: number; y?: number }; url: string };
const SHOP = "https://staging.larchandlane.example";
const SCRIPT: Step[] = [
  { frame: 0, wait: 1100, act: { kind: "navigate" }, url: SHOP }, { frame: 0, wait: 900, act: { kind: "move", x: 860, y: 445 }, url: SHOP },
  { frame: 0, wait: 420, act: { kind: "click", x: 860, y: 445 }, url: SHOP }, { frame: 1, wait: 1000, act: { kind: "move", x: 900, y: 690 }, url: SHOP },
  { frame: 1, wait: 420, act: { kind: "click", x: 900, y: 690 }, url: SHOP }, { frame: 2, wait: 800, act: { kind: "click", x: 345, y: 219 }, url: SHOP },
  { frame: 3, wait: 800, act: { kind: "typing" }, url: SHOP }, { frame: 4, wait: 900, act: { kind: "typing" }, url: SHOP },
  { frame: 4, wait: 760, act: { kind: "move", x: 345, y: 516 }, url: SHOP }, { frame: 4, wait: 380, act: { kind: "click", x: 345, y: 516 }, url: SHOP },
  { frame: 5, wait: 1700, url: SHOP }, { frame: 6, wait: 900, act: { kind: "move", x: 850, y: 565 }, url: SHOP },
];
export const BROWSE_MS = SCRIPT.reduce((n, s) => n + s.wait, 0);
let pictures: HTMLImageElement[] | null = null;
const load = () => (pictures ??= FRAMES.map(src => { const i = new Image(); i.src = src; return i; }));

/** Plays the visit once, or in a loop. `onStep` lets a conversation keep pace with it. */
export function LiveBrowser({ loop = false, height, play = true, onStep }: { loop?: boolean; height?: number | string; play?: boolean; onStep?: (n: number, of: number) => void }) {
  const [step, setStep] = useState(0), [mine, setMine] = useState(false), [seen, setSeen] = useState(false);
  const canvas = useRef<HTMLCanvasElement>(null), pointer = useRef<Presentation | null>(null), box = useRef<HTMLDivElement>(null), shown = useRef(-1);
  useEffect(() => { load(); const io = new IntersectionObserver(es => setSeen(es.at(-1)!.isIntersecting), { threshold: .25 }); io.observe(box.current!); return () => io.disconnect(); }, []);
  const now = reduced() ? SCRIPT.length - 1 : Math.min(step, SCRIPT.length - 1), at = SCRIPT[now];
  useEffect(() => { onStep?.(now, SCRIPT.length); }, [now]);
  useEffect(() => {
    if (!play || mine || !seen || reduced()) return;
    if (at.act) pointer.current?.show({ kind: at.act.kind, ...(at.act.x === undefined ? {} : { at: { x: at.act.x, y: at.act.y } }) });
    if (step >= SCRIPT.length - 1 && !loop) return;
    const t = window.setTimeout(() => setStep(n => n >= SCRIPT.length - 1 ? 0 : n + 1), step >= SCRIPT.length - 1 ? 3600 : at.wait);
    return () => window.clearTimeout(t);
  }, [step, play, mine, seen, loop]);
  useEffect(() => {
    const c = canvas.current, g = c?.getContext("2d"), next = load()[at.frame]; if (!c || !g) return;
    const before = shown.current; let raf = 0, turn = 0;
    const start = performance.now(), spin = at.frame === 5;
    const draw = (t: number) => {
      const k = Math.min(1, (t - start) / 260);
      g.globalAlpha = 1; if (before >= 0 && k < 1) g.drawImage(load()[before], 0, 0); g.globalAlpha = before < 0 ? 1 : k; g.drawImage(next, 0, 0); g.globalAlpha = 1;
      if (spin) { turn = (t - start) / 130; g.fillStyle = "#35543f"; g.beginPath(); g.arc(345, 516, 18, 0, 7); g.fill(); g.lineWidth = 3.5; g.strokeStyle = "#fff"; g.beginPath(); g.arc(345, 516, 12, turn, turn + 4.2); g.stroke(); }
      if (k < 1 || spin) raf = requestAnimationFrame(draw); else shown.current = at.frame;
    };
    const go = () => { raf = requestAnimationFrame(draw); }; next.complete ? go() : next.addEventListener("load", go, { once: true });
    return () => { cancelAnimationFrame(raf); shown.current = at.frame; };
  }, [at.frame]);
  const session: BrowserPaneSession = {
    sessionId: "sample", mode: "managed", state: mine ? "controller" : "viewer", controller: mine, ...(mine ? { controlReceipt: "sample", sessionEpoch: 1n } : {}),
    association: { source: "agent-run", runId: "sample", verified: true }, capabilities: { observe: true, control: true, frames: true }, viewport: SIZE, frameSize: SIZE, pageOrigin: at.url, inputSource: "sample",
  };
  return <div ref={box} className="aq-web flex min-w-0 flex-col bg-wc-surface-base text-wc-text-primary [&>section]:!min-h-0 [&>section]:flex-1" style={{ height }}>
    <style>{`.aq-web>section{padding:8px 10px 10px!important;gap:8px}.aq-web [data-surface-overlay]{display:none}.aq-web [aria-label="Live browser surface"]{background:none!important;flex:0 1 auto!important;aspect-ratio:1120/760;border-radius:10px;max-width:100%;margin-inline:auto}`}</style>
    <BrowserPane session={session} embedded fillWorkspace controlsBeforeFrame frame={<canvas ref={canvas} width={SIZE.width} height={SIZE.height} aria-label="The agent’s browser: a kettle being bought on a test shop" />}
      agentView={{ turn: "sample", pane: pointer }} onInput={async () => {}} onActivateSurface={() => setMine(true)} onTakeControl={() => setMine(true)} onHandBack={() => setMine(false)} />
  </div>;
}
