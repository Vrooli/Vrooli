import { useEffect, useId, useMemo } from 'react';
import { Link, useLocation, useSearchParams } from 'react-router-dom';
import { ArrowRight, Check, Compass, RotateCw } from 'lucide-react';
import { SiteShell } from './SiteShell';
import { useSiteIdentity } from './useSiteIdentity';
import { siteCopy } from './siteCopy';
import { accountFor, householdApp } from '../../../shared/lib/household';
import { useCheckoutReturn } from '../../../shared/lib/checkoutReturn';
import { Markdown } from './Markdown';
import { parseMarkdown, slugify } from './markdownParse';
import { defaultLegalMarkdown, renderLegalTokens, type LegalDocumentKind } from './legalTemplates';

type ThankYouKind = 'message' | 'refund' | 'checkout' | 'household' | 'waitlist' | 'credits';

export function ThankYouPage() {
  const [params] = useSearchParams();
  useCheckoutReturn(params.get('session_id'));
  const requested = params.get('type') ?? (params.get('checkout') === 'success' ? 'checkout' : 'message');
  const kind: ThankYouKind = (['message', 'refund', 'checkout', 'household', 'waitlist', 'credits'] as const).find(value => value === requested) ?? 'message';
  // Query parameters select the destination. They cannot confirm a payment or support request.
  const { state } = useLocation();
  const contact = kind === 'refund' || kind === 'message';
  const received = contact && state?.kind === kind && Number.isSafeInteger(state.feedbackId) && state.feedbackId > 0;
  const fromApp = kind === 'credits' && params.get('origin') === 'app';
  const copy = siteCopy.thankYou;
  const message = contact && !received
    ? { heading: 'Check your request.', body: 'This link cannot confirm receipt. If you need help, contact support.' }
    : fromApp ? copy.creditsFromApp : copy[kind];
  const identity = useSiteIdentity();
  const id = useId();
  return <SiteShell meta={{ title: copy.title, description: copy.description, noindex: true }} width="narrow" identity={identity}>
    <section className="site-card site-status-card" aria-labelledby={`${id}-heading`} data-thank-you={kind}>
      {received || kind === 'waitlist'
        ? <span className="site-status-mark site-status-success" aria-hidden="true"><Check /></span>
        : <span className="site-status-mark" aria-hidden="true"><Compass /></span>}
      <h1 id={`${id}-heading`}>{message.heading}</h1>
      <p className="site-lede">{message.body}</p>
      {received && <p>Reference #{state.feedbackId}</p>}
      {(kind === 'credits' || (contact && !received)) && <Link to="/contact">Contact support</Link>}
      {!fromApp && <div className="site-actions">
        {kind === 'household'
          ? <Link className="button button-primary" to={accountFor(householdApp(params.get('app')))}>Find my license<ArrowRight aria-hidden="true" /></Link>
          : kind === 'checkout' || kind === 'credits'
          ? <Link className="button button-primary" to="/account">{copy.account}<ArrowRight aria-hidden="true" /></Link>
          : <Link className="button button-primary" to="/">{copy.home}<ArrowRight aria-hidden="true" /></Link>}
        {(kind === 'checkout' || kind === 'credits') && <Link className="button button-secondary" to="/">{copy.home}</Link>}
      </div>}
      {identity.contactEmail && <p className="site-status-foot">{copy.questions} <a href={`mailto:${identity.contactEmail}`}>{identity.contactEmail}</a></p>}
    </section>
  </SiteShell>;
}

export function LegalPage({ kind }: { kind: LegalDocumentKind }) {
  const identity = useSiteIdentity();
  const copy = siteCopy.legal[kind];
  const id = useId();
  const { hash } = useLocation();
  const effectiveDate = kind === 'privacy' ? identity.privacyEffectiveDate : identity.termsEffectiveDate;
  const source = useMemo(() => renderLegalTokens((kind === 'privacy' ? identity.privacyMarkdown : identity.termsMarkdown) ?? defaultLegalMarkdown(kind), {
    businessName: identity.businessName, siteName: identity.brandName, contactEmail: identity.contactEmail,
    contactAddress: identity.addressLines.join('\n'), website: identity.website, effectiveDate,
  }), [kind, identity, effectiveDate]);
  const sections = useMemo(() => parseMarkdown(source).flatMap(block => block.kind === 'heading' && block.level === 2 ? [block.text] : []), [source]);
  const formattedDate = useMemo(() => {
    if (!effectiveDate) return undefined;
    const date = new Date(`${effectiveDate}T00:00:00`);
    return Number.isNaN(date.getTime()) ? effectiveDate : date.toLocaleDateString('en-US', { year: 'numeric', month: 'long', day: 'numeric' });
  }, [effectiveDate]);
  useEffect(() => {
    if (!hash || identity.loading) return;
    document.getElementById(decodeURIComponent(hash.slice(1)))?.scrollIntoView();
  }, [hash, identity.loading]);
  return <SiteShell meta={{ title: copy.title, description: copy.description }} width="reading" identity={identity}>
    <header className="site-hero site-legal-hero">
      <h1 id={`${id}-heading`}>{copy.title}</h1>
      {formattedDate && <p className="site-legal-meta">{siteCopy.legal.effective} <time dateTime={effectiveDate}>{formattedDate}</time></p>}
    </header>
    <div className="site-legal-layout">
      {sections.length > 2 && <nav className="site-toc" aria-label={siteCopy.legal.contents}>
        <p>{siteCopy.legal.contents}</p>
        <ol>{sections.map(section => <li key={section}><a href={`#${slugify(section)}`}>{section}</a></li>)}</ol>
      </nav>}
      <article className="site-prose" aria-labelledby={`${id}-heading`} aria-busy={identity.loading}>
        {identity.loading ? <div className="site-skeleton-stack" aria-hidden="true">{Array.from({ length: 8 }, (_, index) => index === 3 ? <span key={index} className="site-skeleton-gap" /> : <span key={index} className="site-skeleton" />)}</div> : <Markdown source={source} />}
        <aside className="site-prose-foot">
          <p>{siteCopy.legal.questions}</p>
          <Link className="button button-secondary" to="/contact">{siteCopy.legal.contact}<ArrowRight aria-hidden="true" /></Link>
        </aside>
      </article>
    </div>
  </SiteShell>;
}

export function NotFoundPage() {
  const copy = siteCopy.notFound;
  const id = useId();
  useEffect(() => {
    const element = document.documentElement;
    element.dataset.experienceState = 'not-found';
    return () => { delete element.dataset.experienceState; };
  }, []);
  return <SiteShell meta={{ title: copy.title, description: copy.description, noindex: true }} width="narrow">
    <section className="site-status-card site-not-found" aria-labelledby={`${id}-heading`} data-testid="landing-experience-surface" data-experience-surface="public-landing" data-experience-state="not-found" data-http-status="404">
      <span className="site-status-mark" aria-hidden="true"><Compass /></span>
      <h1 id={`${id}-heading`}>{copy.heading}</h1>
      <p className="site-lede">{copy.body}</p>
      <div className="site-actions">
        <Link className="button button-primary" to="/">{copy.home}<ArrowRight aria-hidden="true" /></Link>
        <Link className="button button-secondary" to="/contact">{copy.contact}</Link>
      </div>
    </section>
  </SiteShell>;
}

export function UnavailablePage({ retry }: { retry?: () => void }) {
  const copy = siteCopy.unavailable;
  const id = useId();
  return <SiteShell meta={{ title: copy.title, description: copy.body, noindex: true }} width="narrow">
    <section className="site-status-card" aria-labelledby={`${id}-heading`} data-testid="landing-experience-surface" data-experience-surface="public-landing" data-experience-state="unavailable">
      <span className="site-status-mark" aria-hidden="true"><RotateCw /></span>
      <h1 id={`${id}-heading`}>{copy.heading}</h1>
      <p className="site-lede" role="status">{copy.body}</p>
      <div className="site-actions">
        {retry && <button type="button" className="button button-primary" onClick={retry}>{copy.retry}</button>}
        <Link className="button button-secondary" to="/contact">{copy.contact}</Link>
      </div>
    </section>
  </SiteShell>;
}
