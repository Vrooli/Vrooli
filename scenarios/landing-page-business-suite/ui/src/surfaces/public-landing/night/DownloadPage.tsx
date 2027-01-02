import { useEffect, useId, useMemo, useRef, useState, type FormEvent } from 'react';
import { useHref, useLocation, useNavigate } from 'react-router-dom';
import { useLandingVariant } from '../../../app/providers/useLandingVariant';
import { useUserAuth } from '../../../app/providers/useUserAuth';
import { submitWaitlistEmail } from '../../../shared/api/waitlist';
import type { DownloadApp } from '../../../shared/api/types';
import { updateMetaTags } from '../../../shared/lib/seo';
import { resolveSigningNotice } from '../services/downloads.service';
import { safeHref } from '../presentation/links';
import { canonicalPresentationHref, publicHref, resolvePublicPresentation } from '../presentation/publicIntegration';
import { PublicPresentationState } from '../presentation/PublicPresentationState';
import { useSiteLinks } from '../site/useSiteIdentity';
import { prefersCalm, visitorSystem } from './browser';
import { useNarrow } from './hooks';
import { fileKind, fileName, installersFor, openingSteps, SYSTEMS, useInstaller, type DesktopSystem } from './installers';
import { SystemMark } from './Marks';
import { NightFrame } from './NightFrame';
import { buildNightModel, installersOf, type NightModel, type NightProduct } from './nightModel';
import { Piece } from './Piece';
import { radioKeys } from './radioKeys';
import { EVENING_JOBS, MORNING_ASK } from './samples';
import type { Presentation } from '../presentation/types';
import './styles/download.css';

/** `/download` holds every app; the part after # says which one. */
export function DownloadPage() {
  const { config, request, loading, notFound, canonicalBaseUrl } = useLandingVariant();
  const base = useHref('/'), siteLinks = useSiteLinks(base);
  const ready = useMemo(() => {
    if (!config?.presentation || !request) return undefined;
    try {
      const resolved = resolvePublicPresentation(config.presentation, request, base, config.downloads);
      const model = buildNightModel({ ...resolved, authHref: publicHref('/auth/login', base), siteLinks, catalog: config.pricing, base });
      return { presentation: resolved.presentation, model, downloads: resolved.downloads };
    } catch (error) { console.error('[landing-page-business-suite] download page binding failed', error); return undefined; }
  }, [config, request, base, siteLinks]);
  useEffect(() => {
    if (!ready) return;
    const canonical = canonicalPresentationHref(canonicalBaseUrl ?? document.querySelector<HTMLMetaElement>('meta[name="presentation-canonical-base"]')?.content, '/download');
    updateMetaTags({ title: `Download ${ready.model.products.map(app => app.name).join(', ').replace(/, ([^,]*)$/, ' and $1')}`, description: 'Check availability and access for Windows, macOS and Linux.', canonical, twitterCard: 'summary' });
    Object.assign(document.documentElement.dataset, { experienceState: 'ready', captureReady: 'true' });
    return () => {
      document.querySelector('link[rel="canonical"]')?.remove();
      delete document.documentElement.dataset.experienceState; delete document.documentElement.dataset.captureReady;
    };
  }, [ready, canonicalBaseUrl]);
  if (loading) return <PublicPresentationState state="loading" />;
  if (notFound) return <PublicPresentationState state="not-found" />;
  const first = ready?.model.products[0];
  if (!ready || !first) return <PublicPresentationState state="unavailable" />;
  return <Chooser {...ready} first={first} base={base} />;
}

const HEIGHTS: Record<NightProduct['world'], [number, number]> = { aquila: [620, 620], vega: [494, 540], worlds: [640, 620] };

/** The app itself, running beside the button. */
function View({ product, shown }: { product: NightProduct; shown: boolean }) {
  const narrow = useNarrow(1001), height = HEIGHTS[product.world][narrow ? 1 : 0];
  const props = useMemo((): object => {
    if (product.world === 'aquila') return { height, auto: true, jobs: EVENING_JOBS.slice(0, 2) };
    if (product.world === 'vega') return { gpu: 88, memory: 68, cpu: 41, until: '02:14' };
    return { bare: true, bubble: 'auto', foxes: false, bunnies: 5, height, zoom: narrow ? 1.75 : 1.4, asks: [MORNING_ASK] };
  }, [product.world, height, narrow]);
  const piece = { aquila: 'evening', vega: 'overview', worlds: 'island' }[product.world];
  return <div className={`view v-${product.world}`} hidden={!shown}><Piece product={product.world} name={piece} label={`${product.name}, running with sample data`} props={props} pausable={product.world === 'worlds'} /></div>;
}

function Waitlist({ product, system }: { product: NightProduct; system?: DesktopSystem }) {
  const id = useId();
  const [email, setEmail] = useState(''), [state, setState] = useState<'idle' | 'busy' | 'done' | 'failed'>('idle');
  const submit = async (event: FormEvent) => {
    event.preventDefault();
    setState('busy');
    try { setState((await submitWaitlistEmail(email.trim(), ['download', product.slug, system?.toLowerCase()].filter(Boolean).join('-'))).success ? 'done' : 'failed'); } catch { setState('failed'); }
  };
  return <form className="panel wait" onSubmit={event => { void submit(event); }}>
    <label htmlFor={id}>{system ? `Not out for ${system} yet.` : 'Not out yet.'} Get one email when it is.</label>
    {state !== 'done' && <div><input id={id} type="email" required autoComplete="email" placeholder="you@example.com" value={email} onChange={event => { setEmail(event.target.value); }} /><button type="submit" className="go" disabled={state === 'busy'}>Tell me</button></div>}
    <p role="status">{state === 'done' ? 'Done. One email, on release day.' : state === 'failed' ? 'That didn’t save. Try again.' : ''}</p></form>;
}

const size = (bytes?: number) => bytes && bytes > 0 ? `${String(Math.max(1, Math.round(bytes / 1_000_000)))} MB` : undefined;

function CopyButton({ text }: { text: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    try { await navigator.clipboard.writeText(text); setCopied(true); window.setTimeout(() => { setCopied(false); }, 1800); } catch { /* no clipboard here: the text can still be selected */ }
  };
  return <button type="button" className="copy" onClick={() => { void copy(); }}>{copied ? 'Copied' : 'Copy'}</button>;
}

function Chooser({ presentation, model, downloads, first, base }: { presentation: Presentation; model: NightModel; downloads: readonly DownloadApp[]; first: NightProduct; base: string }) {
  const location = useLocation(), navigate = useNavigate(), auth = useUserAuth();
  const product = model.products.find(app => app.slug === location.hash.slice(1)) ?? first;
  const [visited, setVisited] = useState<readonly string[]>([]), [got, setGot] = useState<readonly string[]>([]);
  const [visitor] = useState(visitorSystem), [system, setSystem] = useState<DesktopSystem>(visitor || 'Windows'), [kind, setKind] = useState(0);
  const [shared, setShared] = useState(false);
  const { state, fetchInstaller, reset } = useInstaller(base);
  const after = useRef<HTMLElement>(null);
  const entry = downloads.find(app => app.app_key === product.key);
  const installers = useMemo(() => installersOf(entry), [entry]);
  const options = installersFor(installers, system), asset = options[kind % Math.max(1, options.length)], other = options[(kind + 1) % Math.max(1, options.length)];
  const { refreshSession } = auth, gated = Boolean(asset?.requires_entitlement);
  useEffect(() => { if (gated) void refreshSession(); }, [gated, refreshSession]);
  useEffect(() => { setVisited(now => now.includes(product.key) ? now : [...now, product.key]); }, [product.key]);
  useEffect(() => { reset(); setKind(0); }, [product.key, system, reset]);

  const choose = (app: NightProduct) => { navigate({ search: location.search, hash: app.slug }, { replace: true }); };
  const download = async (wanted = asset, app = product) => {
    if (!wanted || !await fetchInstaller(wanted)) return;
    setGot(now => [...now, app.key]);
    after.current?.focus({ preventScroll: true });
    after.current?.scrollIntoView({ block: 'center', behavior: prefersCalm() ? 'auto' : 'smooth' });
  };
  const pass = async () => { // the apps run on a computer, so a phone passes the page on
    // The other device starts a new visit. Never share account return
    // parameters or copy an anonymous attribution claim across devices.
    const url = new URL(`#${product.slug}`, window.location.origin + window.location.pathname).href;
    try {
      if (typeof navigator.share === 'function') await navigator.share({ title: `Download ${product.name}`, url });
      else { await navigator.clipboard.writeText(url); setShared(true); window.setTimeout(() => { setShared(false); }, 2200); }
    } catch { /* closed by the visitor */ }
  };

  const out = installers.length > 0, notice = resolveSigningNotice(entry?.metadata, asset?.metadata);
  const signIn = `${model.accountHref ?? '/auth/login'}?next=${encodeURIComponent(`/download#${product.slug}`)}`;
  const rest = model.products.filter(app => app.key !== product.key && !got.includes(app.key) && model.released.has(app.key));
  const sent = state.status === 'sent' && asset;
  return <NightFrame presentation={presentation} model={model} page="download" world={product.world}
    scenery={<div className="backs" aria-hidden="true"><i className="b-aquila" /><i className="b-vega" /><i className="b-worlds" /></div>}>
    <section className="pick" data-block="download" id="installers">
      <div className="ask">
        <div className="apps" role="radiogroup" aria-label="App" onKeyDown={radioKeys}>{model.products.map(app =>
          <button key={app.key} type="button" role="radio" aria-checked={app.key === product.key} tabIndex={app.key === product.key ? 0 : -1} onClick={() => { choose(app); }}><img src={app.icon} alt="" width={44} height={44} /><span>{app.name}</span></button>)}</div>
        <h1>{product.tagline}</h1>
        {!out ? <Waitlist key={product.key} product={product} /> : visitor === '' ? <div className="panel">
          <button type="button" className="go" onClick={() => { void pass(); }}>{shared ? 'Link copied' : 'Send to my computer'}</button><p className="under">{model.released.get(product.key) === 'plan'
            ? 'Open this link on your computer and sign in with an active plan or trial.'
            : 'Open this link on your computer to check access.'}</p></div>
          : <div className="panel">
            <div className="sys" role="radiogroup" aria-label="Your system" onKeyDown={radioKeys}>{SYSTEMS.map(option =>
              <button key={option} type="button" role="radio" aria-checked={option === system} tabIndex={option === system ? 0 : -1} onClick={() => { setSystem(option); }}><SystemMark system={option} />{option}</button>)}</div>
            {asset ? <>
              {gated && !auth.isAuthenticated && !auth.isSessionLoading ? <a className="go" href={signIn}>Sign in to download</a>
                : <button type="button" className="go" data-busy={state.status === 'busy' ? '' : undefined} disabled={state.status === 'busy'} onClick={() => { void download(); }}>
                  <span className="gi" aria-hidden="true"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.6" strokeLinecap="round" strokeLinejoin="round"><path className="arrow" d="M12 3.5v12m-5.5-5.5 5.5 5.5 5.5-5.5" /><path d="M4.5 20.5h15" /></svg></span>
                  <span>Download {product.name} for {system}</span></button>}
              <p className="under"><span role="status">{state.status === 'failed' ? state.message : gated ? 'Requires an active plan or trial.' : 'Free. No account needed.'}</span>
                {state.status === 'failed' && state.signIn && <a href={signIn}>Sign in</a>}
                {other && other !== asset && <button type="button" onClick={() => { setKind(kind + 1); }}>Get the .{fileKind(other)} instead</button>}</p>
            </> : <Waitlist key={`${product.key}-${system}`} product={product} system={system} />}
          </div>}
      </div>
      <div className="show">{model.products.map(app => visited.includes(app.key) || app.key === product.key ? <View key={app.key} product={app} shown={app.key === product.key} /> : null)}</div>
    </section>
    <section className="after" ref={after} hidden={!sent} tabIndex={-1} aria-live="polite">{sent && <>
      <h2>{product.name} is on its way.</h2>
      <ol>{openingSteps(asset, system, product.name, Boolean(notice)).map(step => <li key={step.title}><span>{step.title}</span>{step.note && <small>{step.note}</small>}</li>)}</ol>
      <p className="again">Nothing happened? <button type="button" onClick={() => { void download(); }}>Download it again</button></p>
      {rest.length > 0 && <div className="rest"><h3>Take the others too</h3><div>{rest.map(app => <button key={app.key} type="button" onClick={() => { choose(app); }}><img src={app.icon} alt="" width={38} height={38} />{app.name}</button>)}</div></div>}</>}</section>
    {asset && <section className="fine">
      <details><summary>File details</summary><dl><dt>Version</dt><dd>{asset.release_version}</dd>{fileName(asset) !== 'the file' && <><dt>File</dt><dd>{fileName(asset)}</dd></>}
        {size(asset.artifact_size_bytes) && <><dt>Size</dt><dd>{size(asset.artifact_size_bytes)}</dd></>}
        {asset.checksum && <><dt>SHA-256</dt><dd><code>{asset.checksum}</code><CopyButton text={asset.checksum} /></dd></>}</dl></details>
      {asset.release_notes && <details><summary>What’s new</summary><p>{asset.release_notes}</p></details>}
      {notice && <details><summary>{notice.title}</summary><p>{notice.body}{safeHref(notice.link_url) && <> <a href={safeHref(notice.link_url)} target="_blank" rel="noreferrer noopener">{notice.link_label ?? 'Learn more'}</a></>}</p></details>}
    </section>}
  </NightFrame>;
}
