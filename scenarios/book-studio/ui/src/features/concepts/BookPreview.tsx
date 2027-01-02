import { useState } from "react";

import type { CoverRef } from "../../api/studio";
import { coverSrc, pagePreviewSrc } from "../../lib/bookFormat";

interface PreviewProps {
  title: string;
  thumbnail?: CoverRef | null;
  editionId?: string | null;
  src?: string | null;
  alt?: string;
}

export function BookPreview({ title, thumbnail, editionId, src, alt = "" }: PreviewProps) {
  const [failed, setFailed] = useState<string[]>([]);
  const cover = src ?? coverSrc(thumbnail);
  const page = editionId ? pagePreviewSrc(editionId) : null;
  const image = [cover, page].find((url) => url && !failed.includes(url));
  if (image) {
    return <img key={image} className="cover-object" src={image} alt={image === page ? "" : alt}
      loading="lazy" decoding="async" onError={() => setFailed((urls) => [...urls, image])} />;
  }

  const tone = Array.from(title).reduce((sum, char) => sum + char.charCodeAt(0), 0) % 4;
  return (
    <span className="cover-blank" data-tone={tone} aria-hidden="true">
      <span dir="auto">{title}</span>
    </span>
  );
}
