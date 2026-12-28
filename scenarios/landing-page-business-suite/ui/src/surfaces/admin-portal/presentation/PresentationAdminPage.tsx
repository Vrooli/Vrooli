import { useCallback, useContext, useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import { UNSAFE_NavigationContext, useHref, useNavigate, useParams } from 'react-router-dom';
import { AdminLayout } from '../components/AdminLayout';
import { listVariants } from '../../../shared/api/variants';
import type { Variant } from '../../../shared/api/types';
import { PresentationEditorRoute } from './PresentationEditorRoute';
import { presentationSystemUi } from '../../public-landing/presentation/systemUi';
import { updateMetaTags } from '../../../shared/lib/seo';
import { rememberVariantSession } from '../../../shared/lib/adminExperience';
import { LocalFilmStage } from './LocalFilmStage';
import { useActionDialogs } from '../../../shared/ui/ActionDialogProvider';

/** BrowserRouter-compatible guard scoped to this editor, not global history patches. */
function DirtyNavigation({ dirty, children }: { dirty: boolean; children: ReactNode }) {
  const { requestConfirmation } = useActionDialogs();
  const context = useContext(UNSAFE_NavigationContext);
  const approvedPop = useRef(false);
  const dirtyRef = useRef(dirty);
  dirtyRef.current = dirty;
  /** Runs the navigation now, or once the person agrees to lose what is unsaved. */
  const allow = useCallback((action: () => void) => {
    if (!dirtyRef.current) { action(); return; }
    void requestConfirmation({ title: 'Leave without saving?', message: presentationSystemUi.leave, danger: true }).then(approved => { if (approved) action(); });
  }, [requestConfirmation]);
  const guarded = useMemo(() => ({ ...context, navigator: {
    ...context.navigator,
    push: (...args: Parameters<typeof context.navigator.push>) => { allow(() => context.navigator.push(...args)); },
    replace: (...args: Parameters<typeof context.navigator.replace>) => { allow(() => context.navigator.replace(...args)); },
    go: (delta: number) => { allow(() => { approvedPop.current = true; context.navigator.go(delta); }); },
  } }), [allow, context]);
  useEffect(() => {
    const index = () => {
      const state: unknown = window.history.state;
      return state && typeof state === 'object' && 'idx' in state && typeof state.idx === 'number' ? state.idx : undefined;
    };
    let acceptedIndex = index();
    let restoring = false;
    const pop = (event: PopStateEvent) => {
      const next = index();
      if (restoring) { restoring = false; event.stopImmediatePropagation(); return; }
      if (approvedPop.current) { approvedPop.current = false; acceptedIndex = next; return; }
      if (dirtyRef.current && next !== undefined && acceptedIndex !== undefined && next !== acceptedIndex) {
        const delta = next - acceptedIndex;
        event.stopImmediatePropagation(); restoring = true; window.history.go(-delta);
        allow(() => { approvedPop.current = true; window.history.go(delta); });
        return;
      }
      acceptedIndex = next;
    };
    window.addEventListener('popstate', pop, true);
    return () => { window.removeEventListener('popstate', pop, true); };
  }, [allow, dirty]);
  return <UNSAFE_NavigationContext.Provider value={guarded}>{children}</UNSAFE_NavigationContext.Provider>;
}

export function PresentationAdminPage() {
  const [dirty, setDirty] = useState(false);
  const [localFilmStage, setLocalFilmStage] = useState(() => new URLSearchParams(window.location.search).get('local-film-stage') === '1');
  useEffect(() => { updateMetaTags({ title: 'Presentation editor', noindex: true }); document.querySelector('link[rel="canonical"]')?.remove(); }, []);
  return <DirtyNavigation dirty={dirty}><EditorSelection onDirtyChange={setDirty} dirty={dirty} localFilmStage={localFilmStage} onLocalFilmStageChange={setLocalFilmStage} /></DirtyNavigation>;
}

function EditorSelection({ onDirtyChange, dirty, localFilmStage, onLocalFilmStageChange }: { onDirtyChange: (dirty: boolean) => void; dirty: boolean; localFilmStage: boolean; onLocalFilmStageChange: (show: boolean) => void }) {
  const { variantSlug } = useParams();
  const navigate = useNavigate();
  const linkBase = useHref('/');
  const [variants, setVariants] = useState<Variant[]>();
  const [error, setError] = useState(false);
  useEffect(() => {
    let active = true;
    void listVariants().then(result => { if (active) setVariants(result.variants); }).catch(() => { if (active) setError(true); });
    return () => { active = false; };
  }, []);
  const selected = variantSlug && variants?.some(v => v.slug === variantSlug);
  useEffect(() => {
    if (selected && variantSlug) {
      // Preserve existing private resume data without creating visitor identities.
      try { rememberVariantSession({ slug: variantSlug, surface: 'section' }); } catch { /* blocked local storage must not prevent editing */ }
    }
  }, [selected, variantSlug]);
  const { requestConfirmation } = useActionDialogs();
  return <AdminLayout maxWidth="full" beforeLogout={async () => { const leave = !dirty || await requestConfirmation({ title: 'Leave without saving?', message: presentationSystemUi.leave, danger: true }); if (leave) onDirtyChange(false); return leave; }}>
    {selected && variantSlug && localFilmStage && <div className="mb-6"><LocalFilmStage variantSlug={variantSlug} /></div>}
    <section className="mb-6 space-y-2" aria-label="Presentation variant selection">
      <label htmlFor="presentation-variant">Presentation variant</label>
      <select id="presentation-variant" className="block max-w-full rounded border border-app-foreground/20 bg-app-surface px-3 py-2" value={selected ? variantSlug : ''} disabled={!variants} onChange={event => { navigate(event.target.value ? `/admin/presentation/${encodeURIComponent(event.target.value)}` : '/admin/presentation'); }}>
        <option value="">Choose a variant</option>
        {variants?.map(variant => <option key={variant.slug} value={variant.slug}>{variant.name || variant.slug}</option>)}
      </select>
      {error ? <p role="alert">Variants could not be loaded. Reload to try again.</p> : !variants ? <p role="status">Loading variants…</p> : variantSlug && !selected ? <p role="alert">The selected variant is unavailable.</p> : null}
      {selected && <button type="button" className="rounded border border-app-info/30 px-3 py-2 text-sm hover:bg-app-foreground/10" onClick={() => onLocalFilmStageChange(!localFilmStage)}>{localFilmStage ? 'Hide local film stage' : 'Open private local film stage'}</button>}
    </section>
    {selected && variantSlug && <PresentationEditorRoute key={variantSlug} variantSlug={variantSlug} onDirtyChange={onDirtyChange} linkBase={linkBase} />}
  </AdminLayout>;
}
