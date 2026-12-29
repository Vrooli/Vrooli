import { SquareDashedMousePointer } from "lucide-react";
import { useState } from "react";

import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";

import { proofAssetUrl, type ConceptDetail, type ConceptVersion, type ProofCover, type ProofRecord } from "../../api/studio";
import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { usePreferCover } from "../../hooks/useStudioData";
import { useTranslation } from "../../i18n";
import { humanizeId } from "../../lib/bookFormat";
import { BookPreview } from "./BookPreview";
import { Seal } from "../motion/Seal";
import { coverLeafId } from "../feedback/leaves";
import { useReviewSession } from "../feedback/session";
import { coverLabel, coverStyleName, isPreferredCover, representativeCover } from "./coverChoice";

interface CoverDirectionsProps {
  concept: ConceptDetail;
  proof: ProofRecord;
}

/**
 * Every cover direction side by side. Choosing the preferred one is a single
 * press on the cover's own control; the choice is what lists, the shelf and
 * the finished book show.
 */
export function CoverDirections({ concept, proof }: CoverDirectionsProps) {
  const { t } = useTranslation();
  const session = useReviewSession();
  const prefer = usePreferCover(concept.key);
  const [pressed, setPressed] = useState<string | null>(null);
  const [open, setOpen] = useState<ProofCover | null>(null);
  const covers = proof.covers.filter((cover) => cover.front_asset);
  const shown = representativeCover(concept, covers);

  if (covers.length === 0) return null;

  function choose(cover: ProofCover) {
    const next = isPreferredCover(concept, cover) ? null : cover.slug;
    setPressed(next);
    prefer.mutate({ editionId: proof.edition_id, coverSlug: next });
  }

  return (
    <section className="studio-section" aria-labelledby="covers-heading" data-testid={selectors.concepts.covers}>
      <div className="studio-section-head">
        <h3 id="covers-heading">{t(strings.concepts.coversHeading)}</h3>
        <p className="studio-muted cover-hint">
          {concept.preferred_cover ? t(strings.concepts.coversPreferredHint) : t(strings.concepts.coversDefaultHint)}
        </p>
      </div>
      {prefer.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.preferError)}</p>}
      <ul className="cover-strip">
        {covers.map((cover) => {
          const preferred = isPreferredCover(concept, cover);
          const label = coverLabel(cover);
          return (
            <li key={cover.slug} className="cover-direction" data-testid={selectors.concepts.cover} data-preferred={preferred} data-representative={cover === shown}>
              <button type="button" className="cover-open crop" data-cropped={preferred} onClick={() => { setOpen(cover); }} aria-label={t(strings.concepts.coverOpen, { style: label })}>
                <img className="cover-object" src={proofAssetUrl(proof.proof_id, cover.front_asset ?? "")} alt={t(strings.concepts.coverAlt, { title: concept.title, style: label })} loading="lazy" decoding="async" />
                {preferred && <Seal className="cover-seal" pressing={pressed === cover.slug} size={44} />}
              </button>
              <div className="cover-caption">
                <span className="cover-name">{label}</span>
                {!concept.preferred_cover && cover === shown && <span className="cover-listed">{t(strings.concepts.coverListed)}</span>}
                {cover.palette && (
                  <span className="cover-swatches" aria-hidden="true">
                    {[cover.palette.paper, cover.palette.ink, cover.palette.accent].filter(Boolean).map((color) => (
                      <span key={color} className="cover-swatch" style={{ background: color }} />
                    ))}
                  </span>
                )}
              </div>
              <div className="cover-actions">
                <Button shape="square"
                  variant="secondary"
                  size="sm"
                  aria-pressed={preferred}
                  pending={prefer.isPending && prefer.variables.coverSlug === (preferred ? null : cover.slug)}
                  onClick={() => { choose(cover); }}
                  data-testid={selectors.concepts.coverPrefer}
                >
                  {preferred ? t(strings.concepts.preferred) : t(strings.concepts.prefer)}
                </Button>
                <IconButton
                  aria-label={t(strings.concepts.coverMark, { style: coverStyleName(label) })}
                  surface="ghost"
                  size="sm"
                  onClick={() => { session.showMark(coverLeafId(cover.slug), null); session.setMarking(true); }}
                  data-testid={selectors.concepts.coverMark}
                >
                  <SquareDashedMousePointer aria-hidden="true" />
                </IconButton>
              </div>
            </li>
          );
        })}
      </ul>
      <ResponsiveDialog
        open={open !== null}
        onOpenChange={(next) => { if (!next) setOpen(null); }}
        title={open ? coverLabel(open) : ""}
        closeLabel={t(strings.studio.close)}
        size="lg"
      >
        {open && <CoverSheet cover={open} proof={proof} />}
      </ResponsiveDialog>
    </section>
  );
}

function CoverSheet({ cover, proof }: { cover: ProofCover; proof: ProofRecord }) {
  const { t } = useTranslation();
  const url = (asset: string) => proofAssetUrl(proof.proof_id, asset);
  const image = cover.wrap_asset ?? cover.front_asset;
  return (
    <div className="cover-sheet">
      {image && <img className="cover-sheet-image" src={url(image)} alt={t(cover.wrap_asset ? strings.concepts.coverWrapAlt : strings.concepts.coverFrontAlt, { style: coverLabel(cover) })} />}
      <dl className="cover-facts">
        <div><dt>{t(strings.concepts.coverStyle)}</dt><dd className="studio-mono">{cover.style_id}</dd></div>
        {cover.palette && (
          <div>
            <dt>{t(strings.concepts.coverPalette)}</dt>
            <dd className="studio-mono">{[cover.palette.paper, cover.palette.ink, cover.palette.accent].filter(Boolean).join(" · ")}</dd>
          </div>
        )}
        {typeof cover.contrast === "number" && (
          <div><dt>{t(strings.concepts.coverContrast)}</dt><dd className="studio-mono">{t(strings.concepts.coverContrastValue, { contrast: cover.contrast })}</dd></div>
        )}
        {cover.fonts && (
          <div><dt>{t(strings.concepts.coverFonts)}</dt><dd>{Object.values(cover.fonts).join(", ")}</dd></div>
        )}
      </dl>
      <p className="cover-sheet-links">
        {cover.pdf_asset && <a className="studio-text-link" href={url(cover.pdf_asset)} target="_blank" rel="noreferrer">{t(strings.concepts.coverPdf)}</a>}
        {cover.receipt_asset && <a className="studio-text-link" href={url(cover.receipt_asset)} target="_blank" rel="noreferrer">{t(strings.concepts.coverReceipt)}</a>}
      </p>
    </div>
  );
}

/** Bound covers select a complete PDF for feedback. Preference is independent of navigation. */
export function PdfCoverDirections({ concept, version, onSelect }: {
  concept: ConceptDetail;
  version: ConceptVersion;
  onSelect: (editionId: string) => void;
}) {
  const { t } = useTranslation();
  const prefer = usePreferCover(concept.key);
  const siblings = concept.versions.filter((item) => item.pdf_only && item.cover_group === version.cover_group && item.cover_slug);
  if (siblings.length === 0) return null;
  return (
    <section className="studio-section" aria-labelledby="covers-heading" data-testid={selectors.concepts.covers}>
      <h3 id="covers-heading">{t(strings.concepts.coversHeading)}</h3>
      {prefer.isError && <p className="studio-notice" data-tone="error" role="alert">{t(strings.concepts.preferError)}</p>}
      <ul className="cover-strip">
        {siblings.map(({ edition_id: id, cover_slug: slug }) => {
          const preferred = concept.preferred_cover?.cover_slug === slug;
          const label = humanizeId(slug);
          return (
            <li key={id} className="cover-direction" data-testid={selectors.concepts.cover} data-preferred={preferred}>
              <button type="button" className="cover-open pdf-choice" aria-current={id === version.edition_id}
                onClick={() => { onSelect(id); }}>
                <BookPreview title={concept.title} editionId={id} />
                <span className="cover-caption">
                  <span className="cover-name">{label}</span>
                  <span className="cover-listed">{t(id === version.edition_id ? strings.concepts.versionCurrent : strings.studio.sections.review)}</span>
                </span>
              </button>
              <Button shape="square" variant="secondary" size="sm" aria-pressed={preferred}
                disabled={prefer.isPending} data-testid={selectors.concepts.coverPrefer}
                onClick={() => { prefer.mutate({ editionId: id, coverSlug: preferred ? null : slug ?? null }); }}>
                {t(preferred ? strings.concepts.preferred : strings.concepts.prefer)}
              </Button>
            </li>
          );
        })}
      </ul>
    </section>
  );
}
