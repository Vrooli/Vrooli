import { useState } from "react";
import { Slider as RclSlider } from "@vrooli/react-component-library/Slider/1";

import { selectors } from "../../consts/selectors";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { SensitiveImage } from "../sensitive/SensitiveImage";

export interface BeforeAfterProps {
  beforeUrl: string;
  afterUrl: string;
}

/**
 * Before/after comparison: the "after" image is clipped to a draggable split
 * controlled by a range slider, revealing the "before" image underneath. The
 * slider is a real <RclSlider> so it is keyboard-accessible and works
 * on touch (mobile). Both images carry alt text via the i18n labels.
 */
export function BeforeAfter({ beforeUrl, afterUrl }: BeforeAfterProps) {
  const { t } = useTranslation();
  const [split, setSplit] = useState(50);

  return (
    <div data-testid={selectors.workspace.compare.root} className="flex flex-col gap-2">
      <div className="relative max-h-64 w-full overflow-hidden rounded-lg border border-app-border">
        <SensitiveImage
          interactive={false}
          data-testid={selectors.workspace.compare.before}
          src={beforeUrl}
          alt={t(strings.workspace.compare.before)}
          className="block max-h-64 w-full object-contain"
        />
        <SensitiveImage
          interactive={false}
          wrapperClassName="absolute inset-0"
          data-testid={selectors.workspace.compare.after}
          src={afterUrl}
          alt={t(strings.workspace.compare.after)}
          className="absolute inset-0 block max-h-64 w-full object-contain"
          style={{ clipPath: `inset(0 ${100 - split}% 0 0)` }}
        />
      </div>
      <label className="flex items-center gap-2 text-xs text-app-muted-foreground">
        <span>{t(strings.workspace.compare.before)}</span>
        <RclSlider
          data-testid={selectors.workspace.compare.slider}
          min={0}
          max={100}
          value={split}
          aria-label={t(strings.workspace.compare.slider)}
          onChange={setSplit}
          className="flex-1"
        />
        <span>{t(strings.workspace.compare.after)}</span>
      </label>
    </div>
  );
}
