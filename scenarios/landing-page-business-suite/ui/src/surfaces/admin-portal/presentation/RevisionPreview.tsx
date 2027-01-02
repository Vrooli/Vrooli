import { Component, type ReactNode } from 'react';
import { decodeProductPresentation, type ResolvedProductPresentation } from '../../../shared/api/productPresentation';
import { usePageDesign, type Presentation } from '../../public-landing/presentation';
import { withPresentationBase, resolveNavigationActions } from '../../public-landing/presentation/publicIntegration';

function PreviewFailure() {
  return <p role="alert" className="p-6 text-app-warning">This revision could not be rendered. Check its configured display mapping and supported block variants.</p>;
}

class PreviewBoundary extends Component<{ children: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() { return { failed: true }; }
  render() {
    return this.state.failed
      ? <PreviewFailure />
      : this.props.children;
  }
}

function MappedPreview({ value, linkBase }: { value: ResolvedProductPresentation; linkBase: string }) {
  let presentation: Presentation;
  try {
    if (!value.diagnostics?.preview || !value.diagnostics.noindex || !value.diagnostics.noStore) return <PreviewFailure />;
    presentation = decodeProductPresentation(value);
  } catch { return <PreviewFailure />; }
  return <DrawnPreview presentation={presentation} linkBase={linkBase} />;
}

function DrawnPreview({ presentation, linkBase }: { presentation: Presentation; linkBase: string }) {
  const design = usePageDesign(presentation.page.theme.variant);
  if (design === 'loading') return <p role="status" className="p-6 text-app-muted-foreground">Loading the design…</p>;
  if (design === 'failed') return <PreviewFailure />;
  // No document, review fixture, or owner transaction crosses this boundary.
  return <design.Page presentation={withPresentationBase(presentation, linkBase)} resolvedActions={resolveNavigationActions(presentation, linkBase)} />;
}

export function RevisionPreview({ value, linkBase = '', ephemeral = false }: { value: ResolvedProductPresentation; linkBase?: string; ephemeral?: boolean }) {
  const label = ephemeral ? 'Unsaved document preview' : 'Private revision preview';
  return <section aria-label={label} className="presentation-preview-surface overflow-hidden rounded-xl border border-app-foreground/10 bg-app-surface">
    <div className="border-b border-app-foreground/10 p-5">
      <h2 className="text-lg font-semibold text-app-foreground">{label}</h2>
      <p className="text-sm text-app-muted-foreground">Administrator-only, noindex, no-store. Transaction actions are not connected in this preview.</p>
      <p className="mt-2 break-all font-mono text-xs text-app-muted-foreground">{ephemeral ? 'Document identity (not saved)' : 'Revision'}: {value.diagnostics?.resolvedRevision}</p>
    </div>
    <PreviewBoundary key={`${value.diagnostics?.resolvedRevision ?? ''}:${value.diagnostics?.blockDigest ?? ''}`}><MappedPreview value={value} linkBase={linkBase} /></PreviewBoundary>
  </section>;
}
