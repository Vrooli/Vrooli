import { Link, useParams } from 'react-router-dom';
import { useLandingVariant } from '../../../app/providers/useLandingVariant';
import { pageFor, titles, type Page } from './listingPages';
import { PublicPresentationState } from '../presentation/PublicPresentationState';
import { SiteShell } from './SiteShell';

export function AppInformation({ kind }: { kind: Page }) {
  const { slug } = useParams();
  const { config, loading, error } = useLandingVariant();
  if (loading) return <PublicPresentationState state="loading" />;
  if (error) return <PublicPresentationState state="unavailable" />;
  const page = config && pageFor(config.downloads, config.presentation.diagnostics?.bundleKey, slug, kind);
  if (!page || !slug) return <PublicPresentationState state="not-found" />;
  return <SiteShell width="reading" meta={{ title: page.title, description: page.title }}>
    <header className="site-hero site-legal-hero"><h1>{page.title}</h1></header>
    <article className="site-prose">
      {page.sections.map(({ heading, value }) => <section key={heading}>
        <h2>{heading}</h2><p style={{ whiteSpace: 'pre-line' }}>{value}</p>
      </section>)}
      <nav className="site-actions" aria-label="More about this app">
        {Object.entries(titles).filter(([id]) => id !== kind).map(([id, title]) => <Link key={id} to={`/apps/${slug}/${id}`}>{title}</Link>)}
        <Link to="/contact">Contact us</Link>
      </nav>
    </article>
  </SiteShell>;
}
