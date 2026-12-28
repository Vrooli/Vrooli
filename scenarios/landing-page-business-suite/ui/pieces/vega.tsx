// Vega's own components with sample data. Every number here is invented for the landing pages.
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { create } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { toBinary, toJson } from "@bufbuild/protobuf";
import { MemoryRouter, useLocation } from "react-router-dom";
import { Check, Lock, Plus, Unlock } from "lucide-react";
import { LibraryStringsProvider } from "@vrooli/react-component-library/useLocale/1";
import { BaseStyles } from "@vrooli/react-component-library/BaseStyles/1";
import { MetricsResponseSchema, MetricsTimelineResponseSchema } from "@app/shared/api/proto-contracts/metrics-snapshot";
import { GetMetricsTimelineResponseSchema } from "@vrooli/proto-types/system-monitor/v1/metrics/metrics_pb";
import { PoolUsageSchema } from "@vrooli/proto-types/system-monitor/v1/capacity/capacity_pb";
import { ThemeProvider } from "@app/shared/theme/ThemeProvider";
import { TimeRangeProvider } from "@app/shared/time/TimeRangeContext";
import { ResourceFocus } from "@app/features/monitoring/components/ResourceFocus";
import { SignalDial } from "@app/features/monitoring/components/SignalDial";
import { ScheduleBoard } from "@app/features/capacity/components/ScheduleBoard";
import { UsageHeatmap } from "@app/features/capacity/components/UsageHeatmap";
import FleetPage from "@app/features/machines/FleetPage";
import type { Machine } from "@app/types";
import { blankJob, evaluateSchedule, type PlanJob } from "@app/features/capacity/scheduleModel";
import "@app/styles/tokens.css";
import "@app/styles/base.css";
import "@app/styles/app-composition.css";

const GiB = 1024n ** 3n, HOUR = 3_600_000;

function Frame({ children }: { children: ReactNode }) {
  return <LibraryStringsProvider translate={(_k: string, f: string) => f}><BaseStyles />
    <MemoryRouter><ThemeProvider><TimeRangeProvider>{children}</TimeRangeProvider></ThemeProvider></MemoryRouter>
  </LibraryStringsProvider>;
}

/** Smooth, repeatable noise so the same page always draws the same machine. */
function wave(i: number, seed: number) {
  return Math.sin(i * .11 + seed) * .5 + Math.sin(i * .037 + seed * 2.3) * .8 + Math.sin(i * .53 + seed * 5) * .22 + Math.sin(i * 1.7 + seed * 9) * .1;
}

function useNow(ms: number) {
  const [now, set] = useState(() => Date.now());
  useEffect(() => { const t = setInterval(() => set(Date.now()), ms); return () => clearInterval(t); }, [ms]);
  return now;
}

/** The Overview instrument. `shape`: night | rising | calm. */
function Overview({ cpu = 41, memory = 68, gpu = 83, disk = 57, network = 12.4, warning = 85, shape = "night", until = "" }) {
  const now = useNow(10_000);
  const target = { cpu, memory, gpu, disk, network } as Record<string, number>;
  const metrics = useMemo(() => {
    const read = (value: number, units = "percent") => ({ state: { case: "measured" as const, value }, units, observedAt: timestampFromDate(new Date(now)), freshnessBudgetSeconds: 60, provenance: "sample" });
    return create(MetricsResponseSchema, { cpu: read(cpu), memory: read(memory), gpu: read(gpu), disk: read(disk), networkBandwidthIn: read(network, "Mbps") } as never);
  }, [now, cpu, memory, gpu, disk, network]);
  const history = useMemo(() => {
    const at = new Date(now); if (until) { const [h, m] = until.split(":").map(Number); at.setHours(h, m, 0, 0); if (at.getTime() > now) at.setDate(at.getDate() - 1); }
    const end = at.getTime(), start = end - HOUR, step = 20;
    const series = (key: string, seed: number, swing: number, cap: number) => Array.from({ length: 180 }, (_, i) => {
      const t = i / 179, last = target[key] ?? 0;
      const base = key === "gpu" ? (shape === "calm" ? last : last * (t < .22 ? .18 + t * .4 : t < .3 ? .27 + (t - .22) * 8.6 : .97)) : key === "memory" ? last * (.72 + .28 * t) : last * .9;
      const settle = Math.min(1, (1 - t) * 14);
      const value = (base + wave(i, seed) * swing) * settle + last * (1 - settle);
      return { timestamp: new Date(start + (i + 1) * step * 1000 - 1).toISOString(), value: Math.max(.2, Math.min(cap, value)) };
    });
    return { windowSeconds: 3600, sampleIntervalSeconds: step, windowStart: new Date(start).toISOString(), windowEnd: new Date(end).toISOString(),
      cpu: series("cpu", 1, 9, 100), memory: series("memory", 2.2, 1.6, 100), gpu: series("gpu", 3.1, 2.4, 99), diskUsage: series("disk", 4, .15, 100), networkBandwidthIn: series("network", 5.7, 4.5, 1000), swap: [], network: [] };
  }, [now, cpu, memory, gpu, disk, network, shape, until]);
  return <ResourceFocus metrics={metrics as never} history={history as never} loading={false} failed={false} frozen={false}
    feed={{ status: "ready", ruleIssues: [], evaluationIntervalSeconds: 60, evaluatedAt: new Date(now).toISOString(), warningPercent: { cpu_usage: warning, memory_usage: 90, gpu_usage: warning } }} />;
}

/** The dial alone, for places that need one number. */
function Dial({ percent = 68, label = "Memory", note = "Usage", threshold = 85, resource = "memory" }) {
  const elevated = percent >= threshold;
  return <section className="resource-focus" data-resource={resource} data-elevated={elevated} style={{ display: "block", padding: 0, border: 0, background: "none", boxShadow: "none", minHeight: 0 }}>
    <div className="focus-instrument" style={{ display: "block", padding: 0, border: 0, background: "none" }}>
      <SignalDial percent={percent} threshold={threshold} elevated={elevated} animated>
        <span>{label}{elevated && " · High"}</span><strong>{Math.round(percent)}<em>%</em></strong><small>{elevated ? "At warning level" : note}</small>
      </SignalDial>
    </div>
  </section>;
}

function pools(observed: number) {
  const hour = Math.floor(observed / HOUR) * HOUR;
  const roomAt = (h: number, day: number, night: number) => h >= 23 || h < 7 ? night : h < 9 || h > 19 ? (day + night) / 2 : day;
  const build = (total: bigint, day: number, night: number, unit: bigint) => {
    const ahead = Array.from({ length: 24 }, (_, i) => {
      const at = new Date(hour + i * HOUR), room = roomAt(at.getHours(), day, night) * (1 + wave(i, 2) * .05);
      const r = BigInt(Math.max(0, Math.round(room * 100))) * unit / 100n;
      return { hour: at.toISOString(), known: true, firm: total - r, room: r };
    });
    const recentHours = Array.from({ length: 6 }, (_, i) => {
      const at = new Date(hour - (5 - i) * HOUR), used = Number(total) / Number(unit) - roomAt(at.getHours(), day, night);
      const n = (f: number) => BigInt(Math.round(used * f * 100)) * unit / 100n;
      return { hour: at.toISOString(), samples: 60n, total, usedMean: n(.82), usedPeak: n(.98), firmPeak: n(.8), heldPeak: n(.34) };
    });
    const week = Array.from({ length: 7 }, (_, weekday) => ({ weekday, firmPct: Array.from({ length: 24 }, (_, h) => {
      const weekend = weekday === 0 || weekday === 6, room = roomAt(h, day, night) * (weekend ? 1.35 : 1);
      return Math.max(4, Math.min(97, Math.round(100 - room / (Number(total) / Number(unit)) * 100 + wave(h + weekday * 5, 1) * 7)));
    }) }));
    return { total, ahead, recentHours, week };
  };
  return [
    create(PoolUsageSchema, { pool: "vram:index-0", resourceKind: "vram", gpuIndex: 0, ...build(24n * GiB, 6, 21, GiB) } as never),
    create(PoolUsageSchema, { pool: "ram", resourceKind: "ram", ...build(64n * GiB, 22, 48, GiB) } as never),
    create(PoolUsageSchema, { pool: "cpu", resourceKind: "cpu", ...build(16000n, 7, 14, 1000n) } as never),
  ];
}
const zone = Intl.DateTimeFormat().resolvedOptions().timeZone;
const hostClock = (at: number) => ({ zone, offsetSeconds: -new Date(at).getTimezoneOffset() * 60 });

/** Tonight's plan. The visitor can drag a job; the product's own rules decide if it fits. */
function Plan({ compact = false, clash = false, onFit }: { compact?: boolean; clash?: boolean; onFit?: (fits: boolean) => void }) {
  const observed = useMemo(() => { const d = new Date(); d.setHours(18, 30, 0, 0); return d.getTime(); }, []);
  const clock = hostClock(observed), usage = useMemo(() => pools(observed), [observed]);
  const at = (h: number, m = 0) => { const d = new Date(observed); if (h < 18) d.setDate(d.getDate() + 1); d.setHours(h, m, 0, 0); const p = (n: number) => String(n).padStart(2, "0"); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`; };
  const [jobs, setJobs] = useState<PlanJob[]>(() => [
    blankJob({ id: "a", name: "Train the photo tagger", command: "python train.py", cpuCores: "4", ramGib: "18", gpuIndex: 0, vramGib: "16", durationMinutes: "240", timing: "after", after: clash ? at(21, 30) : at(23, 30) }),
    blankJob({ id: "b", name: "Render product video", command: "npm run render", cpuCores: "6", ramGib: "12", durationMinutes: "150", timing: "after", after: at(20) }),
    blankJob({ id: "c", name: "Full test suite", command: "npm test", cpuCores: "4", ramGib: "8", durationMinutes: "60", timing: "after", after: at(4, 30), repeat: "daily" }),
  ]);
  const [active, setActive] = useState<string | null>("a");
  const gpus = [{ index: 0, name: "GPU 0", totalMib: 24576n, freeMib: 6144n }] as never;
  const evaluated = evaluateSchedule({ jobs, pools: usage as never, observedAt: new Date(observed).toISOString(), clock, fits: {} as never, gpus });
  const fits = evaluated.items.every(i => i.forecastStatus !== "conflict" && i.forecastStatus !== "no-opening");
  useEffect(() => onFit?.(fits), [fits]);
  const move = (id: string, ms: number) => {
    const d = new Date(ms), p = (n: number) => String(n).padStart(2, "0");
    setJobs(list => list.map(j => j.id === id ? { ...j, timing: "after", after: `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}` } : j));
  };
  return <ScheduleBoard pools={usage as never} observedAt={new Date(observed).toISOString()} clock={clock as never} items={evaluated.items} activeItemId={active} onSelectJob={setActive} onMoveJob={move} compact={compact} />;
}

function Heatmap() {
  const observed = useMemo(() => Date.now(), []);
  return <UsageHeatmap pools={pools(observed) as never} quietHours="23:00-07:00" observedAt={new Date(observed).toISOString()} clock={hostClock(observed) as never} />;
}

/* ---- machines ---- */
const machine = (id: string, name: string, os: string, arch: string, bridge = false): Machine => ({ id, name, os, arch, online: true, heartbeat_fresh: true, heartbeat_age_seconds: 4, dispatchable: true, status: "ONLINE", read_access: true, grant_level: "read", comparison_binding: id ? "sample-" + id : undefined, ...(bridge ? {} : {}) }) as Machine;
type Load = { cpu: number; memory: number; gpu: number; disk: number; network: number; shape: string };
const LOADS: Record<string, Load> = {
  "": { cpu: 41, memory: 68, gpu: 88, disk: 57, network: 12.4, shape: "night" },
  book: { cpu: 22, memory: 71, gpu: 9, disk: 64, network: 3.8, shape: "calm" },
  cloud: { cpu: 7, memory: 18, gpu: 3, disk: 21, network: 1.6, shape: "calm" },
};
const OWNED = [machine("", "Studio PC", "linux", "amd64"), machine("book", "MacBook", "darwin", "arm64")], RENTED = machine("cloud", "Cloud box", "linux", "amd64");
const stamp = (ms: number) => new Date(ms).toISOString();
/** Ten minutes of readings for one machine, in the shape the app's own service answers with. */
((globalThis as Record<string, unknown>).__pieceAnswers ??= {} as never);
((globalThis as unknown as { __pieceAnswers: Record<string, unknown> }).__pieceAnswers).vega = (url: string) => {
  const local = url.includes("GetMetricsTimeline"); if (!local && !url.includes("/metrics/timeline")) return {};
  const node = local ? "" : new URL(url, "https://sample.invalid").searchParams.get("node") ?? "", load = LOADS[node] ?? LOADS[""], now = Date.now() - 2000, seed = node.length + 1;
  const samples = Array.from({ length: 20 }, (_, i) => {
    const at = timestampFromDate(new Date(now - (19 - i) * 30_000)), settle = Math.min(1, (19 - i) / 6), cycleId = "c" + i;
    const read = (value: number) => ({ state: { case: "measured" as const, value: Math.max(1, value) }, units: "percent", observedAt: at, freshnessBudgetSeconds: 60, provenance: "sample", cycleId });
    return { timestamp: at, cycleId, cpu: read(load.cpu + wave(i * 5, seed) * 5 * settle), memory: read(load.memory - (19 - i) * .5 + wave(i * 6, seed + 2) * 2.2 * settle) };
  });
  const timeline = create(MetricsTimelineResponseSchema, { windowSeconds: 600, sampleIntervalSeconds: 30, samples } as never);
  return local ? new Response(toBinary(GetMetricsTimelineResponseSchema, create(GetMetricsTimelineResponseSchema, { timeline } as never)) as never, { headers: { "Content-Type": "application/proto" } }) : toJson(MetricsTimelineResponseSchema, timeline as never);
};

/** Every machine side by side. Open one and the instrument below reads it. Rent one and it joins. */
function Fleet({ gpu, until = "", onMachine }: { gpu?: number; until?: string; onMachine?: (name: string) => void }) {
  const chosen = new URLSearchParams(useLocation().search).get("machine") ?? "", [rent, setRent] = useState<"" | "starting" | "ready">(""), box = useRef<HTMLDivElement>(null);
  const machines = rent === "ready" ? [...OWNED, RENTED] : OWNED, here = machines.find(m => m.id === chosen) ?? OWNED[0], load = LOADS[here.id];
  useEffect(() => { onMachine?.(here.name); }, [here.name]);
  useEffect(() => { if (rent !== "starting") return; const t = window.setTimeout(() => setRent("ready"), 1900); return () => window.clearTimeout(t); }, [rent]);
  // The whole card opens its machine, not only the small link in it.
  useEffect(() => {
    const el = box.current; if (!el) return;
    const cards = () => el.querySelectorAll<HTMLElement>(".fleet-card").forEach(c => c.toggleAttribute("data-here", c.querySelector("h2")?.textContent === here.name));
    cards(); const seen = new MutationObserver(cards); seen.observe(el, { childList: true, subtree: true });
    const open = (e: MouseEvent) => { const t = e.target as HTMLElement; if (!t.closest("a,button")) t.closest(".fleet-card")?.querySelector<HTMLElement>("footer a")?.click(); };
    el.addEventListener("click", open); return () => { seen.disconnect(); el.removeEventListener("click", open); };
  }, [here.id, machines.length]);
  // The machine you just rented is the one you want to look at.
  useEffect(() => {
    if (rent !== "ready") return;
    const card = [...box.current!.querySelectorAll<HTMLElement>(".fleet-card")].find(c => c.querySelector("h2")?.textContent === RENTED.name), row = box.current!.querySelector(".vf-row");
    card?.querySelector<HTMLElement>("footer a")?.click();
    if (card && row) row.scrollTo({ left: card.offsetLeft - (row.clientWidth - card.offsetWidth) / 2, behavior: "smooth" });
  }, [rent]);
  return <div ref={box} className="vf">
    <style>{`.vf{container-type:inline-size}.vf .fleet{padding:0;margin:0;max-width:none;min-width:0}.vf .fleet>*:not(.fleet-grid){display:none!important}
      .vf-row{display:grid;grid-template-columns:minmax(0,2fr) minmax(0,1fr);gap:14px}.vf-row[data-three]{grid-template-columns:1fr}.vf .fleet-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px;margin:0}.vf-row[data-three] .fleet-grid{grid-template-columns:repeat(3,minmax(0,1fr))}
      .vf .fleet-card{cursor:pointer;margin:0;padding:18px 20px;border-radius:4px;background:#0a131fee;transition:border-color .25s,box-shadow .25s,transform .25s;animation:vf-in .6s cubic-bezier(.2,1.2,.4,1) both}.vf .fleet-card p{margin:2px 0}.vf .fleet-reading{margin-block:12px}.vf .fleet-card footer a{padding:.5rem .8rem;border-radius:4px}.vf .fleet-card:hover{transform:translateY(-3px)}.vf .fleet-card[data-here]{border-color:#5ce9d3;box-shadow:0 0 0 1px #5ce9d3,0 18px 50px #0008}@keyframes vf-in{from{opacity:0;transform:translateY(26px)}}
      .vf-rent{display:grid;place-content:center;justify-items:center;gap:10px;border:1.5px dashed #3c6076;border-radius:4px;background:#0a121dcc;color:#dcebf2;font:600 18px/1.2 Archivo,sans-serif;cursor:pointer;transition:background .2s,border-color .2s}.vf-rent:hover{background:#10202c;border-color:#5ce9d3}.vf-rent i{display:grid;place-items:center;width:46px;height:46px;border-radius:50%;background:#5ce9d3;color:#04211c}.vf-rent[data-on] i{animation:vf-turn 1s linear infinite;background:none;border:3px solid #5ce9d344;border-top-color:#5ce9d3}.vf-rent[data-on] i svg{display:none}@keyframes vf-turn{to{transform:rotate(1turn)}}
      .vf-dial{margin-top:14px;animation:vf-in .5s both}
      @container (max-width:760px){.vf-row,.vf-row[data-three]{display:flex;gap:10px;overflow-x:auto;scroll-snap-type:x mandatory;scrollbar-width:none;padding:4px 10px}.vf-row::-webkit-scrollbar{display:none}.vf .fleet{flex:none}.vf .fleet-grid,.vf-row[data-three] .fleet-grid{display:flex;gap:10px}.vf .fleet-card{width:268px;flex:none;scroll-snap-align:center}.vf-rent{width:150px;flex:none;scroll-snap-align:end}}
      @media(prefers-reduced-motion:reduce){.vf *{animation:none!important}}`}</style>
    <div className="vf-row" data-three={rent === "ready" || undefined}><FleetPage key={machines.length} machines={machines} discovery="ready" refresh={() => {}} />
      {rent !== "ready" && <button type="button" className="vf-rent" data-on={rent || undefined} disabled={Boolean(rent)} onClick={() => setRent("starting")}><i><Plus size={24} /></i><span aria-live="polite">{rent ? "Starting it up" : "Rent a machine"}</span></button>}</div>
    <div className="vf-dial" key={here.id}><Overview {...load} {...(here.id === "" && gpu ? { gpu, memory: Math.round(52 + gpu * .18), cpu: Math.round(18 + gpu * .26) } : {})} until={until} /></div>
  </div>;
}

/* ---- choosing tonight's jobs ---- */
const OFFER = [
  blankJob({ id: "a", name: "Train the photo tagger", command: "python train.py", cpuCores: "4", ramGib: "18", gpuIndex: 0, vramGib: "16", durationMinutes: "240" }),
  blankJob({ id: "b", name: "Render the product video", command: "npm run render", cpuCores: "6", ramGib: "24", durationMinutes: "150" }),
  blankJob({ id: "c", name: "Run every test", command: "npm test", cpuCores: "8", ramGib: "20", durationMinutes: "60" }),
];
const hhmm = (ms: number) => { const d = new Date(ms); return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`; };
const field = (ms: number) => { const d = new Date(ms), p = (n: number) => String(n).padStart(2, "0"); return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`; };
/** Pick a job, see the hour Vega found for it, lock it in. The app's own planner places every job. */
function Tonight({ onLock }: { onLock?: (locked: { id: string; name: string; at: string }[]) => void }) {
  const observed = useMemo(() => { const d = new Date(); d.setHours(18, 30, 0, 0); return d.getTime(); }, []), clock = hostClock(observed), usage = useMemo(() => pools(observed), [observed]);
  const [locked, setLocked] = useState<PlanJob[]>([]), [pick, setPick] = useState<string | null>("a"), [flash, setFlash] = useState(""), [moved, setMoved] = useState<{ id: string; at: number } | null>(null);
  const jobs = [...locked, ...OFFER.filter(j => j.id === pick && !locked.some(l => l.id === j.id)).map(j => moved?.id === j.id ? { ...j, timing: "after" as const, after: field(moved.at) } : j)];
  const plan = evaluateSchedule({ jobs, pools: usage as never, observedAt: stamp(observed), clock, fits: {} as never, gpus: [{ index: 0, name: "GPU 0", totalMib: 24576n, freeMib: 6144n }] as never });
  const found = plan.items.find(i => i.job.id === pick && !locked.some(l => l.id === pick)), start = found?.start ?? (moved?.id === pick ? moved?.at : undefined), fits = found?.forecastStatus === "room";
  const tell = (list: PlanJob[]) => onLock?.(list.map(j => ({ id: j.id, name: j.name, at: j.after.slice(11, 16) })));
  const lock = () => { if (!found || start === undefined || !fits) return; const next = [...locked, { ...found.job, timing: "after" as const, after: field(start) }]; setLocked(next); setFlash(found.job.id); tell(next); setPick(null); window.setTimeout(() => { setFlash(""); setPick(p => p ?? OFFER.find(j => !next.some(l => l.id === j.id))?.id ?? null); }, matchMedia("(prefers-reduced-motion: reduce)").matches ? 0 : 900); };
  const free = (id: string) => { const next = locked.filter(j => j.id !== id); setLocked(next); tell(next); setPick(id); };
  return <div className="vt">
    <style>{`.vt{container-type:inline-size;font-size:16px}.vt-pick{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin-bottom:18px}.vt-pick button{display:grid;grid-template-columns:1fr 22px;align-items:center;gap:3px 10px;text-align:left;min-height:74px;padding:12px 14px;border:1.5px solid #2b465b;border-radius:4px;background:#0c1824;color:#eaf2f7;font:inherit;cursor:pointer;transition:border-color .2s,background .2s,transform .2s}.vt-pick button:hover{border-color:#5ce9d3}.vt-pick button:active{transform:scale(.98)}.vt-pick b{font-weight:640;font-size:16.5px;line-height:1.2}.vt-pick small{color:#a9bdcc;font-size:14px}.vt-pick svg{grid-column:2;grid-row:1/3}.vt-pick [data-on]{border-color:#5ce9d3;background:#102a31}.vt-pick [data-locked]{background:#5ce9d3;color:#04211c;border-color:#5ce9d3}.vt-pick [data-locked] small{color:#0b4a3f}.vt-pick [data-locked] svg{animation:vt-lock .5s cubic-bezier(.3,1.8,.5,1)}@keyframes vt-lock{from{transform:translateY(-9px) rotate(-14deg)}}
      .vt-board{position:relative}.vt .plan-timeline__legend,.vt .plan-timeline__readout,.vt .schedule-board__planned-head,.vt .schedule-board__meta,.vt .schedule-board__chevron{display:none}.vt .schedule-board__rows{display:flex;flex-direction:column;gap:3px;min-height:246px}.vt .schedule-board__rows:not(:has(li:nth-child(3)))::after{content:"";flex:1;margin:6px 0 2px;border:1.5px dashed #2b465b;border-radius:10px}.vt .schedule-board__row{padding:4px 0;border-color:transparent;background:none;animation:vt-row .45s cubic-bezier(.2,1.2,.4,1)}.vt .schedule-board__edit{cursor:default;pointer-events:none;min-height:0;padding:2px 0 4px}.vt .schedule-board__text{display:flex;gap:4px 12px;flex-wrap:wrap;align-items:baseline}.vt .schedule-board__text strong{font-size:16px}.vt .schedule-board__status{font-size:14.5px}.vt .schedule-board__block{transition:left .35s cubic-bezier(.2,1.1,.4,1)}.vt .schedule-board__row--dragging .schedule-board__block{transition:none}@keyframes vt-row{from{opacity:0;transform:translateY(-14px)}}.vt-board::after{content:"";position:absolute;inset:-6px;border:2px solid #5ce9d3;border-radius:4px;opacity:0;pointer-events:none}.vt-board[data-flash]::after{animation:vt-flash .9s ease-out}@keyframes vt-flash{0%{opacity:1;transform:scale(1.012)}100%{opacity:0;transform:none}}
      .vt-do{display:flex;align-items:center;justify-content:space-between;gap:16px;margin-top:16px;min-height:58px}.vt-do p{margin:0;font-size:19px;font-weight:600;line-height:1.25}.vt-do button{display:inline-flex;align-items:center;justify-content:center;gap:10px;min-height:58px;padding:0 24px;border:0;border-radius:4px;background:#5ce9d3;color:#04211c;font:inherit;font-size:19px;font-weight:700;cursor:pointer;white-space:nowrap;transition:background .2s,transform .15s}.vt-do button:hover{background:#93f5e5}.vt-do button:active{transform:scale(.97)}
      @container (max-width:640px){.vt .schedule-board__rows{min-height:300px}.vt-pick{grid-template-columns:1fr;gap:7px}.vt-pick button{min-height:58px;padding:9px 13px}.vt-do{flex-direction:column;align-items:stretch;min-height:104px}.vt-do p{min-height:1.25em}}@media(prefers-reduced-motion:reduce){.vt *,.vt *::after{animation:none!important}}`}</style>
    <div className="vt-pick" role="group" aria-label="Jobs for tonight">{OFFER.map(j => { const set = locked.find(l => l.id === j.id); return <button key={j.id} type="button" aria-pressed={pick === j.id || Boolean(set)} data-on={pick === j.id && !set || undefined} data-locked={Boolean(set) || undefined} onClick={() => set ? free(j.id) : setPick(j.id)}>
      <b>{j.name}</b><small>{set ? "Locked in for " + set.after.slice(11, 16) : `${Number(j.durationMinutes) / 60} hours`.replace(/^1 hours/, "1 hour")}</small>{set ? <Lock size={19} /> : pick === j.id ? <Check size={20} /> : <Unlock size={18} opacity={.5} />}</button>; })}</div>
    <div className="vt-board" data-flash={flash || undefined}><ScheduleBoard pools={usage as never} observedAt={stamp(observed)} clock={clock as never} items={plan.items} activeItemId={pick} onSelectJob={() => {}} onMoveJob={(id, to) => { if (!locked.some(l => l.id === id)) setMoved({ id, at: to }); }} />
      {/* A locked job is drawn solid and can no longer be moved. */}<style>{locked.map(j => { const n = plan.items.findIndex(i => i.job.id === j.id) + 1; return `.vt .schedule-board__row:nth-child(${n}) .schedule-board__track{pointer-events:none}.vt .schedule-board__row:nth-child(${n}) .schedule-board__block{background:var(--job-ink);border-color:var(--job-ink)}`; }).join("")}</style></div>
    <div className="vt-do"><p aria-live="polite">{found ? start === undefined ? "No room tonight." : fits ? `There’s room at ${hhmm(start)}.` : `Too busy at ${hhmm(start)}.` : locked.length === OFFER.length ? "Tonight is planned." : flash ? "Locked in." : "Pick a job."}</p>{found && start !== undefined && !fits && <button type="button" onClick={() => setMoved(null)}>Find a time</button>}{found && start !== undefined && fits && <button type="button" onClick={lock}><Lock size={19} />Lock in {hhmm(start)}</button>}</div>
  </div>;
}

const wrap = <P extends object>(Piece: (p: P) => ReactNode) => (props: P) => <Frame><Piece {...props} /></Frame>;
export default { overview: wrap(Overview), dial: wrap(Dial), plan: wrap(Plan), heatmap: wrap(Heatmap), fleet: wrap(Fleet), tonight: wrap(Tonight) };

