import { useEffect, useRef, useState, type CSSProperties, type KeyboardEvent } from 'react';
import type { Block } from '../presentation/types';
import { clamp, prefersCalm, visitorSystem, watchSize } from './browser';
import { SystemMark } from './Marks';
import type { NightModel, NightProduct } from './nightModel';
import { shortPrice, yearlySaving, type Plan, type Rate } from './offers';
import { createValley, type House, type Valley } from './valley';
import './styles/price.css';

type Cycle = 'month' | 'year';

/** Arrow keys move through a radio group, as they do in a native one. */
export function radioKeys(event: KeyboardEvent<HTMLElement>) {
  const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[event.key];
  if (!step) return;
  event.preventDefault();
  const list = [...event.currentTarget.querySelectorAll<HTMLElement>('[role=radio]')];
  const next = list[(list.indexOf(document.activeElement as HTMLElement) + step + list.length) % list.length];
  next?.click(); next?.focus();
}

/** Digits roll to the new price. A screen reader gets the plain number. */
function Rolling({ text }: { text: string }) {
  const [calm] = useState(prefersCalm);
  if (calm) return <b>{text}</b>;
  const characters = [...text];
  return <b><span className="sr">{text}</span>{characters.map((character, index) => /\d/.test(character)
    // Counted from the right, so the units stay the units when a price gains a digit.
    ? <span key={`d${String(characters.length - index)}`} className="dg" aria-hidden="true"><i style={{ '--d': character } as CSSProperties}>{Array.from({ length: 10 }, (_, digit) => <u key={digit}>{digit}</u>)}</i></span>
    : <span key={`c${String(characters.length - index)}`} aria-hidden="true">{character}</span>)}</b>;
}

const WIDE_TOWN: readonly House[] = [[.86, .74, 1], [.7, .66, .62], [.95, .62, .7], [.77, .82, .85], [.62, .72, .5], [.93, .84, .9], [.68, .84, .62], [.82, .6, .5], [.97, .74, .5], [.58, .8, .42], [.75, .72, .5], [.9, .54, .4], [.86, .88, .6], [.66, .57, .36]];
const TALL_TOWN: readonly House[] = [[.86, .33, .62], [.7, .37, .46], [.94, .44, .5], [.8, .47, .55], [.62, .3, .36], [.9, .57, .6], [.72, .53, .42], [.95, .24, .36], [.93, .68, .55], [.84, .64, .42], [.7, .23, .3], [.8, .27, .3], [.96, .77, .45], [.86, .74, .4]];
/** How many windows are lit for each size of plan. A bigger plan is a busier valley. */
const LIT = [1, 4, 8, 14];

function Town({ lights }: { lights: number }) {
  const canvas = useRef<HTMLCanvasElement>(null), town = useRef<Valley | null>(null), lit = useRef(lights), want = useRef(lights);
  want.current = lights;
  useEffect(() => {
    const node = canvas.current;
    if (!node) return;
    let width = 0;
    const build = () => {
      if (node.clientWidth === width) return;
      width = node.clientWidth;
      town.current = createValley(node, { horizon: 0.42, sunX: 1.6, moonDrop: 0.02, village: width < 480 ? TALL_TOWN : WIDE_TOWN });
      lit.current = want.current;
      town.current?.draw({ hour: 21.6, travel: 0.35, lights: lit.current });
    };
    build();
    return watchSize(node, build);
  }, []);
  useEffect(() => {
    let frame = 0;
    const step = () => {
      lit.current += (lights - lit.current) * (prefersCalm() ? 1 : 0.1);
      if (Math.abs(lights - lit.current) < 0.03) lit.current = lights;
      town.current?.draw({ hour: 21.6, travel: 0.35, lights: lit.current });
      if (lit.current !== lights) frame = requestAnimationFrame(step);
    };
    if (lit.current !== lights) step();
    return () => { cancelAnimationFrame(frame); };
  }, [lights]);
  return <canvas ref={canvas} aria-hidden="true" />;
}

const Gets = ({ items }: { items: readonly string[] }) => <ul>{items.map(item => <li key={item}>{item}</li>)}</ul>;

function FreeCard({ model }: { model: NightModel }) {
  const [system] = useState(visitorSystem);
  const allOpen = model.products.every(app => model.released.get(app.key) === 'open');
  if (!allOpen) return <article className="offer free"><h3>Downloads</h3>
    <Gets items={model.products.map(app => {
      const access = model.released.get(app.key);
      return app.name + ' · ' + (access === 'open' ? 'Free' : access === 'plan' ? 'Plan or trial' : access === 'mixed' ? 'Check your system' : 'Waitlist');
    })} />
    <a className="btn" href={model.downloadHref}>Check availability</a></article>;
  const out = model.released.size > 0;
  return <article className="offer free"><h3>Free</h3><p className="amount"><b>$0</b></p>
    <Gets items={[model.products.length === 3 ? 'All three apps' : 'Every app', 'Your own agent accounts', 'No sign-up']} />
    <a className="btn" href={model.downloadHref}>{out && <SystemMark system={system} />}{out ? 'Download' : 'Tell me when it’s out'}</a></article>;
}

function OneApp({ model }: { model: NightModel }) {
  const [key, setKey] = useState(model.products[0]?.key);
  const app = model.products.find(product => product.key === key);
  if (!app) return null;
  const access = model.released.get(app.key);
  const plan = model.offers.single[app.key], rate = plan?.month ?? plan?.year;
  return <article className="offer one" data-app={app.world}><h3>One app</h3>
    <div className="pickapp" role="radiogroup" aria-label="App" onKeyDown={radioKeys}>{model.products.map(product =>
      <button key={product.key} type="button" role="radio" aria-checked={product.key === key} tabIndex={product.key === key ? 0 : -1} onClick={() => { setKey(product.key); }}><img src={product.icon} alt="" width={30} height={30} />{product.name}</button>)}</div>
    {!rate && access !== 'open' ? <p className="amount"><b>{!access ? 'Waitlist' : access === 'plan' ? 'Plan or trial' : 'Check access'}</b></p> : <p className="amount" aria-live="polite"><Rolling text={rate ? shortPrice(rate.cents, rate.currency, model.locale) : '$0'} /><span>{rate ? plan?.month ? 'a month' : 'a year' : ''}</span></p>}
    <Gets items={plan && rate ? rate.features : access !== 'open' ? [] : [`All of ${app.name}`, 'Every update', 'No sign-up']} />
    {plan && rate ? <a className="btn" href={rate.href}>Get {rate.name}</a>
      : <a className="btn" href={`${model.downloadHref}#${app.slug}`}>{access ? `Download ${app.name}` : `Join the ${app.name} waitlist`}</a>}</article>;
}

function coveredProducts(model: NightModel, rate: Rate) {
  return model.products.filter(product => rate.apps.includes(product.key));
}

function suiteTitle(model: NightModel, rate: Rate) {
  const covered = coveredProducts(model, rate);
  if (!covered.length || covered.length !== model.products.length ||
      covered.some(app => !model.released.has(app.key))) return 'Business Suite';
  return covered.length === 3 ? 'All three' : 'Business Suite';
}

function EveryApp({ plans, cycle, model }: { plans: readonly Plan[]; cycle: Cycle; model: NightModel }) {
  const [size, setSize] = useState(0);
  const plan = plans[size] ?? plans[0];
  const yearly = cycle === 'year' && plan?.year ? plan.year : undefined, rate = yearly ?? plan?.month ?? plan?.year;
  if (!plan || !rate) return null;
  const billedYearly = rate === plan.year;
  const equivalent = billedYearly ? shortPrice(Math.round(rate.cents / 12), rate.currency, model.locale) : '';
  const covered = coveredProducts(model, rate);
  const listed = covered.filter(app => model.released.has(app.key));
  const waiting = covered.filter(app => !model.released.has(app.key));
  return <article className="offer all"><Town lights={LIT[size] ?? 14} /><div className="in">
    <h3>{suiteTitle(model, rate)}<span className="trio" aria-hidden="true">{covered.map(product => <img key={product.key} src={product.icon} alt="" width={34} height={34} />)}</span></h3>
    <p className="amount" data-yearly={billedYearly || undefined} aria-live="polite"><Rolling text={shortPrice(rate.cents, rate.currency, model.locale)} />
      <span>{billedYearly ? `billed yearly · ${rate.cents % 12 ? 'about ' : ''}${equivalent} per month` : 'a month'}</span></p>
    {plans.length > 1 && <div className="size" role="radiogroup" aria-label="Who it is for" onKeyDown={radioKeys} style={{ '--n': plans.length, '--at': size, '--ax': size % 2, '--ay': size >> 1 } as CSSProperties}>
      <i className="thumb" />{plans.map((option, index) => <button key={option.tier} type="button" role="radio" aria-checked={index === size} tabIndex={index === size ? 0 : -1} onClick={() => { setSize(clamp(index, 0, plans.length - 1)); }}>{option.audience}</button>)}</div>}
    <Gets items={rate.features} />
    {listed.length > 0 && <p className="download-waitlist">{listed.length === 1 ? 'Installer listed' : 'Installers listed'} · {listed.map(app => app.name).join(', ')}</p>}
    {waiting.length > 0 && <p className="download-waitlist">Download waitlist · {waiting.map(app => app.name).join(', ')}</p>}
    <a className="btn" href={rate.href}>Get {rate.name}</a></div></article>;
}

export function Prices({ block, model }: { block: Extract<Block, { kind: 'pricing' }>; model: NightModel }) {
  const [cycle, setCycle] = useState<Cycle>('month');
  const { suite } = model.offers, saving = yearlySaving(suite);
  return <section className="cost" id={block.id} data-block={block.kind}>
    <header><h2>{block.content.heading}</h2>{suite.some(plan => plan.month && plan.year) && <div className="cycle" role="group" aria-label="Billing">
      <button type="button" aria-pressed={cycle === 'month'} onClick={() => { setCycle('month'); }}>Monthly</button>
      <button type="button" aria-pressed={cycle === 'year'} onClick={() => { setCycle('year'); }}>Yearly{saving > 0 && <em> {saving}% off</em>}</button></div>}</header>
    <div className="offers"><FreeCard model={model} /><OneApp model={model} /><EveryApp plans={suite} cycle={cycle} model={model} /></div>
    {block.content.description && <p className="topup">{block.content.description}</p>}
  </section>;
}

/** The price line on one app's own page: free, that app's plan if it has one, then everything. */
export function Fare({ product, model }: { product: NightProduct; model: NightModel }) {
  const plan = model.offers.single[product.key], rate = plan?.month ?? plan?.year, start = model.offers.suite.find(option => option.month?.apps.includes(product.key))?.month;
  const access = model.released.get(product.key);
  const cells = [
    { price: access === 'open' ? '$0' : access ? 'Access' : 'Waitlist', name: product.name, note: access === 'open' ? 'Free download' : access === 'plan' ? 'Plan or trial required' : access ? 'Check your system' : 'Tell me when it’s out', href: `${model.downloadHref}#${product.slug}` },
    ...(plan && rate ? [{ price: shortPrice(rate.cents, rate.currency, model.locale), name: plan.name, note: plan.month ? 'a month' : 'a year', href: rate.href }] : []),
    ...(start ? [{ price: shortPrice(start.cents, start.currency, model.locale), name: suiteTitle(model, start) === 'All three' ? 'All three apps' : 'Business Suite', note: 'a month', href: model.pricesHref }] : []),
  ];
  return <nav className="fare" aria-label="Price" style={{ '--n': cells.length } as CSSProperties}>{cells.map(cell => <a key={cell.name} href={cell.href}><b>{cell.price}</b><span>{cell.name}</span><small>{cell.note}</small></a>)}</nav>;
}
