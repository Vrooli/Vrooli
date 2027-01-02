import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import type { Presentation } from '../presentation/types';
import { prefersCalm, sectionHref, watchSize } from './browser';
import { Foot } from './Bar';
import { useNarrow, useScreenHeight } from './hooks';
import widePicture from './img/horizon-wide.webp';
import tallPicture from './img/horizon-phone.webp';
import { NightFrame } from './NightFrame';
import { exhibitOf, type LiveBlock, type NightModel, type NightProduct } from './nightModel';
import { Piece } from './Piece';
import { Fare } from './Prices';
import { COLOUR_ASK, GUIDE_ASK, HOURS } from './samples';
import { Rise, SetHeading } from './Type';
import './styles/aquila.css';
import './styles/vega.css';
import './styles/worlds.css';

export interface AppPageProps { presentation: Presentation; model: NightModel; product: NightProduct; onArtifactSelect?: (blockId: string, artifactId: string) => void }

/** A page's content by the part each block plays. */
function parts({ blocks }: Presentation['page'], product: NightProduct) {
  const live = blocks.filter((block): block is LiveBlock => block.kind === 'product-demo');
  if (live.some(block => exhibitOf(block).exhibit.appKey !== product.key)) throw new Error('An app page shows only its own app');
  return {
    hero: blocks.find(block => block.kind === 'product-hero'),
    opening: live.filter(block => exhibitOf(block).exhibit.place === 'opening'),
    sections: blocks.filter(block => block.kind === 'product-story' || (block.kind === 'product-demo' && exhibitOf(block).exhibit.place === 'section')),
    closing: blocks.find(block => block.kind === 'closing-action'),
  };
}

const Badge = ({ text }: { text?: string }) => text ? <p className="soon">{text}</p> : null;

/* ---- Aquila: the page is a conversation, and every window in it is the app's own ---- */

const AGENTS: Readonly<Record<string, string>> = { claude: 'Claude', codex: 'Codex', opencode: 'OpenCode', grok: 'Grok', agy: 'Antigravity' };
const TURN_COLOURS = ['#7dd3fc', '#7dd3fc', '#f0abfc', '#fdba74', '#a7f3d0'];
const TURN_HEIGHTS: Readonly<Record<string, readonly [number, number]>> = { pane: [600, 640], workspace: [620, 660], files: [560, 500] };

function Start({ block, next }: { block: LiveBlock; next?: string }) {
  const [agent, setAgent] = useState('claude');
  const props = useMemo(() => ({ art: false, machines: true, onChoose: setAgent }), []);
  return <div className="start" id={block.id} data-block={block.kind}><Piece product="aquila" name="launcher" className="p-launcher" label={block.content.alt_text} props={props} />
    {next && <a className="go" href={sectionHref(next)}>Start with {AGENTS[agent] ?? 'it'}</a>}</div>;
}

/** As tall as its picture, so there are no bars above or below it. */
function BrowserScreen({ block, onArtifactSelect }: { block: LiveBlock } & Pick<AppPageProps, 'onArtifactSelect'>) {
  const narrow = useNarrow(), node = useRef<HTMLDivElement>(null);
  const [width, setWidth] = useState(0);
  useEffect(() => {
    const box = node.current;
    if (!box) return;
    const read = () => { setWidth(box.clientWidth); };
    read();
    return watchSize(box, read);
  }, []);
  const picture = (Math.max(320, width) - 20) * 760 / 1120, height = narrow ? Math.round(picture + 108) : Math.min(860, Math.round(picture + 124));
  const props = useMemo(() => ({ loop: true, height, onHandBack: () => onArtifactSelect?.(block.id, 'browser_handoff') }), [height, block.id, onArtifactSelect]);
  return <section className="web" id={block.id} data-block={block.kind}><SetHeading text={block.content.heading} /><p>{block.content.description} In this example, take control to pause the visit. Release to let the agent continue.</p>
    <Rise className="screen"><div ref={node}>{width > 0 && <Piece product="aquila" name="browser" className="p-browser" label={block.content.alt_text} props={props} style={{ '--tall': `${String(height)}px` } as CSSProperties} />}</div></Rise></section>;
}

/** A bubble is as wide as its longest line, not as wide as the space it was offered. */
function Bubble({ children }: { children: string }) {
  const node = useRef<HTMLHeadingElement>(null);
  useEffect(() => {
    const box = node.current;
    if (!box?.parentElement) return;
    let width = -1;
    const hug = () => {
      if (window.innerWidth === width) return;
      width = window.innerWidth;
      box.style.width = '';
      const range = document.createRange();
      range.selectNodeContents(box);
      if (typeof range.getBoundingClientRect !== 'function') return;
      const style = getComputedStyle(box);
      box.style.width = `${String(Math.ceil(range.getBoundingClientRect().width + parseFloat(style.paddingLeft) + parseFloat(style.paddingRight)) + 1)}px`;
    };
    hug();
    window.addEventListener('resize', hug);
    return () => { window.removeEventListener('resize', hug); };
  }, [children]);
  return <h2 ref={node} className="you">{children}</h2>;
}

function Turn({ block, note, onArtifactSelect }: { block: LiveBlock; note?: string } & Pick<AppPageProps, 'onArtifactSelect'>) {
  const { exhibit } = exhibitOf(block), narrow = useNarrow(), heights = TURN_HEIGHTS[exhibit.piece];
  const props = useMemo(() => ({ ...(heights ? { height: heights[narrow ? 0 : 1] } : {}), ...(exhibit.piece === 'tab' ? { onDecision: () => onArtifactSelect?.(block.id, 'tab_decision') } : {}), ...(exhibit.piece === 'files' ? { file: 'release-notes.md', onCodeSelect: () => onArtifactSelect?.(block.id, 'code') } : {}) }), [heights, narrow, exhibit.piece, block.id, onArtifactSelect]);
  return <section className="turn" id={block.id} data-block={block.kind}><Bubble>{block.content.heading}</Bubble><p className="say">{block.content.description}{exhibit.piece === 'tab' && ' Try either choice here. Your tabs stay private.'}</p>
    <Rise className={`window p-${exhibit.piece}`}><Piece product="aquila" name={exhibit.piece} label={block.content.alt_text} props={props} /></Rise>{note && <p className="note">{note}</p>}</section>;
}

/** The list beside the conversation follows it, like Aquila's own session list. */
function useReading(ids: readonly string[]) {
  const [at, setAt] = useState<string>(), [read, setRead] = useState<ReadonlySet<string>>(new Set());
  useEffect(() => {
    if (typeof IntersectionObserver === 'undefined') return;
    const observer = new IntersectionObserver(entries => {
      const id = entries.find(entry => entry.isIntersecting)?.target.id;
      if (id) { setAt(id); setRead(now => new Set([...now, id])); }
    }, { rootMargin: '-35% 0px -60%' });
    for (const id of ids) { const node = document.getElementById(id); if (node) observer.observe(node); }
    return () => { observer.disconnect(); };
  }, [ids]);
  return { at, read };
}

export function AquilaPage({ presentation, model, product, onArtifactSelect }: AppPageProps) {
  const { hero, opening, sections, closing } = parts(presentation.page, product);
  const live = sections.filter((block): block is LiveBlock => block.kind === 'product-demo');
  const screens = live.filter(block => exhibitOf(block).exhibit.piece === 'browser'), turns = live.filter(block => !screens.includes(block));
  const key = turns.map(block => block.id).join(), ids = useMemo(() => key.split(',').filter(Boolean), [key]);
  const { at, read } = useReading(ids), list = useRef<HTMLOListElement>(null);
  useEffect(() => {
    const link = at ? list.current?.querySelector<HTMLElement>('a[aria-current="true"]') : undefined;
    // On a phone the list is a row of tabs, so the current one is kept in view.
    if (link?.parentElement && list.current && list.current.scrollWidth > list.current.clientWidth) list.current.scrollTo({ left: link.parentElement.offsetLeft - 16, behavior: prefersCalm() ? 'auto' : 'smooth' });
  }, [at]);
  return <NightFrame presentation={presentation} model={model} page="aquila" world="aquila">
    <header className="launch" id={hero?.id} data-block={hero?.kind}>
      <picture className="sky"><source media="(max-width:860px)" srcSet={tallPicture} /><img src={widePicture} alt="" width={2172} height={674} /></picture>
      {hero && <div className="hello"><SetHeading as="h1" text={hero.content.title} breaks={model.display(hero.id).heading_breaks} /><p>{hero.content.description}</p></div>}
      {opening.map(block => <Start key={block.id} block={block} next={screens[0]?.id ?? ids[0]} />)}
    </header>
    {screens.map(block => <BrowserScreen key={block.id} block={block} onArtifactSelect={onArtifactSelect} />)}
    <div className="work">
      <nav className="list" aria-label="On this page"><h2>This page</h2><ol ref={list}>{turns.map((block, index) =>
        <li key={block.id} style={{ '--c': TURN_COLOURS[index % TURN_COLOURS.length] } as CSSProperties}><a href={sectionHref(block.id)} className={read.has(block.id) ? 'read' : undefined} aria-current={at === block.id ? 'true' : undefined}><b>{model.display(block.id).eyebrow ?? block.content.heading}</b></a></li>)}</ol></nav>
      <div className="thread">{turns.map(block => <Turn key={block.id} onArtifactSelect={onArtifactSelect} block={block} note={model.display(block.id).note} />)}</div>
    </div>
    {closing && <section className="last" id={closing.id} data-block={closing.kind}><SetHeading text={closing.content.heading} /><Fare product={product} model={model} />{closing.content.description && <p>{closing.content.description}</p>}</section>}
  </NightFrame>;
}

/* ---- Vega: an instrument, with an invented machine on it ---- */

function Fleet({ block }: { block: LiveBlock }) {
  const props = useMemo(() => ({ gpu: 88, until: '02:14' }), []);
  return <Piece product="vega" name="fleet" className="p-fleet" label={block.content.alt_text} props={props} />;
}

function Tonight({ block, badge }: { block: LiveBlock; badge?: string }) {
  const [planned, setPlanned] = useState(0);
  const props = useMemo(() => ({ onLock: (jobs: readonly unknown[]) => { setPlanned(jobs.length); } }), []);
  return <section className="slow" id={block.id} data-block={block.kind}><div className="ask"><SetHeading live text={planned >= 3 ? 'Sleep well.' : block.content.heading} /><p>{block.content.description}</p><Badge text={badge} /></div>
    <Rise className="board"><Piece product="vega" name="tonight" className="p-plan" label={block.content.alt_text} props={props} /></Rise></section>;
}

function Readings({ block }: { block: LiveBlock }) {
  const hours = Object.keys(HOURS) as (keyof typeof HOURS)[];
  const [hour, setHour] = useState<keyof typeof HOURS>('03:00');
  return <section className="slow" id={block.id} data-block={block.kind}><div className="ask"><SetHeading text={block.content.heading} />
    <p className="pick" role="group" aria-label="Which hour">{hours.map(option => <button key={option} type="button" aria-pressed={option === hour} onClick={() => { setHour(option); }}>{option}</button>)}</p></div>
    <Rise><Piece product="vega" name="overview" className="p-overview" label={block.content.alt_text} props={HOURS[hour]} /></Rise></section>;
}

export function VegaPage({ presentation, model, product }: AppPageProps) {
  const { hero, opening, sections, closing } = parts(presentation.page, product);
  return <NightFrame presentation={presentation} model={model} page="vega" world="vega">
    {hero && <section className="top" id={hero.id} data-block={hero.kind}><SetHeading as="h1" text={hero.content.title} breaks={model.display(hero.id).heading_breaks} /><p>{hero.content.description}</p></section>}
    {opening.map(block => <div key={block.id} id={block.id} data-block={block.kind}><Fleet block={block} /><div className="under"><Badge text={model.display(block.id).badge} /></div></div>)}
    {sections.map((block): ReactNode => {
      const display = model.display(block.id);
      if (block.kind === 'product-story') return <section key={block.id} className="look" id={block.id} data-block={block.kind}><SetHeading text={block.content.heading} breaks={display.heading_breaks} /><div>{block.content.items.map(item => <p key={item.title}>{item.title}</p>)}</div></section>;
      if (block.kind !== 'product-demo') return null;
      const { piece } = exhibitOf(block).exhibit;
      if (piece === 'tonight') return <Tonight key={block.id} block={block} badge={display.badge} />;
      if (piece === 'overview') return <Readings key={block.id} block={block} />;
      return <section key={block.id} className="week" id={block.id} data-block={block.kind}><div className="ask"><SetHeading text={block.content.heading} /><p>{block.content.description}</p></div>
        <Rise className="board"><Piece product="vega" name={piece} className={`p-${piece}`} label={block.content.alt_text} /></Rise></section>;
    })}
    {closing && <section className="last" id={closing.id} data-block={closing.kind}><SetHeading text={closing.content.heading} /><Fare product={product} model={model} /></section>}
  </NightFrame>;
}

/* ---- Worlds: live islands from the app, with its own sample agents ---- */

const ORBIT = { class: 'dark', 'data-world': 'orbit' };

function Garden({ block, tall }: { block: LiveBlock; tall: (most: number) => number }) {
  const narrow = useNarrow();
  const [answered, setAnswered] = useState(false), [party, setParty] = useState(false);
  const onAnswer = useCallback(() => { setAnswered(true); setParty(true); }, []);
  useEffect(() => {
    if (!party) return;
    const timer = window.setTimeout(() => { setParty(false); }, 3200);
    return () => { window.clearTimeout(timer); };
  }, [party]);
  const height = narrow ? 600 : tall(780);
  const props = useMemo(() => ({ bare: true, bubble: 'auto', foxes: false, height, zoom: narrow ? 1.7 : 1.5, onAnswer, asks: answered ? [] : [GUIDE_ASK], answered: answered ? 1 : 0, bunnies: answered ? 6 : 4, celebrate: party }), [height, narrow, onAnswer, answered, party]);
  return <section className="ask" id={block.id} data-block={block.kind}><div className="txt"><SetHeading text={block.content.heading} /><p>{block.content.description}</p></div>
    <Piece product="worlds" name="island" className="p-garden" label={block.content.alt_text} props={props} pausable /></section>;
}

function Stroll({ block, height }: { block: LiveBlock; height: number }) {
  const narrow = useNarrow(), scene = useRef<HTMLDivElement>(null);
  const [walk, setWalk] = useState(false);
  const props = useMemo(() => ({ height, zoom: narrow ? 1.7 : 1.4, bunnies: 8, walk }), [height, narrow, walk]);
  const toggle = () => { setWalk(!walk); scene.current?.scrollIntoView({ block: 'center', behavior: prefersCalm() ? 'auto' : 'smooth' }); };
  return <section className="walk" id={block.id} data-block={block.kind}><div className="txt"><SetHeading text={block.content.heading} />{block.content.description && <p>{block.content.description}</p>}
    <button type="button" className="btn" aria-pressed={walk} onClick={toggle}>{walk ? 'Back to the map' : 'Take a walk'}</button></div>
    <div ref={scene}><Piece product="worlds" name="island" className="p-stroll" label={block.content.alt_text} props={props} pausable /></div></section>;
}

export function WorldsPage({ presentation, model, product }: AppPageProps) {
  const { hero, opening, sections, closing } = parts(presentation.page, product);
  const narrow = useNarrow(), screen = useScreenHeight();
  const tall = (most: number) => narrow ? 430 : Math.min(most, screen * 0.94), height = tall(820);
  const sea = useMemo(() => ({ crowd: true, asks: [COLOUR_ASK], bunnies: 8, height: narrow ? 400 : Math.min(860, screen * 0.92), zoom: narrow ? 1.4 : 1.12 }), [narrow, screen]);
  const roster = useMemo(() => ({ asking: ['sample-nova'] }), []);
  const orbit = useMemo(() => ({ world: 'orbit', night: true, height, zoom: narrow ? 1.7 : 1.45 }), [height, narrow]);
  return <NightFrame presentation={presentation} model={model} page="worlds" world="worlds"
    end={closing && <section className="shore" id={closing.id} data-block={closing.kind}><div><h2>{closing.content.heading}</h2><Fare product={product} model={model} /><Foot {...model.foot} /></div></section>}>
    <section className="home" id={hero?.id} data-block={hero?.kind}>{hero && <div className="txt"><SetHeading as="h1" text={hero.content.title} breaks={model.display(hero.id).heading_breaks} /><p>{hero.content.description}</p></div>}
      {opening.map(block => exhibitOf(block).exhibit.piece === 'roster'
        ? <Piece key={block.id} product="worlds" name="roster" className="roster" label={block.content.alt_text} props={roster} />
        : <Piece key={block.id} product="worlds" name="island" className="p-sea" label={block.content.alt_text} props={sea} pausable />)}</section>
    {sections.map(block => {
      if (block.kind !== 'product-demo') return null;
      const { name } = exhibitOf(block);
      if (name === 'worlds-question') return <Garden key={block.id} block={block} tall={tall} />;
      if (name === 'worlds-stroll') return <Stroll key={block.id} block={block} height={height} />;
      return <section key={block.id} className="night" id={block.id} data-block={block.kind}><div className="txt"><SetHeading text={block.content.heading} />{block.content.description && <p>{block.content.description}</p>}</div>
        <Piece product="worlds" name="island" className="p-orbit" label={block.content.alt_text} props={orbit} dress={ORBIT} pausable /></section>;
    })}
  </NightFrame>;
}
