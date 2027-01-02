import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import type { Block, Presentation } from '../presentation/types';
import { clamp, watchVisible } from './browser';
import { Foot } from './Bar';
import { GetButton } from './GetButton';
import { useNarrow, useScreenHeight } from './hooks';
import { NightFrame } from './NightFrame';
import { bundleAccess, exhibitOf, type LiveBlock, type NightModel, type NightProduct } from './nightModel';
import { Piece } from './Piece';
import { Prices } from './Prices';
import { EVENING_JOBS, ledger, MORNING_ASK, QUIET_NIGHT, type HandedJob, type Night, type PlannedJob } from './samples';
import { Trail, type NightStop } from './Trail';
import { Lines, Rise, SetHeading } from './Type';
import { createValley, type Valley } from './valley';
import './styles/home.css';

/** The hours each world is awake, and how early the clock starts moving towards them. */
const HOURS = {
  vrooli: { from: 18.87, to: 19.4 }, aquila: { from: 21, to: 21.4, at: '21:10' }, vega: { from: 25.4, to: 26.9, lead: 0.3, at: '02:14' },
  worlds: { from: 30.55, to: 30.8, lead: 0.5, at: '06:48' }, day: { from: 31.07, to: 31.4 }, end: { from: 31.5, to: 32 },
} as const;
const during = (name: keyof typeof HOURS) => {
  const hours: { from: number; to: number; lead?: number } = HOURS[name];
  return { 'data-from': hours.from, 'data-to': hours.to, 'data-lead': hours.lead };
};
const share = (hour: number, from: number, to: number) => clamp((hour - from) / (to - from), 0, 1);

/** Consecutive demos of one product are one scene; the morning's sections share one sheet. */
type Scene = { kind: 'live'; blocks: [LiveBlock, ...LiveBlock[]] } | { kind: 'day'; blocks: Block[] } | { kind: 'one'; block: Block };
function scenes(blocks: readonly Block[]): Scene[] {
  const result: Scene[] = [];
  for (const block of blocks) {
    const last = result[result.length - 1];
    if (block.kind === 'product-demo') {
      if (last?.kind === 'live' && exhibitOf(last.blocks[0]).exhibit.product === exhibitOf(block).exhibit.product) last.blocks.push(block);
      else result.push({ kind: 'live', blocks: [block] });
    } else if (block.kind === 'product-story' || block.kind === 'pricing' || block.kind === 'faq') {
      if (last?.kind === 'day') last.blocks.push(block);
      else result.push({ kind: 'day', blocks: [block] });
    } else result.push({ kind: 'one', block });
  }
  return result;
}

const seeProduct = (product: NightProduct) => <a className="more" href={product.href}>{product.detailLabel}</a>;

function Evening({ block, product, onHand }: { block: LiveBlock; product: NightProduct; onHand: (job: HandedJob) => void }) {
  const narrow = useNarrow();
  const props = useMemo(() => ({ height: narrow ? 680 : 660, jobs: EVENING_JOBS, auto: true, onHand }), [narrow, onHand]);
  return <section className="hand" id={block.id} data-block={block.kind} data-world="aquila" {...during('aquila')}>
    <div className="talk"><SetHeading text={block.content.heading} /><div><p>{block.content.description}</p>{seeProduct(product)}</div></div>
    <Rise className="frame"><Piece product="aquila" name="evening" className="p-evening" label={block.content.alt_text} props={props} /></Rise>
  </section>;
}

/** The graphics card's reading follows the hour on the page. */
const gpuAt = (hour: number) => Math.round(62 + 29 * Math.sin(share(hour, 24.6, 26.3) * Math.PI * 0.62));

function Machines({ blocks, product, watchHour, onLock }: { blocks: readonly LiveBlock[]; product: NightProduct; watchHour: (listen: (hour: number) => void) => void; onLock: (jobs: PlannedJob[]) => void }) {
  const [gpu, setGpu] = useState(() => gpuAt(26.2));
  useEffect(() => { watchHour(hour => { setGpu(gpuAt(hour)); }); }, [watchHour]);
  const fleet = useMemo(() => ({ gpu, until: '02:14' }), [gpu]), tonight = useMemo(() => ({ onLock }), [onLock]);
  const [first, second] = blocks;
  if (!first) return null;
  return <section className="deep" id={first.id} data-block={first.kind} data-world="vega" {...during('vega')}>
    <div className="talk"><SetHeading text={first.content.heading} from="aquila" /><div><p>{first.content.description}</p>{seeProduct(product)}</div></div>
    <Rise><Piece product="vega" name="fleet" className="p-fleet" label={first.content.alt_text} props={fleet} /></Rise>
    {second && <div className="two" id={second.id} data-block={second.kind}><div><h3>{second.content.heading}</h3><p>{second.content.description}</p></div>
      <Rise className="panel"><Piece product="vega" name="tonight" className="p-plan" label={second.content.alt_text} props={tonight} /></Rise></div>}
  </section>;
}

function Question({ block, breaks, product, answer, onAnswer }: { block: LiveBlock; breaks?: number[]; product: NightProduct; answer: string | null; onAnswer: (choice: string) => void }) {
  const narrow = useNarrow(), screen = useScreenHeight();
  const [party, setParty] = useState(false);
  useEffect(() => {
    if (!answer) return;
    setParty(true);
    const timer = window.setTimeout(() => { setParty(false); }, 3200);
    return () => { window.clearTimeout(timer); };
  }, [answer]);
  const props = useMemo(() => ({
    bare: true, bubble: 'auto', foxes: false, height: narrow ? 600 : Math.min(820, screen * 0.92), zoom: narrow ? 1.75 : 1.45, onAnswer,
    asks: answer ? [] : [MORNING_ASK], answered: answer ? 1 : 0, bunnies: answer ? 6 : 4, celebrate: party,
  }), [narrow, screen, onAnswer, answer, party]);
  return <section className="dawn" id={block.id} data-block={block.kind} data-world="worlds" {...during('worlds')}>
    <div className="wake"><SetHeading text={block.content.heading} breaks={breaks} from="vega" />{seeProduct(product)}</div>
    <Piece product="worlds" name="island" className="p-question" label={block.content.alt_text} props={props} pausable />
  </section>;
}

function Ledger({ heading, night, products }: { heading: string; night: Night; products: readonly NightProduct[] }) {
  const list = useRef<HTMLOListElement>(null);
  const [seen, setSeen] = useState(false);
  useEffect(() => list.current ? watchVisible(list.current, ({ visible }) => { if (visible) setSeen(true); }, { rootMargin: '0px 0px -22% 0px' }) : undefined, []);
  return <><SetHeading text={heading} from="worlds" /><ol ref={list} className={seen ? 'seen' : undefined}>{ledger(night).map((row, index) => {
    const product = products.find(app => app.key === row.appKey);
    return <li key={row.at + row.did} className={row.open ? 'open' : undefined} style={{ '--n': index } as CSSProperties}>
      <time>{row.at}</time><span className="mk">{product && <img src={product.icon} alt={product.name} width={44} height={44} />}</span><div className="did"><b>{row.did}</b><span>{row.note}</span></div></li>;
  })}</ol></>;
}

/** The front page is one night. Scroll is the clock, and the morning list is made from what the visitor did. */
export function HomePage({ presentation, model }: { presentation: Presentation; model: NightModel }) {
  const { blocks } = presentation.page;
  const stage = useRef<HTMLDivElement>(null), canvas = useRef<HTMLCanvasElement>(null), valley = useRef<Valley | null>(null);
  const [night, setNight] = useState<Night>(QUIET_NIGHT);
  const frame = useRef({ hour: 18.87, share: 0 }), lights = useRef(2), listener = useRef<(hour: number) => void>();
  lights.current = 2 + night.handed.length;

  const paint = useCallback(() => {
    const { hour, share: travel } = frame.current;
    // Cloud covers the moon through Vega's hours, so it never sits behind her text.
    valley.current?.draw({ hour, travel, cloud: share(hour, 22.9, 24) * (1 - share(hour, 28.4, 29.2)), lights: hour < 20.4 ? 1 : Math.min(12, 1 + lights.current * share(hour, 20.4, 21.2)) });
    stage.current?.style.setProperty('--sky-ink', hour > 29.75 ? '#22334a' : '#fff');
    stage.current?.style.setProperty('--graph', clamp(Math.min((hour - 23.4) / 1.6, (28.6 - hour) / 1.2), 0, 1).toFixed(3));
    listener.current?.(hour);
  }, []);
  const onHour = useCallback((hour: number, travel: number) => { frame.current = { hour, share: travel }; paint(); }, [paint]);
  const watchHour = useCallback((listen: (hour: number) => void) => { listener.current = listen; }, []);
  useEffect(() => {
    const node = canvas.current;
    if (!node) return;
    const small = window.innerWidth < 861;
    valley.current = createValley(node, small ? { horizon: 0.8, sunX: 0.86, moonDrop: 0.05 } : { sunX: 0.8, moonDrop: 0.05 });
    paint();
    let width = window.innerWidth;
    const resize = () => {
      // A phone's address bar changes only the height; the valley stays as it is.
      if (window.innerWidth === width && width < 861) return;
      width = window.innerWidth;
      valley.current?.resize(); paint();
    };
    window.addEventListener('resize', resize);
    return () => { window.removeEventListener('resize', resize); valley.current = null; };
  }, [paint]);
  useEffect(paint, [paint, night.handed.length]);

  const onHand = useCallback((job: HandedJob) => { setNight(now => ({ ...now, handed: [...now.handed, job] })); }, []);
  const onLock = useCallback((planned: PlannedJob[]) => { setNight(now => ({ ...now, planned })); }, []);
  const onAnswer = useCallback((choice: string) => { setNight(now => now.answer ? now : { ...now, answer: choice }); }, []);

  const list = useMemo(() => scenes(blocks), [blocks]);
  const productOf = useCallback((block: LiveBlock) => model.products.find(product => product.key === exhibitOf(block).exhibit.appKey), [model.products]);
  const stops = useMemo(() => list.flatMap((scene): NightStop[] => {
    const product = scene.kind === 'live' ? productOf(scene.blocks[0]) : undefined;
    return scene.kind === 'live' && product ? [{ id: scene.blocks[0].id, product, time: HOURS[product.world].at }] : [];
  }), [list, productOf]);
  const access = bundleAccess(model);
  const get = (label: string) => <GetButton href={model.downloadHref} released={access !== 'waitlist'} label={label} />;
  const downloadNote = access === 'plan' ? 'Sign in with an active plan or trial.'
    : access === 'mixed' ? 'Check availability for your app and system.'
    : access === 'waitlist' ? 'Join the waitlist for your app.' : undefined;

  const live = ([first, ...rest]: readonly [LiveBlock, ...LiveBlock[]]): ReactNode => {
    const product = productOf(first);
    if (!product) return null; // an app that is not public has no scene
    if (product.world === 'aquila') return <Evening key={first.id} block={first} product={product} onHand={onHand} />;
    if (product.world === 'vega') return <Machines key={first.id} blocks={[first, ...rest]} product={product} watchHour={watchHour} onLock={onLock} />;
    return <Question key={first.id} block={first} breaks={model.display(first.id).heading_breaks} product={product} answer={night.answer} onAnswer={onAnswer} />;
  };
  const morning = (block: Block): ReactNode => {
    if (block.kind === 'product-story') return <section key={block.id} className="ledger" id={block.id} data-block={block.kind}><Ledger heading={block.content.heading} night={night} products={model.products} /></section>;
    if (block.kind === 'pricing') return <Prices key={block.id} block={block} model={model} />;
    if (block.kind === 'faq') return <section key={block.id} className="plain" id={block.id} data-block={block.kind}><h2>{block.content.heading}</h2><dl>{block.content.items.map(item => <div key={item.question}><dt>{item.question}</dt><dd>{item.answer}</dd></div>)}</dl></section>;
    return null;
  };
  return <NightFrame presentation={presentation} model={model} page="home" world="vrooli" scroll
    scenery={<><canvas ref={canvas} className="valley" aria-hidden="true" /><div className="graph" aria-hidden="true" /></>} end={<></>}>
    <div ref={stage}>{list.map(scene => {
      if (scene.kind === 'live') return live(scene.blocks);
      if (scene.kind === 'day') return <div key={scene.blocks[0]?.id} className="day" data-world="morning" {...during('day')}>{scene.blocks.map(morning)}</div>;
      const { block } = scene;
      if (block.kind === 'bundle-hero') return <section key={block.id} className="dusk" id={block.id} data-block={block.kind} data-world="vrooli" {...during('vrooli')} aria-label={block.content.accessibility_label}>
        <h1><Lines text={block.content.title} breaks={model.display(block.id).heading_breaks} /></h1>
        <div className="act">{get(block.content.actions[0]?.label ?? '')}<small>{downloadNote ?? block.content.description}</small></div></section>;
      if (block.kind === 'closing-action') return <footer key={block.id} className="end" id={block.id} data-block={block.kind} data-world="morning" {...during('end')}>
        <h2>{block.content.heading}</h2><div className="act">{get(block.content.actions[0]?.label ?? '')}</div><Foot {...model.foot} /></footer>;
      return null;
    })}<Trail page={stage} stops={stops} onHour={onHour} /></div>
  </NightFrame>;
}
