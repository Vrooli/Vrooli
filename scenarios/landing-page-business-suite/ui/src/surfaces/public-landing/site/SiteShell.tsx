import { useId, type ReactNode } from 'react';
import { Link, useHref } from 'react-router-dom';
import { Bar, Foot, type BarLink } from '../night/Bar';
import { NightRoot } from '../night/NightRoot';
import type { World } from '../night/theme';
import { ValleyScene } from '../night/ValleyScene';
import type { ValleyOptions } from '../night/valley';
import { siteCopy } from './siteCopy';
import { useSitePageMeta, type SitePageMeta } from './siteMeta';
import { useSiteIdentity, type SiteIdentity } from './useSiteIdentity';
import './site.css';

const HILLS = (width: number): ValleyOptions => ({ horizon: 0.3, sunX: 2, moonDrop: width < 700 ? 0.1 : 0.05 });

interface SiteShellProps {
  meta: SitePageMeta; children: ReactNode; identity?: SiteIdentity;
  width?: 'default' | 'narrow' | 'reading' | 'wide';
  /** `minimal` keeps the brand and one way back, for a task such as signing in. */
  chrome?: 'full' | 'minimal';
  /** Offers the account instead of signing in. */
  signedIn?: boolean;
  world?: World; className?: string;
  /** Drawn behind the page instead of the morning hills under it. */
  scenery?: ReactNode;
}

/** The frame of every page the site owns itself: contact, legal, checkout, account, sign-in and the states between. */
export function SiteShell({ meta, children, width = 'default', identity: provided, chrome = 'full', signedIn = false, world = 'morning', className, scenery }: SiteShellProps) {
  const own = useSiteIdentity(), identity = provided ?? own;
  useSitePageMeta(meta, identity);
  const main = `${useId()}-main`, home = useHref('/'), download = useHref('/download'), signIn = useHref('/auth/login'), account = useHref('/account');
  const contact = useHref('/contact'), privacy = useHref('/privacy'), terms = useHref('/terms');
  const legal: BarLink[] = [{ label: siteCopy.contact, href: contact }, { label: siteCopy.privacy, href: privacy }, { label: siteCopy.terms, href: terms }];
  const full = chrome === 'full', pages = identity.links ?? [];
  const reach = [identity.contactEmail && <a key="email" href={`mailto:${identity.contactEmail}`}>{identity.contactEmail}</a>, ...identity.addressLines.map(line => <span key={line}>{line}</span>)].filter(Boolean);
  return <NightRoot world={world} page="site" className={className} data-site-page="">
    <a className="skip-link" href={`#${main}`}>{siteCopy.skip}</a>
    {scenery}
    <Bar brand={{ name: identity.brandName, href: home }} label={siteCopy.primaryNavLabel} menuLabel={siteCopy.menu}
      links={full ? [...pages, signedIn ? { label: siteCopy.account, href: account } : { label: siteCopy.signIn, href: signIn }] : []} action={full ? { label: siteCopy.download, href: download } : undefined} />
    <main id={main} tabIndex={-1} className={`site-main site-main-${width}`}>{children}</main>
    <footer className={full ? 'site-foot' : 'site-foot site-foot-low'}>
      {full && !scenery && <ValleyScene hour={32} options={HILLS} className="site-hills" />}
      <Foot label={siteCopy.footerLabel} links={full ? [...pages, ...legal] : legal} />
      {full && <address>{reach.length > 0 ? reach : <Link to="/contact">{siteCopy.sendMessage}</Link>}</address>}
      {full && <p>{identity.copyright}{identity.businessName && identity.businessName !== identity.brandName ? ` · ${identity.businessName}` : ''}</p>}
    </footer>
  </NightRoot>;
}
