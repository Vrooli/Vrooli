import { BookImage, BookOpen } from "lucide-react";

import type { Mark } from "../../api/studio";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import type { Leaf } from "./leaves";
import { useMarkLabel } from "./markLabel";
import { markShape } from "./marks";

interface MarkThumbProps {
  mark: Mark;
  /** The leaf the mark sits on, when this edition's proof still has it. */
  leaf: Leaf | undefined;
  /** Picture of the marked spot: a data URL while drafting, the stored crop afterwards. */
  src: string | null;
  number?: number;
  onOpen?: () => void;
}

/**
 * A marked spot as the operator saw it. Pressing it turns the reader to that
 * leaf and shows the mark, so the picture is also the way back to the page.
 */
export function MarkThumb({ mark, leaf, src, number, onOpen }: MarkThumbProps) {
  const { t } = useTranslation();
  const label = useMarkLabel()(mark, leaf);
  // The caption has little room: the cover's style name, or the page numbers alone.
  const short = !leaf ? label : leaf.kind === "cover" ? leaf.name : t(strings.feedback.markPagesShort, { pages: leaf.name });
  const Icon = mark.type === "cover" ? BookImage : BookOpen;
  return (
    <button type="button" className="mark-thumb" data-shape={markShape(mark)} disabled={!onOpen} onClick={onOpen} title={label} aria-label={label}>
      {src
        ? <img className="mark-thumb-image" src={src} alt="" loading="lazy" decoding="async" />
        : <span className="mark-thumb-blank"><Icon aria-hidden="true" /></span>}
      <span className="mark-thumb-caption">
        {number !== undefined && <span className="mark-thumb-number">{number}</span>}
        <span className="mark-thumb-where">{short}</span>
      </span>
    </button>
  );
}
